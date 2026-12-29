// Package signal posts photos to Signal groups and chats as a linked device of the user's account
// (go.mau.fi/mautrix-signal/pkg/signalmeow, SQLite store through modernc.org/sqlite). Linking needs the
// phone's own Signal app to scan a QR code from a second screen; see docs/signal.md.
package signal

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-signal/pkg/libsignalgo"
	"go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/store"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/types"
	"google.golang.org/protobuf/proto"
)

// Failure is a stable reason token; the app maps it to its own texts. Error texts never carry library
// messages, names, numbers, keys or paths.
type Failure string

const (
	FailureBadInput           Failure = "bad_input"
	FailureNotLinked          Failure = "not_linked"
	FailureAlreadyLinked      Failure = "already_linked"
	FailureStore              Failure = "store"
	FailureClosed             Failure = "closed"
	FailureTimeout            Failure = "timeout"
	FailureNetwork            Failure = "network"
	FailureUpload             Failure = "upload"
	FailureSend               Failure = "send"
	FailurePartial            Failure = "partial"
	FailureMaybeDelivered     Failure = "maybe_delivered"
	FailureRemoteLogoutFailed Failure = "remote_logout_failed"
	FailureLinkExpired        Failure = "link_expired"
	FailureLinkCanceled       Failure = "link_canceled"
	FailureLinkNetwork        Failure = "link_network"
	FailureLinkRejected       Failure = "link_rejected"
	FailureLinkOutdated       Failure = "link_outdated"
	FailureLinkUnknown        Failure = "link_unknown"
)

const failurePrefix = "multiposter.signal:"

func (f Failure) Error() string { return failurePrefix + string(f) }

// Token matches whole messages only, like social.Token. Never return arbitrary library text.
func Token(message string) string {
	s, ok := strings.CutPrefix(message, failurePrefix)
	if ok {
		switch Failure(s) {
		case FailureBadInput, FailureNotLinked, FailureAlreadyLinked, FailureStore, FailureClosed,
			FailureTimeout, FailureNetwork, FailureUpload, FailureSend, FailurePartial,
			FailureMaybeDelivered, FailureRemoteLogoutFailed, FailureLinkExpired, FailureLinkCanceled,
			FailureLinkNetwork, FailureLinkRejected, FailureLinkOutdated, FailureLinkUnknown:
			return s
		}
	}
	return ""
}

// errDeviceGone: Signal no longer knows this device (unlinked on the phone or expired).
var errDeviceGone = errors.New("signal: device removed")

// sanitize keeps cancellation (callers check it), turns a deadline into FailureTimeout and replaces any
// other error with generic.
func sanitize(err, generic error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return FailureTimeout
	}
	return generic
}

const (
	maxPhotoBytes = 16 << 20
	// maxInlineBodyBytes: Signal carries a body over 2 KiB as a text attachment
	// (Signal-Android SignalServiceMessageLimits.MAX_INLINE_BODY_SIZE_BYTES); signalmeow does not do this.
	maxInlineBodyBytes = 2048
)

// Config holds the path of the SQLite store in app storage and the device name shown under
// Signal > Settings > Linked devices.
type Config struct {
	DBPath     string
	DeviceName string
}

// Kinds of targets: groups the account belongs to and one-to-one chats (contacts and Note to Self).
const (
	KindGroup = "group"
	KindChat  = "chat"
)

// Group is a target the account can post to. ID is the group identifier (base64) or the contact's ACI
// UUID. Kind is KindGroup or KindChat so the app can show sections.
type Group struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
}

// meowAPI is the part of signalmeow this package uses; tests replace it with a fake.
type meowAPI interface {
	// Provision starts a linked-device attempt. The channel must be drained until it closes.
	Provision(ctx context.Context, deviceName string) chan signalmeow.ProvisioningResponse
	// Device returns the stored device, nil when there is none. A read failure is an error.
	Device(ctx context.Context) (*store.Device, error)
	// Connect opens the receive loops and waits until the device is logged in.
	Connect(ctx context.Context, dev *store.Device) (meowConn, error)
	// Close releases the store.
	Close() error
}

// meowConn is one connected session; every call owns its connection and closes it afterwards.
type meowConn interface {
	// SyncStorage fetches the storage service (group master keys, contacts, account record) and lets
	// pending messages arrive and be acknowledged.
	SyncStorage(ctx context.Context) error
	GroupIDs(ctx context.Context) ([]types.GroupIdentifier, error)
	Group(ctx context.Context, gid types.GroupIdentifier) (*signalmeow.Group, error)
	Contacts(ctx context.Context) ([]*types.Recipient, error)
	OwnName(ctx context.Context) string
	Upload(ctx context.Context, body []byte) (*signalpb.AttachmentPointer, error)
	SendGroup(ctx context.Context, gid types.GroupIdentifier, content *signalpb.Content) (*signalmeow.GroupMessageSendResult, error)
	SendContact(ctx context.Context, to libsignalgo.ServiceID, content *signalpb.Content) signalmeow.SendMessageResult
	Unlink(ctx context.Context) error
	// Lost reports whether the connection dropped while it was open.
	Lost() bool
	Close() error
}

// newMeow opens the real store; tests replace it.
var newMeow = openMeow

// Client is a Signal linked-device client. It connects only for the duration of a call; a linking
// attempt keeps its provisioning socket from StartLink until WaitLinked returns.
type Client struct {
	cfg Config
	api meowAPI
	mu  sync.Mutex // guards link and closed
	// link is the running StartLink attempt, nil when none runs.
	link   *linkAttempt
	closed bool
}

// New opens (or creates) the store in its own 0700 directory with 0600 files. It does not connect.
func New(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.DBPath == "" || filepath.Clean(cfg.DBPath) != cfg.DBPath {
		return nil, FailureBadInput
	}
	dir := filepath.Dir(cfg.DBPath)
	if dir == "." || dir == "/" {
		return nil, FailureBadInput
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, FailureStore
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		return nil, FailureStore
	}
	if cfg.DeviceName == "" {
		cfg.DeviceName = "Multiposter"
	}
	api, err := newMeow(ctx, cfg)
	if err != nil {
		return nil, sanitize(err, FailureStore)
	}
	return &Client{cfg: cfg, api: api}, nil
}

// Linked reports whether the store holds a linked device. A damaged or unreadable store is an error,
// never "not linked".
func (c *Client) Linked() (bool, error) {
	if c.isClosed() {
		return false, FailureClosed
	}
	dev, err := c.api.Device(context.Background())
	if err != nil {
		return false, FailureStore
	}
	return dev != nil && dev.IsDeviceLoggedIn(), nil
}

func (c *Client) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// Groups lists the groups the account may post to plus one-to-one chats with named contacts and Note to
// Self, sorted by title. It syncs the storage service first, so group keys and contacts arrive even
// right after linking. Groups the account left and announcement-only groups without admin rights are
// left out.
func (c *Client) Groups(ctx context.Context) ([]Group, error) {
	if c.isClosed() {
		return nil, FailureClosed
	}
	dev, conn, err := c.session(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := conn.SyncStorage(ctx); err != nil {
		return nil, sanitize(err, FailureNetwork)
	}
	ids, err := conn.GroupIDs(ctx)
	if err != nil {
		return nil, sanitize(err, FailureStore)
	}
	groups := make([]Group, 0, len(ids))
	for _, id := range ids {
		g, err := conn.Group(ctx, id)
		if err != nil {
			if errors.Is(err, signalmeow.AuthorizationFailedError) || errors.Is(err, signalmeow.NotFoundError) ||
				errors.Is(err, signalmeow.ErrGroupMasterKeyNotFound) {
				continue // the account left, or the group is gone
			}
			return nil, sanitize(err, FailureNetwork)
		}
		if g.Terminated {
			continue
		}
		if g.AnnouncementsOnly && !groupAdmin(g, dev.ACI) {
			continue
		}
		title := g.Title
		if title == "" {
			title = string(id)
		}
		groups = append(groups, Group{ID: string(id), Title: title, Kind: KindGroup})
	}
	contacts, err := conn.Contacts(ctx)
	if err != nil {
		return nil, sanitize(err, FailureStore)
	}
	for _, r := range contacts {
		if r.ACI == uuid.Nil || r.ACI == dev.ACI || r.Blocked {
			continue
		}
		title := contactTitle(r)
		if title == "" {
			continue
		}
		groups = append(groups, Group{ID: r.ACI.String(), Title: title, Kind: KindChat})
	}
	if name := conn.OwnName(ctx); name != "" {
		groups = append(groups, Group{ID: dev.ACI.String(), Title: name, Kind: KindChat})
	}
	sort.Slice(groups, func(i, j int) bool {
		a, b := strings.ToLower(groups[i].Title), strings.ToLower(groups[j].Title)
		if a != b {
			return a < b
		}
		return groups[i].ID < groups[j].ID
	})
	return groups, nil
}

// session checks the link and opens a connection. On success the caller must Close it.
func (c *Client) session(ctx context.Context) (*store.Device, meowConn, error) {
	dev, err := c.api.Device(ctx)
	if err != nil {
		return nil, nil, sanitize(err, FailureStore)
	}
	if dev == nil || !dev.IsDeviceLoggedIn() {
		return nil, nil, FailureNotLinked
	}
	conn, err := c.api.Connect(ctx, dev)
	if err != nil {
		if errors.Is(err, errDeviceGone) {
			return nil, nil, FailureNotLinked
		}
		return nil, nil, sanitize(err, FailureNetwork)
	}
	return dev, conn, nil
}

// groupAdmin reports whether the account is an administrator of the group.
func groupAdmin(g *signalmeow.Group, own uuid.UUID) bool {
	for _, m := range g.Members {
		if m.ACI == own && m.Role == signalmeow.GroupMember_ADMINISTRATOR {
			return true
		}
	}
	return false
}

// contactTitle names a chat: system contact name, then nickname, then profile name; unnamed contacts
// are skipped.
func contactTitle(r *types.Recipient) string {
	for _, name := range []string{r.ContactName, r.Nickname, r.Profile.Name} {
		if name != "" {
			return name
		}
	}
	return ""
}

// SendPhoto uploads the JPEG at path and posts it with caption to the group or chat id. A caption over
// 2 KiB travels as a text attachment, as Signal's own clients do. Group disappearing-message timers are
// respected. FailurePartial means some recipients got the photo; FailureMaybeDelivered means a timeout
// or a lost connection hit during sending, so the photo may already be delivered: check Signal before
// repeating.
func (c *Client) SendPhoto(ctx context.Context, id, path, caption string) error {
	if c.isClosed() {
		return FailureClosed
	}
	gid, aci, isGroup, err := parseTarget(id)
	if err != nil {
		return err
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return FailureBadInput
	}
	if fi.Size() > maxPhotoBytes {
		return FailureBadInput
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return FailureBadInput
	}
	_, conn, err := c.session(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	pointer, err := conn.Upload(ctx, data)
	if err != nil {
		return sanitize(err, FailureUpload)
	}
	pointer.ContentType = proto.String("image/jpeg")
	if dims, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		pointer.Width = proto.Uint32(uint32(dims.Width))
		pointer.Height = proto.Uint32(uint32(dims.Height))
	}
	dm := &signalpb.DataMessage{
		Attachments: []*signalpb.AttachmentPointer{pointer},
		Timestamp:   proto.Uint64(uint64(time.Now().UnixMilli())),
	}
	if len(caption) > maxInlineBodyBytes {
		text, err := conn.Upload(ctx, []byte(caption))
		if err != nil {
			return sanitize(err, FailureUpload)
		}
		text.ContentType = proto.String("text/plain")
		text.FileName = proto.String("long-message.txt")
		dm.Attachments = append(dm.Attachments, text)
	} else if caption != "" {
		dm.Body = proto.String(caption)
	}
	if isGroup {
		g, err := conn.Group(ctx, gid)
		if err != nil {
			return sanitize(err, FailureSend)
		}
		if g.DisappearingMessagesDuration > 0 {
			dm.ExpireTimer = proto.Uint32(g.DisappearingMessagesDuration)
		}
		res, err := conn.SendGroup(ctx, gid, signalmeow.WrapDataMessage(dm))
		return groupSendOutcome(ctx, conn, res, err)
	}
	res := conn.SendContact(ctx, libsignalgo.NewACIServiceID(aci), signalmeow.WrapDataMessage(dm))
	if res.WasSuccessful {
		return nil
	}
	if ctx.Err() != nil || conn.Lost() {
		return FailureMaybeDelivered
	}
	return FailureSend
}

// groupSendOutcome turns a group send result into the app's tokens: nobody reached is a plain failure,
// some recipients missed is partial, and a timeout or lost connection during sending may already have
// delivered the photo.
func groupSendOutcome(ctx context.Context, conn meowConn, res *signalmeow.GroupMessageSendResult, err error) error {
	if err == nil {
		switch {
		case res == nil:
			return FailureSend
		case len(res.SuccessfullySentTo) == 0 && len(res.FailedToSendTo) > 0:
			return FailureSend
		case len(res.FailedToSendTo) > 0:
			return FailurePartial
		default:
			return nil // includes a group whose only member is the account itself
		}
	}
	if res != nil && len(res.SuccessfullySentTo) > 0 {
		return FailurePartial
	}
	if ctx.Err() != nil || conn.Lost() {
		return FailureMaybeDelivered
	}
	return FailureSend
}

// parseTarget accepts a contact ACI UUID or a base64 group identifier.
func parseTarget(id string) (types.GroupIdentifier, uuid.UUID, bool, error) {
	if aci, err := uuid.Parse(id); err == nil {
		return "", aci, false, nil
	}
	gid := types.GroupIdentifier(id)
	if _, err := gid.Bytes(); err != nil {
		return "", uuid.Nil, false, FailureBadInput
	}
	return gid, uuid.Nil, true, nil
}

// LogOut removes the device on Signal's side and deletes the store. The store (the account session) is
// deleted even when Signal cannot be reached; LogOut then returns FailureRemoteLogoutFailed and the
// user removes the device under Signal > Settings > Linked devices.
func (c *Client) LogOut(ctx context.Context) error {
	c.stopLink()
	if c.isClosed() {
		return FailureClosed
	}
	remoteErr := error(nil)
	dev, err := c.api.Device(ctx)
	if err == nil && dev != nil && dev.IsDeviceLoggedIn() {
		remoteErr = c.remoteLogout(ctx, dev)
	}
	_ = c.api.Close()
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(c.cfg.DBPath + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return FailureStore
		}
	}
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return remoteErr
}

func (c *Client) remoteLogout(ctx context.Context, dev *store.Device) error {
	conn, err := c.api.Connect(ctx, dev)
	if err != nil {
		if errors.Is(err, errDeviceGone) {
			return nil // Signal already dropped this device.
		}
		return FailureRemoteLogoutFailed
	}
	defer conn.Close()
	if err := conn.Unlink(ctx); err != nil {
		return FailureRemoteLogoutFailed
	}
	return nil
}

// Close cancels a running linking attempt and releases the store.
func (c *Client) Close() error {
	c.stopLink()
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return c.api.Close()
}
