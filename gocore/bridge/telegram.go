package bridge

import (
	"context"
	"errors"

	"github.com/Adrixan/multiposter/gocore/telegram"
	"github.com/Adrixan/multiposter/gocore/whatsapp"
)

// telegramAPI is the part of telegram.Client the bridge uses; tests replace it with a fake.
type telegramAPI interface {
	RequestCode(ctx context.Context, phone string) error
	SignIn(ctx context.Context, code string) error
	CheckPassword(ctx context.Context, password string) error
	Authorized(ctx context.Context) (bool, error)
	Groups(ctx context.Context) ([]telegram.Group, error)
	SendPhoto(ctx context.Context, id, path, caption string) error
	LogOut(ctx context.Context) error
}

// Telegram wraps a Telegram user client for the app.
type Telegram struct {
	api telegramAPI
	r   *runner
}

// NewTelegram validates the user's own API credentials and the session path in app storage. It does not
// connect.
func NewTelegram(apiID int, apiHash, sessionPath string) (*Telegram, error) {
	c, err := telegram.New(telegram.Config{APIID: apiID, APIHash: apiHash, SessionPath: sessionPath})
	if err != nil {
		return nil, err
	}
	return &Telegram{api: c, r: newRunner()}, nil
}

// RequestCode asks Telegram to send a login code to phone (international format, e.g. +43...).
func (t *Telegram) RequestCode(phone string) error {
	return t.r.run(loginTimeout, func(ctx context.Context) error { return t.api.RequestCode(ctx, phone) })
}

// SignIn completes the login with the code. It returns true when the account needs its two-step password
// next (then call CheckPassword); that case is not an error.
func (t *Telegram) SignIn(code string) (bool, error) {
	err := t.r.run(loginTimeout, func(ctx context.Context) error { return t.api.SignIn(ctx, code) })
	if errors.Is(err, telegram.ErrPasswordNeeded) {
		return true, nil
	}
	return false, err
}

// CheckPassword completes a login with two-step verification.
func (t *Telegram) CheckPassword(password string) error {
	return t.r.run(loginTimeout, func(ctx context.Context) error { return t.api.CheckPassword(ctx, password) })
}

// Authorized reports whether the stored session is signed in.
func (t *Telegram) Authorized() (bool, error) {
	var ok bool
	err := t.r.run(listTimeout, func(ctx context.Context) error {
		var err error
		ok, err = t.api.Authorized(ctx)
		return err
	})
	return ok, err
}

// GroupsJSON returns the groups and one-to-one chats the account can post to as a JSON array of
// {"id","title","kind"} (kind is "group" or "chat").
func (t *Telegram) GroupsJSON() (string, error) {
	var groups []telegram.Group
	err := t.r.run(listTimeout, func(ctx context.Context) error {
		var err error
		groups, err = t.api.Groups(ctx)
		return err
	})
	if err != nil {
		return "", err
	}
	return groupsJSON(groups)
}

// SendPhoto posts the JPEG at path with caption to the group with id from GroupsJSON.
func (t *Telegram) SendPhoto(id, path, caption string) error {
	return t.r.run(sendTimeout, func(ctx context.Context) error { return t.api.SendPhoto(ctx, id, path, caption) })
}

// LogOut ends the session on Telegram's side and deletes the session file.
func (t *Telegram) LogOut() error {
	return t.r.run(loginTimeout, func(ctx context.Context) error { return t.api.LogOut(ctx) })
}

// Close cancels a running call; the object is unusable afterwards.
func (t *Telegram) Close() { t.r.close() }

// IsNotAuthorized reports whether a message from a failed call means the session is not signed in.
// gomobile turns Go errors into exceptions that keep only the message, hence the string form.
func IsNotAuthorized(message string) bool {
	return containsErr(message, telegram.ErrNotAuthorized)
}

// IsTelegramBadPhone reports whether a failed Telegram call rejected the phone number format.
func IsTelegramBadPhone(message string) bool {
	return containsErr(message, telegram.ErrBadPhone)
}

// IsTelegramCodeInvalid reports whether a failed Telegram SignIn call rejected the login code.
func IsTelegramCodeInvalid(message string) bool {
	return containsErr(message, telegram.ErrCodeInvalid)
}

// IsTelegramPasswordInvalid reports whether a failed Telegram CheckPassword call rejected the 2FA password.
func IsTelegramPasswordInvalid(message string) bool {
	return containsErr(message, telegram.ErrPasswordInvalid)
}

// IsTelegramTooManyTries reports whether Telegram rate-limited sign-in attempts.
func IsTelegramTooManyTries(message string) bool {
	return containsErr(message, telegram.ErrTooManyTries)
}

// IsTelegramAppRejected reports whether Telegram rejected the built-in or stored api_id.
func IsTelegramAppRejected(message string) bool {
	return containsErr(message, telegram.ErrAppRejected)
}

// IsNotSent reports whether a failed Telegram or WhatsApp SendPhoto call certainly posted nothing.
func IsNotSent(message string) bool {
	return containsErr(message, telegram.ErrNotSent) || containsErr(message, whatsapp.ErrNotSent)
}
