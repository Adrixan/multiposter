// Package telegram posts photos to Telegram groups as the user's own account (MTProto user session through
// github.com/gotd/td). Contract: docs/concept.md and the delegate task spec.
package telegram

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/message/styling"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// ErrNotAuthorized is returned by calls that need a signed-in session.
var ErrNotAuthorized = errors.New("telegram: not signed in")

// ErrPasswordNeeded is returned by SignIn when the account has two-step verification; call CheckPassword next.
var ErrPasswordNeeded = errors.New("telegram: two-step password needed")

// ErrBadPhone is returned when the phone number is missing or not in international format.
var ErrBadPhone = errors.New("telegram: invalid phone number")

// ErrCodeInvalid is returned when the login code is wrong, empty or expired.
var ErrCodeInvalid = errors.New("telegram: login code is invalid or expired")

// ErrPasswordInvalid is returned when the two-step password is wrong.
var ErrPasswordInvalid = errors.New("telegram: two-step password is invalid")

// ErrTooManyTries is returned when Telegram rate-limits sign-in attempts.
var ErrTooManyTries = errors.New("telegram: too many tries")

// ErrNotSent marks a SendPhoto failure that is certain: nothing was posted, so sending again cannot post twice.
var ErrNotSent = errors.New("telegram: photo was not sent")

// ErrAppRejected is returned when Telegram rejects the app's api_id.
var ErrAppRejected = errors.New("telegram: app credentials rejected")

var (
	apiHashPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
	phonePattern   = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

	// device names the app honestly in Telegram's list of active sessions.
	device = telegram.DeviceConfig{
		DeviceModel:    "Multiposter",
		SystemVersion:  "Android",
		AppVersion:     "0.1.2",
		SystemLangCode: "de-AT",
		LangCode:       "de",
	}
)

// Config holds the user's own API credentials from my.telegram.org and the session file path in app storage.
type Config struct {
	APIID       int
	APIHash     string
	SessionPath string
}

// Kinds of targets: groups (basic groups, supergroups, forums) and one-to-one chats with users.
const (
	KindGroup = "group"
	KindChat  = "chat"
)

// Group is a chat the account can post to. ID is an opaque peer reference that SendPhoto accepts back.
// Kind is KindGroup or KindChat so the app can show sections.
type Group struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
}

// Client is a Telegram user client. Methods are safe for sequential use; callers do not share it between
// goroutines.
type Client struct {
	cfg      Config
	phone    string
	codeHash string
	run      func(context.Context, func(context.Context, tg.Invoker) error) error
}

// New validates cfg and returns a client. It does not connect.
func New(cfg Config) (*Client, error) {
	if cfg.APIID <= 0 || !apiHashPattern.MatchString(cfg.APIHash) || cfg.SessionPath == "" {
		return nil, errors.New("telegram: invalid configuration")
	}
	dir := filepath.Dir(cfg.SessionPath)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, errors.New("telegram: session directory is unavailable")
	}
	file, err := os.OpenFile(cfg.SessionPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, errors.New("telegram: session storage is unavailable")
	}
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return nil, errors.New("telegram: session storage is unavailable")
	}
	if err := file.Close(); err != nil {
		return nil, errors.New("telegram: session storage is unavailable")
	}

	c := &Client{cfg: cfg}
	c.run = func(ctx context.Context, fn func(context.Context, tg.Invoker) error) error {
		client := telegram.NewClient(cfg.APIID, cfg.APIHash, telegram.Options{
			SessionStorage: &session.FileStorage{Path: cfg.SessionPath},
			NoUpdates:      true,
			Device:         device,
		})
		return client.Run(ctx, func(runCtx context.Context) error {
			return fn(runCtx, client)
		})
	}
	return c, nil
}

// RequestCode sends a login code to phone (international format, e.g. +43...).
func (c *Client) RequestCode(ctx context.Context, phone string) error {
	c.phone, c.codeHash = "", ""
	phone = normalizePhone(phone)
	if !phonePattern.MatchString(phone) {
		return ErrBadPhone
	}
	var hash string
	err := c.run(ctx, func(runCtx context.Context, invoker tg.Invoker) error {
		raw := tg.NewClient(invoker)
		result, err := auth.NewClient(raw, rand.Reader, c.cfg.APIID, c.cfg.APIHash).SendCode(
			runCtx, phone, auth.SendCodeOptions{},
		)
		if err != nil {
			return err
		}
		switch sent := result.(type) {
		case *tg.AuthSentCode:
			hash = sent.PhoneCodeHash
		case *tg.AuthSentCodeSuccess:
			return nil
		default:
			return errors.New("telegram: unsupported code response")
		}
		return nil
	})
	if err != nil {
		return safeRPCError("request code", err)
	}
	c.phone, c.codeHash = phone, hash
	return nil
}

// SignIn completes the login with the code from RequestCode. Returns ErrPasswordNeeded for 2FA accounts.
func (c *Client) SignIn(ctx context.Context, code string) error {
	if c.phone == "" || c.codeHash == "" {
		return errors.New("telegram: request a code first")
	}
	err := c.run(ctx, func(runCtx context.Context, invoker tg.Invoker) error {
		raw := tg.NewClient(invoker)
		_, err := auth.NewClient(raw, rand.Reader, c.cfg.APIID, c.cfg.APIHash).SignIn(
			runCtx, c.phone, code, c.codeHash,
		)
		return err
	})
	if errors.Is(err, auth.ErrPasswordAuthNeeded) {
		return ErrPasswordNeeded
	}
	if err != nil {
		return safeRPCError("sign in", err)
	}
	c.phone, c.codeHash = "", ""
	return nil
}

// CheckPassword completes a 2FA login.
func (c *Client) CheckPassword(ctx context.Context, password string) error {
	err := c.run(ctx, func(runCtx context.Context, invoker tg.Invoker) error {
		_, err := auth.NewClient(tg.NewClient(invoker), rand.Reader, c.cfg.APIID, c.cfg.APIHash).Password(runCtx, password)
		return err
	})
	if err != nil {
		return safeRPCError("password check", err)
	}
	c.phone, c.codeHash = "", ""
	return nil
}

// Authorized reports whether the stored session is signed in.
func (c *Client) Authorized(ctx context.Context) (bool, error) {
	var authorized bool
	err := c.run(ctx, func(runCtx context.Context, invoker tg.Invoker) error {
		status, err := auth.NewClient(tg.NewClient(invoker), rand.Reader, c.cfg.APIID, c.cfg.APIHash).Status(runCtx)
		if err != nil {
			return err
		}
		authorized = status.Authorized
		return nil
	})
	if err != nil {
		return false, safeRPCError("check authorization", err)
	}
	return authorized, nil
}

// Groups lists basic groups, supergroups, forum groups and one-to-one chats the user can write to, sorted by title.
func (c *Client) Groups(ctx context.Context) ([]Group, error) {
	var groups []Group
	err := c.run(ctx, func(runCtx context.Context, invoker tg.Invoker) error {
		raw := tg.NewClient(invoker)
		status, err := auth.NewClient(raw, rand.Reader, c.cfg.APIID, c.cfg.APIHash).Status(runCtx)
		if err != nil {
			return err
		}
		if !status.Authorized {
			return ErrNotAuthorized
		}
		groups, err = listGroups(runCtx, raw)
		return err
	})
	if errors.Is(err, ErrNotAuthorized) {
		return nil, ErrNotAuthorized
	}
	if err != nil {
		return nil, safeRPCError("list groups", err)
	}
	return groups, nil
}

// SendPhoto posts the JPEG at path as a photo with caption to the group with id.
func (c *Client) SendPhoto(ctx context.Context, id, path, caption string) error {
	peer, err := parseGroupID(id)
	if err != nil {
		return err
	}
	if utf8.RuneCountInString(caption) > 1024 {
		return fmt.Errorf("%w: caption exceeds 1024 characters", ErrNotSent)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%w: photo file is unavailable", ErrNotSent)
	}
	posting := false
	err = c.run(ctx, func(runCtx context.Context, invoker tg.Invoker) error {
		raw := tg.NewClient(invoker)
		status, err := auth.NewClient(raw, rand.Reader, c.cfg.APIID, c.cfg.APIHash).Status(runCtx)
		if err != nil {
			return err
		}
		if !status.Authorized {
			return ErrNotAuthorized
		}
		file, err := uploader.NewUploader(raw).FromPath(runCtx, path)
		if err != nil {
			return err
		}
		posting = true
		_, err = message.NewSender(raw).To(peer).Media(runCtx, message.UploadedPhoto(file, styling.Plain(caption)))
		return err
	})
	if errors.Is(err, ErrNotAuthorized) {
		return ErrNotAuthorized
	}
	if err == nil {
		return nil
	}
	// A 4xx answer is Telegram's refusal; everything else after the request left may still have been posted.
	refused, ok := tgerr.As(err)
	if !posting || (ok && refused.Code >= 400 && refused.Code < 500) {
		return fmt.Errorf("%w: %w", ErrNotSent, safeRPCError("send photo", err))
	}
	return safeRPCError("send photo", err)
}

// LogOut ends the session on Telegram's side and deletes the local session file.
func (c *Client) LogOut(ctx context.Context) error {
	err := c.run(ctx, func(runCtx context.Context, invoker tg.Invoker) error {
		raw := tg.NewClient(invoker)
		client := auth.NewClient(raw, rand.Reader, c.cfg.APIID, c.cfg.APIHash)
		status, err := client.Status(runCtx)
		if err != nil {
			return err
		}
		if status.Authorized {
			_, err = raw.AuthLogOut(runCtx)
			return err
		}
		return nil
	})
	if err != nil {
		return safeRPCError("log out", err)
	}
	if err := os.Remove(c.cfg.SessionPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("telegram: could not remove session")
	}
	c.phone, c.codeHash = "", ""
	return nil
}

func normalizePhone(phone string) string {
	return strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(phone)
}

func safeRPCError(operation string, err error) error {
	switch {
	case tgerr.Is(err, "PHONE_NUMBER_INVALID"):
		return fmt.Errorf("%w: %s failed", ErrBadPhone, operation)
	case tgerr.Is(err, "PHONE_CODE_INVALID", "PHONE_CODE_EXPIRED", "PHONE_CODE_EMPTY"):
		return fmt.Errorf("%w: %s failed", ErrCodeInvalid, operation)
	case errors.Is(err, auth.ErrPasswordInvalid) || tgerr.Is(err, "PASSWORD_HASH_INVALID"):
		return fmt.Errorf("%w: %s failed", ErrPasswordInvalid, operation)
	case tgerr.Is(err, "API_ID_INVALID", "API_ID_PUBLISHED_FLOOD"):
		return fmt.Errorf("%w: %s failed", ErrAppRejected, operation)
	}
	if wait, ok := tgerr.AsFloodWait(err); ok {
		return fmt.Errorf("%w: %s failed: wait %d seconds", ErrTooManyTries, operation, int(wait.Seconds()))
	}
	if tgerr.Is(err, "PHONE_NUMBER_FLOOD", "PHONE_PASSWORD_FLOOD") {
		return fmt.Errorf("%w: %s failed", ErrTooManyTries, operation)
	}
	return fmt.Errorf("telegram: %s failed", operation)
}

func parseGroupID(id string) (tg.InputPeerClass, error) {
	parts := strings.Split(id, ":")
	if len(parts) == 2 && parts[0] == "chat" {
		chatID, err := strconv.ParseInt(parts[1], 10, 64)
		if err == nil && chatID > 0 {
			return &tg.InputPeerChat{ChatID: chatID}, nil
		}
	}
	if len(parts) == 3 && parts[0] == "channel" {
		channelID, idErr := strconv.ParseInt(parts[1], 10, 64)
		accessHash, hashErr := strconv.ParseInt(parts[2], 10, 64)
		if idErr == nil && hashErr == nil && channelID > 0 && accessHash != 0 {
			return &tg.InputPeerChannel{ChannelID: channelID, AccessHash: accessHash}, nil
		}
	}
	if len(parts) == 3 && parts[0] == "user" {
		userID, idErr := strconv.ParseInt(parts[1], 10, 64)
		accessHash, hashErr := strconv.ParseInt(parts[2], 10, 64)
		if idErr == nil && hashErr == nil && userID > 0 && accessHash != 0 {
			return &tg.InputPeerUser{UserID: userID, AccessHash: accessHash}, nil
		}
	}
	return nil, errors.New("telegram: invalid group ID")
}

func listGroups(ctx context.Context, raw *tg.Client) ([]Group, error) {
	groups := make([]Group, 0)
	offsetID, offsetDate := 0, 0
	var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
	for {
		response, err := raw.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			OffsetID: offsetID, OffsetDate: offsetDate, OffsetPeer: offsetPeer, Limit: 100,
		})
		if err != nil {
			return nil, err
		}
		dialogs, chats, users, complete, err := responseParts(response)
		if err != nil {
			return nil, err
		}
		chatByID := make(map[int64]tg.ChatClass, len(chats))
		userByID := make(map[int64]*tg.User, len(users))
		for _, chat := range chats {
			switch value := chat.(type) {
			case *tg.Chat:
				chatByID[value.ID] = value
			case *tg.Channel:
				chatByID[value.ID] = value
			}
		}
		for _, user := range users {
			if value, ok := user.(*tg.User); ok {
				userByID[value.ID] = value
			}
		}
		for _, chat := range chats {
			switch value := chat.(type) {
			case *tg.Chat:
				if value.Left || value.Deactivated || (!chatAdmin(value) && banned(value.DefaultBannedRights)) {
					continue
				}
				groups = append(groups, Group{ID: "chat:" + strconv.FormatInt(value.ID, 10), Title: value.Title, Kind: KindGroup})
			case *tg.Channel:
				if value.Left || (!value.Megagroup && !value.Gigagroup) ||
					(!channelAdmin(value) && (banned(value.BannedRights) || banned(value.DefaultBannedRights))) {
					continue
				}
				groups = append(groups, Group{
					ID:    "channel:" + strconv.FormatInt(value.ID, 10) + ":" + strconv.FormatInt(value.AccessHash, 10),
					Title: value.Title,
					Kind:  KindGroup,
				})
			}
		}
		// One-to-one chats: only dialogs with a user peer count as chats; the users list also carries
		// accounts referenced elsewhere. Bots, deleted accounts, self and peers without an access hash
		// cannot receive photos from this client.
		for _, dialog := range dialogs {
			value, ok := dialog.(*tg.Dialog)
			if !ok {
				continue
			}
			peer, ok := value.Peer.(*tg.PeerUser)
			if !ok {
				continue
			}
			user := userByID[peer.UserID]
			if user == nil || user.Self || user.Bot || user.Deleted || user.AccessHash == 0 {
				continue
			}
			groups = append(groups, Group{
				ID:    "user:" + strconv.FormatInt(user.ID, 10) + ":" + strconv.FormatInt(user.AccessHash, 10),
				Title: userTitle(user),
				Kind:  KindChat,
			})
		}
		if complete || len(dialogs) == 0 {
			break
		}
		var next *tg.Dialog
		var nextPeer tg.InputPeerClass
		for i := len(dialogs) - 1; i >= 0; i-- {
			candidate, ok := dialogs[i].(*tg.Dialog)
			if !ok || candidate.TopMessage == offsetID {
				continue
			}
			if peer := inputPeerFor(candidate.Peer, chatByID, userByID); peer != nil {
				next, nextPeer = candidate, peer
				break
			}
		}
		if next == nil {
			break
		}
		offsetID, offsetPeer = next.TopMessage, nextPeer
		offsetDate = messageDate(response, next.TopMessage)
	}
	sort.Slice(groups, func(i, j int) bool {
		left, right := strings.ToLower(groups[i].Title), strings.ToLower(groups[j].Title)
		if left != right {
			return left < right
		}
		return groups[i].ID < groups[j].ID
	})
	return groups, nil
}

// userTitle names a one-to-one chat: first and last name, then username, then the bare id.
func userTitle(user *tg.User) string {
	name := strings.TrimSpace(user.FirstName + " " + user.LastName)
	if name != "" {
		return name
	}
	if user.Username != "" {
		return user.Username
	}
	return strconv.FormatInt(user.ID, 10)
}

func responseParts(response tg.MessagesDialogsClass) ([]tg.DialogClass, []tg.ChatClass, []tg.UserClass, bool, error) {
	switch value := response.(type) {
	case *tg.MessagesDialogs:
		return value.Dialogs, value.Chats, value.Users, true, nil
	case *tg.MessagesDialogsSlice:
		return value.Dialogs, value.Chats, value.Users, false, nil
	default:
		return nil, nil, nil, false, errors.New("telegram: unexpected dialogs response")
	}
}

// banned reports whether rights forbid posting a photo with a caption.
func banned(rights tg.ChatBannedRights) bool {
	return rights.SendMessages || rights.SendMedia || rights.SendPhotos
}

// chatAdmin reports whether the own account created or administers a basic
// group; Telegram does not apply default banned rights to admins.
func chatAdmin(chat *tg.Chat) bool {
	_, admin := chat.GetAdminRights()
	return chat.Creator || admin
}

// channelAdmin is chatAdmin for supergroups.
func channelAdmin(channel *tg.Channel) bool {
	_, admin := channel.GetAdminRights()
	return channel.Creator || admin
}

func inputPeerFor(peer tg.PeerClass, chats map[int64]tg.ChatClass, users map[int64]*tg.User) tg.InputPeerClass {
	switch value := peer.(type) {
	case *tg.PeerChat:
		return &tg.InputPeerChat{ChatID: value.ChatID}
	case *tg.PeerChannel:
		if channel, ok := chats[value.ChannelID].(*tg.Channel); ok {
			return &tg.InputPeerChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash}
		}
	case *tg.PeerUser:
		if user := users[value.UserID]; user != nil && user.AccessHash != 0 {
			return &tg.InputPeerUser{UserID: user.ID, AccessHash: user.AccessHash}
		}
	}
	return nil
}

func messageDate(response tg.MessagesDialogsClass, id int) int {
	var messages []tg.MessageClass
	switch value := response.(type) {
	case *tg.MessagesDialogs:
		messages = value.Messages
	case *tg.MessagesDialogsSlice:
		messages = value.Messages
	}
	for _, message := range messages {
		if value, ok := message.(*tg.Message); ok && value.ID == id {
			return value.Date
		}
	}
	return 0
}
