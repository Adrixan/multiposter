package bridge

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Adrixan/multiposter/gocore/myorg"
	"github.com/Adrixan/multiposter/gocore/telegram"
	"github.com/Adrixan/multiposter/gocore/whatsapp"
)

type fakeTelegram struct {
	signInErr error
	groups    []telegram.Group
	sent      []string
	panicSend bool
	block     bool
	started   chan struct{}
}

func (f *fakeTelegram) RequestCode(context.Context, string) error { return nil }
func (f *fakeTelegram) SignIn(context.Context, string) error      { return f.signInErr }
func (f *fakeTelegram) CheckPassword(context.Context, string) error {
	return nil
}
func (f *fakeTelegram) Authorized(context.Context) (bool, error) { return true, nil }
func (f *fakeTelegram) Groups(context.Context) ([]telegram.Group, error) {
	return f.groups, nil
}

func (f *fakeTelegram) SendPhoto(ctx context.Context, id, path, caption string) error {
	if f.panicSend {
		panic("secret caption " + caption)
	}
	if f.block {
		close(f.started)
		<-ctx.Done()
		return ctx.Err()
	}
	f.sent = append(f.sent, id+"|"+path+"|"+caption)
	return nil
}
func (f *fakeTelegram) LogOut(context.Context) error { return nil }

type fakeWhatsApp struct {
	closed  atomic.Bool
	started chan struct{}
}

func (f *fakeWhatsApp) Linked() bool { return false }
func (f *fakeWhatsApp) PairCode(context.Context, string) (string, error) {
	return "ABCD1234", nil
}

func (f *fakeWhatsApp) RefreshPairCode(context.Context) (string, error) {
	return "", &whatsapp.LinkError{Reason: whatsapp.ReasonDisconnected}
}
func (f *fakeWhatsApp) Diagnosis() string { return "reason=disconnected" }

func (f *fakeWhatsApp) WaitPaired(ctx context.Context) error {
	close(f.started)
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeWhatsApp) Groups(context.Context) ([]whatsapp.Group, error) {
	return []whatsapp.Group{{ID: "1@g.us", Title: "Familie", Kind: whatsapp.KindGroup}}, nil
}
func (f *fakeWhatsApp) SendPhoto(context.Context, string, string, string) error { return nil }
func (f *fakeWhatsApp) LogOut(context.Context) error                            { return whatsapp.ErrNotLinked }

func (f *fakeWhatsApp) Close() error {
	f.closed.Store(true)
	return nil
}

func TestSignInReportsPasswordNeededWithoutError(t *testing.T) {
	tg := &Telegram{api: &fakeTelegram{signInErr: telegram.ErrPasswordNeeded}, r: newRunner()}
	need, err := tg.SignIn("12345")
	if err != nil || !need {
		t.Fatalf("SignIn = %v, %v; want true, nil", need, err)
	}
	tg.api = &fakeTelegram{signInErr: errors.New("telegram: code invalid")}
	need, err = tg.SignIn("12345")
	if err == nil || need {
		t.Fatalf("SignIn = %v, %v; want false, error", need, err)
	}
}

func TestGroupsJSON(t *testing.T) {
	tg := &Telegram{api: &fakeTelegram{}, r: newRunner()}
	got, err := tg.GroupsJSON()
	if err != nil || got != "[]" {
		t.Fatalf("empty GroupsJSON = %q, %v; want [], nil", got, err)
	}
	tg.api = &fakeTelegram{groups: []telegram.Group{{ID: "chat:1", Title: "Laufgruppe \"Graz\"", Kind: telegram.KindGroup}}}
	got, err = tg.GroupsJSON()
	want := `[{"id":"chat:1","title":"Laufgruppe \"Graz\"","kind":"group"}]`
	if err != nil || got != want {
		t.Fatalf("GroupsJSON = %q, %v; want %q", got, err, want)
	}
	wa := &WhatsApp{api: &fakeWhatsApp{}, r: newRunner()}
	got, err = wa.GroupsJSON()
	if err != nil || got != `[{"id":"1@g.us","title":"Familie","kind":"group"}]` {
		t.Fatalf("WhatsApp GroupsJSON = %q, %v", got, err)
	}
}

func TestSendPhotoPassesArguments(t *testing.T) {
	f := &fakeTelegram{}
	tg := &Telegram{api: f, r: newRunner()}
	if err := tg.SendPhoto("chat:1", "/data/x.jpg", "Guten Morgen!"); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 1 || f.sent[0] != "chat:1|/data/x.jpg|Guten Morgen!" {
		t.Fatalf("sent = %v", f.sent)
	}
}

func TestPanicBecomesErrorWithoutItsValue(t *testing.T) {
	tg := &Telegram{api: &fakeTelegram{panicSend: true}, r: newRunner()}
	err := tg.SendPhoto("chat:1", "/data/x.jpg", "Guten Morgen!")
	if !errors.Is(err, errInternal) {
		t.Fatalf("err = %v; want errInternal", err)
	}
	if strings.Contains(err.Error(), "Guten Morgen") {
		t.Fatalf("error leaks the panic value: %v", err)
	}
	// The runner stays usable after a panic.
	tg.api = &fakeTelegram{}
	if err := tg.SendPhoto("chat:1", "/data/x.jpg", "x"); err != nil {
		t.Fatalf("after panic: %v", err)
	}
}

func TestCloseCancelsRunningCall(t *testing.T) {
	f := &fakeTelegram{block: true, started: make(chan struct{})}
	tg := &Telegram{api: f, r: newRunner()}
	done := make(chan error, 1)
	go func() { done <- tg.SendPhoto("chat:1", "/data/x.jpg", "x") }()
	<-f.started
	tg.Close()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v; want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not cancel the running call")
	}
	if err := tg.SendPhoto("chat:1", "/data/x.jpg", "x"); !errors.Is(err, errClosed) {
		t.Fatalf("after Close: %v; want errClosed", err)
	}
}

func TestTimeoutNamesSeconds(t *testing.T) {
	r := newRunner()
	err := r.run(20*time.Millisecond, func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	if err == nil || !strings.Contains(err.Error(), "no answer within 0 seconds") {
		t.Fatalf("err = %v", err)
	}
}

func TestWhatsAppCloseEndsWaitPairedAndReleasesStore(t *testing.T) {
	f := &fakeWhatsApp{started: make(chan struct{})}
	wa := &WhatsApp{api: f, r: newRunner()}
	code, err := wa.PairCode("436601234567")
	if err != nil || code != "ABCD1234" {
		t.Fatalf("PairCode = %q, %v", code, err)
	}
	done := make(chan error, 1)
	go func() { done <- wa.WaitPaired() }()
	<-f.started
	if err := wa.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("WaitPaired err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not end WaitPaired")
	}
	if !f.closed.Load() {
		t.Fatal("store not closed")
	}
}

func TestErrorClassifiers(t *testing.T) {
	if !IsNotAuthorized("no answer within 90 seconds: " + telegram.ErrNotAuthorized.Error()) {
		t.Fatal("wrapped not-authorized message not recognised")
	}
	if IsNotAuthorized("telegram: code invalid") {
		t.Fatal("false positive")
	}
	wa := &WhatsApp{api: &fakeWhatsApp{}, r: newRunner()}
	err := wa.LogOut()
	if err == nil || !IsNotLinked(err.Error()) {
		t.Fatalf("LogOut err = %v; want not linked", err)
	}
}

func TestWhatsAppLinkFailure(t *testing.T) {
	wa := &WhatsApp{api: &fakeWhatsApp{}, r: newRunner()}
	_, err := wa.RefreshPairCode()
	if err == nil || WhatsAppLinkFailure(err.Error()) != whatsapp.ReasonDisconnected {
		t.Fatalf("RefreshPairCode err = %v; want reason disconnected", err)
	}
	if WhatsAppLinkFailure(whatsapp.ErrNotLinked.Error()) != "" {
		t.Fatal("not-linked error has a link failure reason")
	}
	if wa.Diagnosis() == "" {
		t.Fatal("no diagnosis")
	}
}

func TestIsRemoteLogoutFailed(t *testing.T) {
	if !IsRemoteLogoutFailed(whatsapp.ErrRemoteLogoutFailed.Error()) {
		t.Fatal("remote logout failure not recognised")
	}
	if IsRemoteLogoutFailed(whatsapp.ErrNotLinked.Error()) {
		t.Fatal("not-linked error taken for a remote logout failure")
	}
}

func TestTelegramSignInClassifiers(t *testing.T) {
	if !IsTelegramBadPhone(telegram.ErrBadPhone.Error()) {
		t.Fatal("bad phone not recognised")
	}
	if !IsTelegramCodeInvalid("no answer within 90 seconds: " + telegram.ErrCodeInvalid.Error()) {
		t.Fatal("code invalid not recognised")
	}
	if !IsTelegramPasswordInvalid(telegram.ErrPasswordInvalid.Error()) {
		t.Fatal("password invalid not recognised")
	}
	if !IsTelegramTooManyTries(telegram.ErrTooManyTries.Error() + ": send photo failed: wait 7 seconds") {
		t.Fatal("too many tries not recognised")
	}
	if !IsTelegramAppRejected(telegram.ErrAppRejected.Error()) {
		t.Fatal("app rejected not recognised")
	}
	if IsTelegramCodeInvalid(telegram.ErrPasswordInvalid.Error()) ||
		IsTelegramPasswordInvalid(telegram.ErrCodeInvalid.Error()) ||
		IsTelegramBadPhone(telegram.ErrAppRejected.Error()) {
		t.Fatal("telegram classifier matched wrong error")
	}
}

type fakeMyOrg struct {
	phone   string
	code    string
	creds   myorg.Credentials
	err     error
	diag    string
	logouts int
}

func (f *fakeMyOrg) RequestCode(_ context.Context, phone string) error {
	f.phone = phone
	return f.err
}

func (f *fakeMyOrg) Login(_ context.Context, code string) error {
	f.code = code
	return f.err
}

func (f *fakeMyOrg) FetchApp(context.Context) (myorg.Credentials, error) {
	return f.creds, f.err
}

func (f *fakeMyOrg) Logout(context.Context) {
	f.logouts++
}

func (f *fakeMyOrg) Diagnosis() string {
	return f.diag
}

func TestMyOrgFetchReturnsCredentialsAndCloseLogsOut(t *testing.T) {
	fake := &fakeMyOrg{
		creds: myorg.Credentials{APIID: 12345, APIHash: "0123456789abcdef0123456789abcdef"},
		diag:  "step=apps_get\nstatus=200",
	}
	m := &MyOrg{api: fake, r: newRunner()}
	if err := m.RequestCode("+4366012345678"); err != nil {
		t.Fatal(err)
	}
	if err := m.Login("abc"); err != nil {
		t.Fatal(err)
	}
	app, err := m.FetchApp()
	if err != nil {
		t.Fatal(err)
	}
	if fake.phone != "+4366012345678" || fake.code != "abc" || app.APIID != 12345 || app.APIHash != fake.creds.APIHash {
		t.Fatalf("unexpected call or result: %+v", app)
	}
	if m.Diagnosis() != "step=apps_get\nstatus=200" {
		t.Fatalf("Diagnosis() = %q", m.Diagnosis())
	}
	m.Close()
	if fake.logouts != 1 {
		t.Fatalf("logouts after Close = %d, want 1", fake.logouts)
	}
	if _, err := m.FetchApp(); err == nil {
		t.Fatal("FetchApp after Close succeeded")
	}
}

func TestMyOrgClassifiers(t *testing.T) {
	m := &MyOrg{api: &fakeMyOrg{err: myorg.ErrCodeInvalid}, r: newRunner()}
	if err := m.Login("wrong"); err == nil || !IsMyOrgCodeInvalid(err.Error()) {
		t.Fatalf("Login err = %v; want code invalid", err)
	}
	if !IsMyOrgTooManyTries(myorg.ErrTooManyTries.Error()) || !IsMyOrgBadPhone(myorg.ErrBadPhone.Error()) ||
		!IsMyOrgNetwork(myorg.ErrNetwork.Error()) || !IsMyOrgSignedOut(myorg.ErrSignedOut.Error()) ||
		!IsMyOrgUnavailable(myorg.ErrLayoutChanged.Error()) || !IsMyOrgUnavailable(myorg.ErrCreateFailed.Error()) {
		t.Fatal("classifier missed its error")
	}
	if IsMyOrgUnavailable(myorg.ErrCodeInvalid.Error()) ||
		IsMyOrgUnavailable(myorg.ErrNetwork.Error()) ||
		IsMyOrgUnavailable(myorg.ErrSignedOut.Error()) {
		t.Fatal("classifier matched wrong error")
	}
}

func TestIsNotSent(t *testing.T) {
	for _, message := range []string{
		"no answer within 90 seconds: " + telegram.ErrNotSent.Error() + ": telegram: send photo failed",
		whatsapp.ErrNotSent.Error() + ": whatsapp: cannot connect",
	} {
		if !IsNotSent(message) {
			t.Fatalf("%q not recognised", message)
		}
	}
	if IsNotSent("telegram: send photo failed") {
		t.Fatal("unclear failure taken for a certain one")
	}
}
