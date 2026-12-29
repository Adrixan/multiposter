// Package whatsapp posts photos to WhatsApp groups as a linked device of the user's account
// (go.mau.fi/whatsmeow, SQLite store through modernc.org/sqlite). Contract: docs/concept.md and the delegate
// task spec.
package whatsapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

// ErrNotLinked is returned by calls that need a paired device.
var ErrNotLinked = errors.New("whatsapp: not linked")

// ErrNotSent marks a SendPhoto failure that is certain: nothing was posted, so sending again cannot post twice.
var ErrNotSent = errors.New("whatsapp: photo was not sent")

// ErrRemoteLogoutFailed is returned by LogOut when the local store was deleted
// but WhatsApp could not be told; the user removes the device under
// WhatsApp > Linked devices.
var ErrRemoteLogoutFailed = errors.New("whatsapp: unlinked here; remove the device under Linked devices in WhatsApp")

// Errors from whatsmeow can carry JIDs (phone numbers) or server details, so
// they never leave this package; these generic errors replace them.
var (
	errConnect = errors.New("whatsapp: cannot connect")
	errGroups  = errors.New("whatsapp: cannot load groups")
	errUpload  = errors.New("whatsapp: photo upload failed")
	errSend    = errors.New("whatsapp: sending failed")
	errClosed  = errors.New("whatsapp: client closed")
	// errOutdated: WhatsApp refuses this client version; an app update with a
	// newer whatsmeow fixes it, linking again does not.
	errOutdated = errors.New("whatsapp: client version outdated, update the app")
	errTempBan  = errors.New("whatsapp: account temporarily blocked for linked devices")
)

// sanitize keeps context errors (callers check them) and replaces any other
// error with generic.
func sanitize(err, generic error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return generic
}

// Files next to the store that keep the state of its device: pendingSuffix marks a half link, linkedSuffix a link
// whose first login finished. The half link wins when both exist.
const (
	pendingSuffix = ".pending"
	linkedSuffix  = ".linked"
)

const (
	maxPhotoBytes   = 16 << 20
	maxCaptionChars = 4096
)

// Config holds the path of the SQLite store in app storage and the device name shown in Linked devices.
type Config struct {
	DBPath     string
	DeviceName string
}

// Kinds of targets: groups the account belongs to and one-to-one chats with saved contacts.
const (
	KindGroup = "group"
	KindChat  = "chat"
)

// Group is a target the account can post to. ID is the group JID ("...@g.us") or the contact JID
// ("...@s.whatsapp.net"). Kind is KindGroup or KindChat so the app can show sections.
type Group struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
}

// waClient is the part of *whatsmeow.Client this package uses; tests replace it with a fake.
type waClient interface {
	ConnectContext(ctx context.Context) error
	Disconnect()
	PairPhone(ctx context.Context, phone string, showPushNotification bool, clientType whatsmeow.PairClientType, clientDisplayName string) (string, error)
	GetJoinedGroups(ctx context.Context) ([]*types.GroupInfo, error)
	FetchAppState(ctx context.Context, name appstate.WAPatchName, fullSync, onlyIfNotSynced bool) error
	Upload(ctx context.Context, plaintext []byte, appInfo whatsmeow.MediaType) (whatsmeow.UploadResponse, error)
	SendMessage(ctx context.Context, to types.JID, message *waE2E.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error)
	Logout(ctx context.Context) error
	AddEventHandler(handler whatsmeow.EventHandler) uint32
	RemoveEventHandler(id uint32) bool
}

var _ waClient = (*whatsmeow.Client)(nil)

// Client is a WhatsApp companion client. It connects only for the duration of a call; a pairing keeps its
// connection from PairCode until WaitPaired returns.
type Client struct {
	cfg       Config
	container *sqlstore.Container
	device    *store.Device
	wa        waClient // nil until a call or a pairing needs it
	// pending: the device in the store is a half link whose first login never finished. A file next to the
	// store keeps this across restarts.
	pending bool
	// newWA builds the whatsmeow client of a device; nil means newWAClient. Tests set it.
	newWA func(device *store.Device, pairing bool) waClient
	// pairEvents receives the events of a running pairing (nil when none runs), pairHandler and pairCancel
	// belong to its current connection. pairPhone is the number for a new code (memory only), codeIssued the
	// time of the current code.
	pairEvents  chan any
	pairHandler uint32
	pairCancel  context.CancelFunc
	pairPhone   string
	codeIssued  time.Time
	trace       pairTrace
	log         *pairLog // of the current client
}

// New opens (or creates) the store. It does not connect.
func New(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.DBPath == "" {
		return nil, errors.New("whatsapp: missing database path")
	}
	if fi, err := os.Stat(filepath.Dir(cfg.DBPath)); err != nil || !fi.IsDir() {
		return nil, errors.New("whatsapp: database directory does not exist")
	}
	if cfg.DeviceName == "" {
		cfg.DeviceName = "Multiposter"
	}
	container, err := sqlstore.New(ctx, "sqlite",
		"file:"+cfg.DBPath+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)", waLog.Noop)
	if err != nil {
		return nil, errors.New("whatsapp: cannot open store")
	}
	if err := os.Chmod(cfg.DBPath, 0o600); err != nil {
		_ = container.Close()
		return nil, errors.New("whatsapp: cannot protect store")
	}
	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = container.Close()
		return nil, errors.New("whatsapp: cannot read device")
	}
	store.SetOSInfo(cfg.DeviceName, [3]uint32{0, 1, 0})
	store.DeviceProps.RequireFullSync = proto.Bool(false)
	c := &Client{cfg: cfg, container: container, device: device}
	c.pending = exists(cfg.DBPath + pendingSuffix)
	if !c.pending && device.ID != nil && !exists(cfg.DBPath+linkedSuffix) {
		if c.pending, err = neverLoggedIn(ctx, device); err != nil {
			_ = container.Close()
			return nil, errors.New("whatsapp: cannot read device")
		}
		if !c.pending {
			// Settled once, because the key count can change later. Best effort: without the file it is asked again.
			_ = os.WriteFile(cfg.DBPath+linkedSuffix, nil, 0o600)
		}
	}
	return c, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// neverLoggedIn guesses whether a link of a version before 0.2.1, which left no marker, is a half link: the
// first login uploads the prekeys. It can be wrong when whatsmeow could not note that upload, so nothing is
// deleted because of it; PairCode asks WhatsApp by logging in.
func neverLoggedIn(ctx context.Context, device *store.Device) (bool, error) {
	count, err := device.PreKeys.UploadedPreKeyCount(ctx)
	return count == 0, err
}

// newClient builds a client with its own log, so a retired client cannot report into a new one.
func (c *Client) newClient(device *store.Device, pairing bool) waClient {
	c.log = &pairLog{}
	if c.newWA != nil {
		return c.newWA(device, pairing)
	}
	return newWAClient(device, c.log, pairing)
}

func newWAClient(device *store.Device, log waLog.Logger, pairing bool) *whatsmeow.Client {
	wa := whatsmeow.NewClient(device, log)
	if pairing { // awaitLogin alone reconnects while pairing
		wa.EnableAutoReconnect = false
		wa.InitialAutoReconnect = false
		wa.DisableLoginAutoReconnect = true
	}
	// Privacy: never download or store chat history.
	wa.ManualHistorySyncDownload = true
	return wa
}

// ensureDevice replaces a device that whatsmeow deleted after WhatsApp
// dropped the link, so pairing can start again without a new Client.
func (c *Client) ensureDevice() error {
	if c.device != nil && !c.device.Deleted {
		return nil
	}
	if c.container == nil {
		return errClosed
	}
	c.device = c.container.NewDevice()
	c.wa = nil
	return nil
}

// dropDevice removes the device id from the store and prepares a fresh one. The caller took id before it
// connected, because whatsmeow clears the device itself when WhatsApp ends the link; the row may be gone
// already, which is fine.
func (c *Client) dropDevice(ctx context.Context, id types.JID) error {
	if c.container == nil {
		return errClosed
	}
	if !id.IsEmpty() {
		if err := c.container.DeleteDevice(ctx, &store.Device{ID: &id}); err != nil {
			return &LinkError{ReasonStore}
		}
	}
	c.device = c.container.NewDevice()
	c.wa = nil
	return nil
}

// setPending records whether the device in the store is a half link. The new state is written before the old one
// is removed; in between the device counts as a half link, which only costs another login.
func (c *Client) setPending(pending bool) error {
	add, remove := linkedSuffix, pendingSuffix
	if pending {
		add, remove = remove, add
	}
	err := os.WriteFile(c.cfg.DBPath+add, nil, 0o600)
	if err == nil {
		if err = os.Remove(c.cfg.DBPath + remove); errors.Is(err, os.ErrNotExist) {
			err = nil
		}
	}
	if err != nil {
		c.trace.add("local store: cannot save the state")
		return &LinkError{ReasonStore}
	}
	c.pending = pending
	return nil
}

func (c *Client) hasDevice() bool { return c.device != nil && c.device.ID != nil }

// Linked reports whether the store holds a paired device whose first login finished. After a half link it is
// false, so the user can start again and PairCode finishes it.
func (c *Client) Linked() bool { return c.hasDevice() && !c.pending }

// Groups lists the joined groups where the user may send messages plus one-to-one chats with saved
// contacts, sorted by title.
func (c *Client) Groups(ctx context.Context) ([]Group, error) {
	if !c.Linked() {
		return nil, ErrNotLinked
	}
	if err := c.connect(ctx); err != nil {
		return nil, err
	}
	defer c.wa.Disconnect()
	infos, err := c.wa.GetJoinedGroups(ctx)
	if err != nil {
		return nil, sanitize(err, errGroups)
	}
	own, lid := c.device.GetJID().ToNonAD(), c.device.GetLID().ToNonAD()
	groups := make([]Group, 0, len(infos))
	for _, info := range infos {
		if info.IsParent {
			continue
		}
		if info.IsAnnounce && !ownIsAdmin(info, own, lid) {
			continue
		}
		title := info.Name
		if title == "" {
			title = info.JID.User
		}
		groups = append(groups, Group{ID: info.JID.String(), Title: title, Kind: KindGroup})
	}
	chats, err := c.contactChats(ctx)
	if err != nil {
		return nil, err
	}
	groups = append(groups, chats...)
	sort.Slice(groups, func(i, j int) bool {
		a, b := strings.ToLower(groups[i].Title), strings.ToLower(groups[j].Title)
		if a != b {
			return a < b
		}
		return groups[i].ID < groups[j].ID
	})
	return groups, nil
}

// contactChats turns saved contacts into chat targets. Contacts arrive with the critical_unblock_low
// app-state patch; a short connection may not have synced it yet, so an empty store triggers one fetch
// (only if that patch was never synced). A failed fetch leaves the groups listable without chats.
func (c *Client) contactChats(ctx context.Context) ([]Group, error) {
	contacts := c.device.Contacts
	if contacts == nil {
		return nil, nil
	}
	all, err := contacts.GetAllContacts(ctx)
	if err != nil {
		return nil, sanitize(err, errGroups)
	}
	if len(all) == 0 {
		if err := c.wa.FetchAppState(ctx, appstate.WAPatchCriticalUnblockLow, false, true); err != nil {
			return nil, nil
		}
		all, err = contacts.GetAllContacts(ctx)
		if err != nil {
			return nil, sanitize(err, errGroups)
		}
	}
	own := c.device.GetJID().ToNonAD()
	chats := make([]Group, 0, len(all))
	for jid, info := range all {
		if jid.Server != types.DefaultUserServer || jid.ToNonAD() == own {
			continue
		}
		title := contactTitle(info)
		if title == "" {
			continue
		}
		chats = append(chats, Group{ID: jid.String(), Title: title, Kind: KindChat})
	}
	return chats, nil
}

// contactTitle names a chat: full name, then first, push or business name; unnamed contacts are skipped.
func contactTitle(info types.ContactInfo) string {
	for _, name := range []string{info.FullName, info.FirstName, info.PushName, info.BusinessName} {
		if name != "" {
			return name
		}
	}
	return ""
}

// SendPhoto uploads the JPEG at path and posts it with caption to the group or contact JID id.
func (c *Client) SendPhoto(ctx context.Context, id, path, caption string) error {
	jid, err := types.ParseJID(id)
	if err != nil || (jid.Server != types.GroupServer && jid.Server != types.DefaultUserServer) {
		return errors.New("whatsapp: invalid target id")
	}
	if len([]rune(caption)) > maxCaptionChars {
		return errors.New("whatsapp: caption too long")
	}
	if !c.Linked() {
		return ErrNotLinked
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return errors.New("whatsapp: photo is not a regular file")
	}
	if fi.Size() > maxPhotoBytes {
		return errors.New("whatsapp: photo too large")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return errors.New("whatsapp: cannot read photo")
	}
	if err := c.connect(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrNotSent, err)
	}
	defer c.wa.Disconnect()
	resp, err := c.wa.Upload(ctx, data, whatsmeow.MediaImage)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotSent, sanitize(err, errUpload))
	}
	img := &waE2E.ImageMessage{
		Caption:       proto.String(caption),
		Mimetype:      proto.String("image/jpeg"),
		URL:           proto.String(resp.URL),
		DirectPath:    proto.String(resp.DirectPath),
		MediaKey:      resp.MediaKey,
		FileEncSHA256: resp.FileEncSHA256,
		FileSHA256:    resp.FileSHA256,
		FileLength:    proto.Uint64(resp.FileLength),
	}
	if dims, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		img.Width = proto.Uint32(uint32(dims.Width))
		img.Height = proto.Uint32(uint32(dims.Height))
	}
	_, err = c.wa.SendMessage(ctx, jid, &waE2E.Message{ImageMessage: img})
	return sanitize(err, errSend)
}

// LogOut unlinks the device on WhatsApp's side and deletes the store. The
// store (the account session) is deleted even when WhatsApp cannot be
// reached; LogOut then returns ErrRemoteLogoutFailed.
func (c *Client) LogOut(ctx context.Context) error {
	c.stopPairing()
	remoteErr := error(nil)
	if c.hasDevice() {
		remoteErr = c.remoteLogout(ctx)
	}
	if c.container != nil {
		_ = c.container.Close()
		c.container = nil
	}
	c.device = nil
	for _, suffix := range []string{"", "-wal", "-shm", "-journal", pendingSuffix, linkedSuffix} {
		if err := os.Remove(c.cfg.DBPath + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("whatsapp: cannot delete store")
		}
	}
	c.pending = false
	return remoteErr
}

func (c *Client) remoteLogout(ctx context.Context) error {
	if err := c.connect(ctx); err != nil {
		if errors.Is(err, ErrNotLinked) {
			return nil // WhatsApp already dropped this device.
		}
		return ErrRemoteLogoutFailed
	}
	defer c.wa.Disconnect()
	if err := c.wa.Logout(ctx); err != nil {
		return ErrRemoteLogoutFailed
	}
	return nil
}

// Close releases the store.
func (c *Client) Close() error {
	c.stopPairing()
	c.trace.end()
	if c.wa != nil {
		c.wa.Disconnect()
	}
	if c.container != nil {
		return c.container.Close()
	}
	return nil
}

// connect connects and waits until the session is logged in. On success the caller must Disconnect.
func (c *Client) connect(ctx context.Context) error {
	if !c.hasDevice() {
		return ErrNotLinked
	}
	if c.wa == nil {
		c.wa = c.newClient(c.device, false)
	}
	// result receives nil on Connected and ErrNotLinked when WhatsApp
	// removed this device (unlinked on the phone or expired).
	result := make(chan error, 1)
	id := c.wa.AddEventHandler(func(evt any) {
		var outcome error
		switch evt.(type) {
		case *events.Connected:
		case *events.LoggedOut:
			outcome = ErrNotLinked
		case *events.ClientOutdated:
			outcome = errOutdated
		case *events.TemporaryBan:
			outcome = errTempBan
		case *events.ConnectFailure:
			outcome = errConnect
		default:
			return
		}
		select {
		case result <- outcome:
		default:
		}
	})
	defer c.wa.RemoveEventHandler(id)
	if err := c.wa.ConnectContext(ctx); err != nil {
		return sanitize(err, errConnect)
	}
	// Not IsLoggedIn: whatsmeow keeps that flag set after Disconnect, so a reused client would send too early.
	select {
	case err := <-result:
		if err != nil {
			c.wa.Disconnect()
		}
		return err
	case <-ctx.Done():
		c.wa.Disconnect()
		return ctx.Err()
	}
}

// ownIsAdmin reports whether the account (own phone JID or own LID, both
// without device part) is an admin of the group.
func ownIsAdmin(info *types.GroupInfo, own, lid types.JID) bool {
	for _, p := range info.Participants {
		if !p.IsAdmin && !p.IsSuperAdmin {
			continue
		}
		if own.User != "" && (p.JID.ToNonAD() == own || p.PhoneNumber.ToNonAD() == own) {
			return true
		}
		if lid.User != "" && (p.JID.ToNonAD() == lid || p.LID.ToNonAD() == lid) {
			return true
		}
	}
	return false
}
