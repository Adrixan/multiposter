package bridge

import (
	"context"
	"strings"

	"github.com/Adrixan/multiposter/gocore/myorg"
)

// myorgAPI is the part of myorg.Client the bridge uses; tests replace it with a fake.
type myorgAPI interface {
	RequestCode(ctx context.Context, phone string) error
	Login(ctx context.Context, code string) error
	FetchApp(ctx context.Context) (myorg.Credentials, error)
	Logout(ctx context.Context)
	Diagnosis() string
}

// TelegramApp holds the user's own api_id and api_hash from my.telegram.org. The app keeps them only in
// app-private storage and passes them to NewTelegram.
type TelegramApp struct {
	APIID   int
	APIHash string
}

// MyOrg fetches the user's own Telegram API credentials from my.telegram.org: RequestCode sends a code to
// the Telegram app, Login keeps the web session in memory, FetchApp reads or creates the app entry and signs
// out on success, and Close cancels any running call and signs out.
type MyOrg struct {
	api myorgAPI
	r   *runner
}

// NewMyOrg returns a fetcher. It does not connect.
func NewMyOrg() *MyOrg {
	return &MyOrg{api: myorg.New(), r: newRunner()}
}

// RequestCode asks my.telegram.org to send a code to the Telegram app of phone (international format).
func (m *MyOrg) RequestCode(phone string) error {
	return m.r.run(loginTimeout, func(ctx context.Context) error { return m.api.RequestCode(ctx, phone) })
}

// Login signs into my.telegram.org with the confirmation code and retains the web session in memory.
func (m *MyOrg) Login(code string) error {
	return m.r.run(loginTimeout, func(ctx context.Context) error { return m.api.Login(ctx, code) })
}

// FetchApp reads or creates the app entry using the retained web session and signs out on success.
func (m *MyOrg) FetchApp() (*TelegramApp, error) {
	var app *TelegramApp
	err := m.r.run(loginTimeout, func(ctx context.Context) error {
		creds, err := m.api.FetchApp(ctx)
		if err != nil {
			return err
		}
		app = &TelegramApp{APIID: creds.APIID, APIHash: creds.APIHash}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return app, nil
}

// Diagnosis returns a privacy-safe structural summary from the last layout-changed failure, or "".
func (m *MyOrg) Diagnosis() string {
	return m.api.Diagnosis()
}

// Close cancels a running call, signs out of my.telegram.org and clears cookies; the object is unusable afterwards.
func (m *MyOrg) Close() {
	m.r.close()
	m.api.Logout(context.Background())
}

// IsMyOrgCodeInvalid reports whether a failed Login means the code was wrong or expired.
func IsMyOrgCodeInvalid(message string) bool { return containsErr(message, myorg.ErrCodeInvalid) }

// IsMyOrgTooManyTries reports whether my.telegram.org asks to wait before trying again.
func IsMyOrgTooManyTries(message string) bool { return containsErr(message, myorg.ErrTooManyTries) }

// IsMyOrgBadPhone reports whether the phone number was not in international format or rejected.
func IsMyOrgBadPhone(message string) bool { return containsErr(message, myorg.ErrBadPhone) }

// IsMyOrgNetwork reports whether a my.telegram.org request failed due to a network error.
func IsMyOrgNetwork(message string) bool { return containsErr(message, myorg.ErrNetwork) }

// IsMyOrgSignedOut reports whether my.telegram.org redirected to /auth (session signed out or expired).
func IsMyOrgSignedOut(message string) bool { return containsErr(message, myorg.ErrSignedOut) }

// IsMyOrgUnavailable reports whether my.telegram.org changed its pages or refused to create the app
// entry; the app then offers retry, manual entry and diagnosis copy.
func IsMyOrgUnavailable(message string) bool {
	return containsErr(message, myorg.ErrLayoutChanged) || containsErr(message, myorg.ErrCreateFailed)
}

func containsErr(message string, err error) bool {
	return strings.Contains(message, err.Error())
}
