package whatsapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/socket"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types/events"
)

func TestMain(m *testing.M) {
	linkSettle = 20 * time.Millisecond
	os.Exit(m.Run())
}

func setDuration(t *testing.T, target *time.Duration, value time.Duration) {
	t.Helper()
	old := *target
	*target = value
	t.Cleanup(func() { *target = old })
}

// reasonOf is the reason the app reads from the error text.
func reasonOf(err error) string {
	if err == nil {
		return ""
	}
	return LinkFailureReason(err.Error())
}

func TestPairCode(t *testing.T) {
	fake := newFakeWA()
	fake.connectEvents = []any{&events.QR{Codes: []string{"AAAA"}}}
	fake.pairCode = "ABCD-EFGH"
	c := newTestClient(t, fake, false)

	code, err := c.PairCode(context.Background(), "+43 660 123 4567")
	if err != nil {
		t.Fatalf("PairCode: %v", err)
	}
	if code != "ABCD-EFGH" {
		t.Fatalf("code = %q", code)
	}
	if fake.pairPhone != "436601234567" {
		t.Fatalf("PairPhone got %q, want normalised digits", fake.pairPhone)
	}
	if len(fake.calls) != 2 || fake.calls[0] != "connect" || fake.calls[1] != "pair" {
		t.Fatalf("call order = %v, want connect, pair", fake.calls)
	}
	if fake.disconnects() != 0 {
		t.Fatal("PairCode disconnected; connection must stay open for WaitPaired")
	}
}

// Regression (2026-12-24, phone stuck on "logging in"): the context of the PairCode call ends when the
// call returns; the pairing connection must survive that.
func TestPairCodeConnectionOutlivesCallContext(t *testing.T) {
	fake := newFakeWA()
	fake.connectEvents = []any{&events.QR{}}
	c := newTestClient(t, fake, false)
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := c.PairCode(ctx, "436601234567"); err != nil {
		t.Fatalf("PairCode: %v", err)
	}
	cancel()
	time.Sleep(50 * time.Millisecond)
	if fake.disconnects() != 0 || fake.connectCtx.Err() != nil {
		t.Fatal("pairing connection closed when the PairCode context ended")
	}
	done := waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.PairSuccess{})
	fake.dispatch(&events.Connected{})
	if err := waitDone(t, done); err != nil {
		t.Fatalf("WaitPaired: %v", err)
	}
	if fake.connectCtx.Err() == nil {
		t.Fatal("context of the closed connection still alive")
	}
}

func TestPairCodeInvalidPhone(t *testing.T) {
	fake := newFakeWA()
	c := newTestClient(t, fake, false)
	if _, err := c.PairCode(context.Background(), "123"); err == nil {
		t.Fatal("short phone accepted")
	}
	if fake.connectCalls != 0 || len(fake.calls) != 0 {
		t.Fatalf("calls before validation: %v", fake.calls)
	}
}

func TestPairCodeContextBeforeQR(t *testing.T) {
	fake := newFakeWA()
	c := newTestClient(t, fake, false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.PairCode(ctx, "436601234567"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if fake.disconnects() != 1 {
		t.Fatalf("disconnects = %d, want 1", fake.disconnects())
	}
}

func waitPairedResult(t *testing.T, c *Client, ctx context.Context) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- c.WaitPaired(ctx) }()
	return done
}

func waitDone(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("WaitPaired did not return")
		return nil
	}
}

// startedPairing returns a client whose PairCode succeeded.
func startedPairing(t *testing.T) (*fakeWA, *Client) {
	t.Helper()
	fake := newFakeWA()
	fake.connectEvents = []any{&events.QR{}}
	c := newTestClient(t, fake, false)
	if _, err := c.PairCode(context.Background(), "436601234567"); err != nil {
		t.Fatalf("PairCode: %v", err)
	}
	return fake, c
}

// startedStorePairing is startedPairing with a real store in a temporary directory.
func startedStorePairing(t *testing.T) (*fakeWA, *Client) {
	t.Helper()
	c := newStoreClient(t)
	fake := newFakeWA()
	fake.connectEvents = []any{&events.QR{}}
	c.newWA = pairWith(fake)
	if _, err := c.PairCode(context.Background(), "436601234567"); err != nil {
		t.Fatalf("PairCode: %v", err)
	}
	return fake, c
}

func newStoreClient(t *testing.T) *Client {
	t.Helper()
	c, err := New(context.Background(), Config{DBPath: filepath.Join(t.TempDir(), "wa.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestWaitPairedSuccessWaitsForLogin(t *testing.T) {
	fake, c := startedPairing(t)
	done := waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.PairSuccess{})
	select {
	case err := <-done:
		t.Fatalf("WaitPaired returned %v before the login after PairSuccess", err)
	case <-time.After(100 * time.Millisecond):
	}
	if fake.disconnects() != 0 {
		t.Fatal("disconnected before the login finished")
	}
	fake.dispatch(&events.Connected{})
	if err := waitDone(t, done); err != nil {
		t.Fatalf("WaitPaired: %v", err)
	}
	if fake.disconnects() != 1 || fake.handlerCount() != 0 {
		t.Fatalf("disconnects = %d, handlers = %d, want 1 and 0", fake.disconnects(), fake.handlerCount())
	}
}

func TestWaitPairedContext(t *testing.T) {
	fake, c := startedPairing(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := waitPairedResult(t, c, ctx)
	cancel()
	if err := waitDone(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("WaitPaired err = %v, want context.Canceled", err)
	}
	if fake.disconnects() != 1 {
		t.Fatalf("disconnects = %d, want 1", fake.disconnects())
	}
}

func TestWaitPairedWithoutPairCode(t *testing.T) {
	c := newTestClient(t, newFakeWA(), false)
	if err := c.WaitPaired(context.Background()); reasonOf(err) != ReasonDisconnected {
		t.Fatalf("err = %v, want reason disconnected", err)
	}
}

func TestWaitPairedReasons(t *testing.T) {
	for _, tc := range []struct {
		name  string
		event any
		want  string
		trace string
	}{
		{"rejected", &events.PairError{Error: whatsmeow.ErrPairInvalidDeviceSignature}, ReasonRejected, "signature check"},
		{"store", &events.PairError{Error: &whatsmeow.PairDatabaseError{}}, ReasonStore, "local store"},
		{"confirmation not sent", &events.PairError{Error: whatsmeow.ErrNotConnected}, ReasonDisconnected, "connection closed"},
		{"dropped", &events.Disconnected{}, ReasonDisconnected, "connection closed"},
		{"keepalive", &events.KeepAliveTimeout{ErrorCount: 2}, ReasonDisconnected, "no keepalive answer (2)"},
		{"stream error", &events.StreamError{Code: "516"}, ReasonDisconnected, "stream error 516"},
		{"odd stream error", &events.StreamError{Code: "4366"}, ReasonDisconnected, "stream error unknown"},
		{"replaced", &events.StreamReplaced{}, ReasonDisconnected, "stream replaced"},
		{"passkey", &events.PairPasskeyRequest{}, ReasonPasskey, "passkey requested"},
		{"passkey error", &events.PairPasskeyError{}, ReasonPasskey, "not readable"},
		{"outdated", &events.ClientOutdated{}, ReasonOutdated, "code 405"},
		{"ban", &events.TemporaryBan{Code: 104}, ReasonTempBan, "code 104"},
		{"logged out", &events.LoggedOut{Reason: 401}, ReasonRejected, "code 401"},
		{"refused", &events.ConnectFailure{Reason: 418}, ReasonRejected, "code 418"},
		{"odd refusal", &events.ConnectFailure{Reason: 436601234567}, ReasonRejected, "code unknown"},
		{"exchange", exchangeFailed{whatsmeow.ErrIQTimedOut}, ReasonExchange, "exchange with phone failed: no answer"},
		{"manual refresh", &events.PairCodeRefresh{ForceManualRefresh: true}, ReasonCodeExpired, "new attempt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake, c := startedStorePairing(t)
			log := c.log
			done := waitPairedResult(t, c, context.Background())
			fake.dispatch(tc.event)
			if internal, ok := tc.event.(exchangeFailed); ok {
				log.Errorf(logExchangeFailed, internal.err)
			}
			err := waitDone(t, done)
			if reasonOf(err) != tc.want {
				t.Fatalf("err = %v, want reason %s", err, tc.want)
			}
			if fake.disconnects() != 1 || fake.handlerCount() != 0 {
				t.Fatalf("disconnects = %d, handlers = %d, want 1 and 0", fake.disconnects(), fake.handlerCount())
			}
			text := c.Diagnosis()
			if !strings.Contains(text, tc.trace) || !strings.HasPrefix(text, "reason="+tc.want+"\nstep="+stepEntry+"\n") {
				t.Fatalf("diagnosis = %q, want %q and reason %s", text, tc.trace, tc.want)
			}
		})
	}
}

func TestWaitPairedIgnoresHarmlessEvents(t *testing.T) {
	fake, c := startedPairing(t)
	log := c.log
	done := waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.KeepAliveTimeout{ErrorCount: 1})
	log.Errorf(logExchangeFailed, errors.New("pairing ref mismatch in code pair notification"))
	fake.dispatch(&events.PairSuccess{})
	fake.dispatch(&events.Connected{})
	if err := waitDone(t, done); err != nil {
		t.Fatalf("WaitPaired: %v", err)
	}
	if !strings.Contains(c.Diagnosis(), "phone used an older code") {
		t.Fatalf("diagnosis = %q", c.Diagnosis())
	}
}

func TestWaitPairedCodeExpired(t *testing.T) {
	setDuration(t, &codeLifetime, 0)
	fake, c := startedPairing(t)
	done := waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.Disconnected{})
	if err := waitDone(t, done); reasonOf(err) != ReasonCodeExpired {
		t.Fatalf("err = %v, want reason code_expired", err)
	}
}

func TestWaitPairedTimeoutHasReason(t *testing.T) {
	_, c := startedPairing(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := waitDone(t, waitPairedResult(t, c, ctx)); reasonOf(err) != ReasonCodeExpired {
		t.Fatalf("err = %v, want reason code_expired", err)
	}
}

func TestRefreshPairCodeKeepsConnection(t *testing.T) {
	fake, c := startedPairing(t)
	done := waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.PairCodeRefresh{})
	if err := waitDone(t, done); reasonOf(err) != ReasonRefresh {
		t.Fatalf("err = %v, want reason refresh", err)
	}
	if fake.disconnects() != 0 {
		t.Fatal("connection closed before the new code")
	}
	fake.pairCode = "WXYZ-1234"
	code, err := c.RefreshPairCode(context.Background())
	if err != nil || code != "WXYZ-1234" {
		t.Fatalf("RefreshPairCode = %q, %v", code, err)
	}
	if fake.connectCalls != 1 || fake.pairPhone != "436601234567" || len(fake.pairPushes) != 2 || !fake.pairPushes[0] || fake.pairPushes[1] {
		t.Fatalf("connects = %d, pushes = %v", fake.connectCalls, fake.pairPushes)
	}
	done = waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.PairSuccess{})
	fake.dispatch(&events.Connected{})
	if err := waitDone(t, done); err != nil {
		t.Fatalf("WaitPaired: %v", err)
	}
	if _, err := c.RefreshPairCode(context.Background()); err == nil {
		t.Fatal("RefreshPairCode without a pairing accepted")
	}
}

func TestPairCodeFailures(t *testing.T) {
	refused := fmt.Errorf("wrapped: %w", &whatsmeow.IQError{Code: 429, Text: "rate-overlimit"})
	for _, tc := range []struct {
		name  string
		setup func(*fakeWA)
		want  string
		trace string
	}{
		{"connect", func(f *fakeWA) { f.connectErr = &net.DNSError{Name: "web.whatsapp.com"} }, ReasonNetwork, "connect failed: dns"},
		{"outdated", func(f *fakeWA) { f.connectEvents = []any{&events.ClientOutdated{}} }, ReasonOutdated, "code 405"},
		{"refused", func(f *fakeWA) { f.connectEvents, f.pairErr = []any{&events.QR{}}, refused }, ReasonCodeRefused, "code request failed: server code 429"},
		{"timeout", func(f *fakeWA) { f.connectEvents, f.pairErr = []any{&events.QR{}}, whatsmeow.ErrIQTimedOut }, ReasonNetwork, "code request failed: no answer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeWA()
			tc.setup(fake)
			c := newTestClient(t, fake, false)
			if _, err := c.PairCode(context.Background(), "436601234567"); reasonOf(err) != tc.want {
				t.Fatalf("err = %v, want reason %s", err, tc.want)
			}
			if fake.disconnects() != 1 || fake.handlerCount() != 0 {
				t.Fatalf("disconnects = %d, handlers = %d, want 1 and 0", fake.disconnects(), fake.handlerCount())
			}
			if text := c.Diagnosis(); !strings.Contains(text, tc.trace) || !strings.Contains(text, "reason="+tc.want) {
				t.Fatalf("diagnosis = %q, want %q", text, tc.trace)
			}
		})
	}
}

// The first login after pairing must not be reported as done when it never happened: the phone then stays on
// "logging in" while the app claims success (0.2.0).
func TestWaitPairedWithoutLoginFails(t *testing.T) {
	setDuration(t, &loginGrace, 50*time.Millisecond)
	fake, c := startedPairing(t)
	done := waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.PairSuccess{})
	if err := waitDone(t, done); reasonOf(err) != ReasonLogin {
		t.Fatalf("err = %v, want reason login", err)
	}
	if text := c.Diagnosis(); !strings.Contains(text, "step="+stepLogin) {
		t.Fatalf("diagnosis = %q", text)
	}
}

// Only awaitLogin reconnects, each time with a fresh client, until WhatsApp accepts the login.
func TestWaitPairedRetriesLogin(t *testing.T) {
	for _, tc := range []struct {
		name  string
		event func(*fakeWA, *pairLog)
		trace string
	}{
		{"restart", func(f *fakeWA, _ *pairLog) { f.dispatch(&events.ManualLoginReconnect{}) }, "code 515"},
		{"dropped", func(f *fakeWA, _ *pairLog) { f.dispatch(&events.Disconnected{}) }, "connection closed"},
		{"ignored login", func(_ *fakeWA, l *pairLog) { l.Warnf(logLoginIgnored) }, "login ignored"},
		{"stream error", func(f *fakeWA, _ *pairLog) { f.dispatch(&events.StreamError{Code: "500"}) }, "stream error 500"},
		{"replaced", func(f *fakeWA, _ *pairLog) { f.dispatch(&events.StreamReplaced{}) }, "stream replaced"},
		{"dropped after the accepted login", func(f *fakeWA, l *pairLog) {
			l.Infof(logAuthenticated)
			f.dispatch(&events.Disconnected{})
		}, "login accepted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setDuration(t, &loginRetrySoon, time.Millisecond)
			first, c := startedPairing(t)
			broken, working := newFakeWA(), newFakeWA()
			broken.connectErr = syscall.ENETUNREACH
			working.loggedIn = true
			c.newWA = pairWith(broken, working)
			log := c.log
			done := waitPairedResult(t, c, context.Background())
			first.dispatch(&events.PairSuccess{})
			tc.event(first, log)
			if err := waitDone(t, done); err != nil {
				t.Fatalf("WaitPaired: %v\n%s", err, c.Diagnosis())
			}
			for name, fake := range map[string]*fakeWA{"first": first, "broken": broken, "working": working} {
				if fake.disconnects() != 1 || fake.handlerCount() != 0 || fake.connectCtx.Err() == nil {
					t.Fatalf("%s: disconnects = %d, handlers = %d, want 1 and 0 and a cancelled context", name, fake.disconnects(), fake.handlerCount())
				}
			}
			if log.sink.Load() != nil {
				t.Fatal("log of the retired client still reports")
			}
			text := c.Diagnosis()
			for _, want := range []string{tc.trace, "login on a new connection", fmt.Sprintf("network errno %d", int(syscall.ENETUNREACH)), "step=" + stepDone} {
				if !strings.Contains(text, want) {
					t.Fatalf("diagnosis = %q, want %q", text, want)
				}
			}
		})
	}
}

// whatsmeow reports Connected even when the socket died during the prekey upload. That must not end the wait.
func TestWaitPairedNeedsLiveLogin(t *testing.T) {
	for _, tc := range []struct {
		name   string
		events []any
	}{
		{"login after the close", []any{&events.Disconnected{}, &events.Connected{}}},
		{"close right after the login", []any{&events.Connected{}, &events.Disconnected{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setDuration(t, &linkSettle, 100*time.Millisecond)
			setDuration(t, &loginRetrySoon, 10*time.Millisecond)
			first, c := startedPairing(t)
			working := newFakeWA()
			working.loggedIn = true
			c.newWA = pairWith(working)
			done := waitPairedResult(t, c, context.Background())
			first.dispatch(&events.PairSuccess{})
			for _, evt := range tc.events {
				first.dispatch(evt)
			}
			if err := waitDone(t, done); err != nil || working.connectCalls != 1 {
				t.Fatalf("WaitPaired: %v, connects = %d, want a login on a new connection\n%s", err, working.connectCalls, c.Diagnosis())
			}
		})
	}
}

// Versions before 0.2.1 stored a link before its first login and left no marker.
func TestUnmarkedHalfLinkIsRecognised(t *testing.T) {
	ctx := context.Background()
	c := newStoreClient(t)
	storeDevice(t, c)
	for _, loggedIn := range []bool{false, true} {
		if loggedIn {
			keys, err := c.device.PreKeys.GetOrGenPreKeys(ctx, 5)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.device.PreKeys.MarkPreKeysAsUploaded(ctx, keys[len(keys)-1].KeyID); err != nil {
				t.Fatal(err)
			}
		}
		again, err := New(ctx, c.cfg)
		if err != nil {
			t.Fatal(err)
		}
		if again.Linked() != loggedIn || !again.hasDevice() {
			t.Errorf("linked = %v, device = %v, want linked = %v", again.Linked(), again.hasDevice(), loggedIn)
		}
		_ = again.Close()
	}
}

// The restart request can overtake PairSuccess, and the close that belongs to it is no failure.
func TestWaitPairedRestartBeforePairSuccess(t *testing.T) {
	first, c := startedPairing(t)
	working := newFakeWA()
	working.loggedIn = true
	c.newWA = pairWith(working)
	done := waitPairedResult(t, c, context.Background())
	first.dispatch(&events.ManualLoginReconnect{})
	first.dispatch(&events.Disconnected{})
	first.dispatch(&events.PairSuccess{})
	if err := waitDone(t, done); err != nil || working.connectCalls != 1 {
		t.Fatalf("WaitPaired: %v, connects = %d\n%s", err, working.connectCalls, c.Diagnosis())
	}
}

// whatsmeow uploads the prekeys between the accepted login and Connected; a new connection would cut that off.
func TestWaitPairedLeavesAcceptedLoginAlone(t *testing.T) {
	setDuration(t, &loginRetry, 200*time.Millisecond)
	fake, c := startedPairing(t)
	log := c.log
	done := waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.PairSuccess{})
	log.Infof(logAuthenticated)
	time.Sleep(3 * loginRetry)
	if fake.disconnects() != 0 {
		t.Fatal("accepted login cut off")
	}
	fake.dispatch(&events.Connected{})
	if err := waitDone(t, done); err != nil {
		t.Fatalf("WaitPaired: %v", err)
	}
	if fake.connectCalls != 1 {
		t.Fatalf("connects = %d, want 1", fake.connectCalls)
	}
}

func TestPairingClientLeavesReconnectsToAwaitLogin(t *testing.T) {
	c := newStoreClient(t)
	wa := newWAClient(c.device, c.log, true)
	if wa.EnableAutoReconnect || wa.InitialAutoReconnect || !wa.DisableLoginAutoReconnect {
		t.Fatal("pairing client reconnects on its own")
	}
	if wa = newWAClient(c.device, c.log, false); !wa.EnableAutoReconnect || wa.DisableLoginAutoReconnect {
		t.Fatal("normal client does not reconnect")
	}
}

// The settle time runs in full, also when the login came shortly before its deadline.
func TestWaitPairedLogoutWhileSettling(t *testing.T) {
	setDuration(t, &linkSettle, 5*time.Second)
	setDuration(t, &loginGrace, 100*time.Millisecond)
	fake, c := startedStorePairing(t)
	done := waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.PairSuccess{})
	fake.dispatch(&events.Connected{})
	select {
	case err := <-done:
		t.Fatalf("WaitPaired returned %v before the settle time was over", err)
	case <-time.After(3 * loginGrace):
	}
	fake.dispatch(&events.LoggedOut{Reason: 401})
	if err := waitDone(t, done); reasonOf(err) != ReasonRejected {
		t.Fatalf("err = %v, want reason rejected", err)
	}
}

// A connection lost after the deadline while settling ends the attempt: retries stay within the deadline.
func TestWaitPairedLossWhileSettlingAfterDeadline(t *testing.T) {
	setDuration(t, &linkSettle, 5*time.Second)
	setDuration(t, &loginGrace, 50*time.Millisecond)
	fake, c := startedStorePairing(t)
	done := waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.PairSuccess{})
	fake.dispatch(&events.Connected{})
	time.Sleep(3 * loginGrace)
	fake.dispatch(&events.Disconnected{})
	if err := waitDone(t, done); reasonOf(err) != ReasonLogin || c.Linked() {
		t.Fatalf("err = %v, linked = %v, want reason login", err, c.Linked())
	}
}

func TestWaitPairedCancelWhileSettlingIsNoSuccess(t *testing.T) {
	setDuration(t, &linkSettle, 5*time.Second)
	fake, c := startedStorePairing(t)
	storeDevice(t, c)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := waitPairedResult(t, c, ctx)
	fake.dispatch(&events.PairSuccess{})
	fake.dispatch(&events.Connected{})
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := waitDone(t, done); !errors.Is(err, context.Canceled) || c.Linked() || storedDevices(t, c) != 1 {
		t.Fatalf("err = %v, linked = %v, want a cancelled attempt that keeps the half link", err, c.Linked())
	}
}

// earlierPhone is the number of the device that newTestClient(linked) and storeDevice put into the store.
const earlierPhone = "10000000000"

func TestPairCodeFinishesEarlierLink(t *testing.T) {
	again := newFakeWA()
	again.loggedIn = true
	c := newTestClient(t, again, true)
	c.pending = true
	if c.Linked() {
		t.Fatal("half link reported as linked")
	}
	if _, err := c.PairCode(context.Background(), "+1 0000000000"); reasonOf(err) != ReasonAlreadyLinked {
		t.Fatalf("err = %v, want reason already_linked", err)
	}
	if again.connectCalls != 1 || again.disconnects() != 1 || again.handlerCount() != 0 || !c.Linked() {
		t.Fatalf("connects = %d, disconnects = %d, linked = %v", again.connectCalls, again.disconnects(), c.Linked())
	}
}

func TestPairCodeKeepsLinkOfAnotherNumber(t *testing.T) {
	fake := newFakeWA()
	c := newTestClient(t, fake, true)
	if _, err := c.PairCode(context.Background(), "436601234567"); reasonOf(err) != ReasonOtherAccount {
		t.Fatalf("err = %v, want reason other_account", err)
	}
	if fake.connectCalls != 0 || !c.Linked() {
		t.Fatalf("connects = %d, linked = %v", fake.connectCalls, c.Linked())
	}
	if text := c.Diagnosis(); !strings.HasPrefix(text, "reason="+ReasonOtherAccount) || strings.Contains(text, earlierPhone) {
		t.Fatalf("diagnosis = %q", text)
	}
}

func TestPairCodeKeepsEarlierLinkWhenOffline(t *testing.T) {
	offline := newFakeWA()
	offline.connectErr = &net.DNSError{}
	c := newTestClient(t, offline, true)
	if _, err := c.PairCode(context.Background(), earlierPhone); reasonOf(err) != ReasonNetwork {
		t.Fatalf("err = %v, want reason network", err)
	}
	if !c.Linked() {
		t.Fatal("link deleted because of a network problem")
	}
	if text := c.Diagnosis(); !strings.Contains(text, "connect failed: dns") {
		t.Fatalf("diagnosis = %q", text)
	}
}

// A mistyped number never costs a link that may work, also when it was taken for a half link.
func TestPairCodeKeepsHalfLinkOfAnotherNumber(t *testing.T) {
	for _, tc := range []struct {
		name       string
		loggedIn   bool
		connectErr error
		want       string
	}{
		{"works", true, nil, ReasonOtherAccount},
		{"offline", false, errors.New("offline"), ReasonNetwork},
		{"no answer", false, nil, ReasonLogin},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setDuration(t, &resumeTimeout, 200*time.Millisecond)
			c := newStoreClient(t)
			storeDevice(t, c)
			c.pending = true
			fake := newFakeWA()
			fake.loggedIn, fake.connectErr = tc.loggedIn, tc.connectErr
			c.newWA = pairWith(fake)
			if _, err := c.PairCode(context.Background(), "436601234567"); reasonOf(err) != tc.want {
				t.Fatalf("err = %v, want reason %s", err, tc.want)
			}
			if c.Linked() != tc.loggedIn || !c.hasDevice() || storedDevices(t, c) != 1 {
				t.Fatalf("linked = %v, device = %v, stored = %d", c.Linked(), c.hasDevice(), storedDevices(t, c))
			}
			if text := c.Diagnosis(); !strings.HasPrefix(text, "reason="+tc.want) || strings.Contains(text, earlierPhone) {
				t.Fatalf("diagnosis = %q", text)
			}
		})
	}
}

// A finished login counts from then on, whatever the key count says.
func TestFinishedLinkStaysLinkedWithoutKeys(t *testing.T) {
	c := newStoreClient(t)
	storeDevice(t, c)
	if err := c.setPending(true); err != nil {
		t.Fatal(err)
	}
	if err := c.setPending(false); err != nil {
		t.Fatal(err)
	}
	again, err := New(context.Background(), c.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if !again.Linked() {
		t.Fatal("finished link taken for a half link")
	}
}

// A read error must not settle the question: the half link would count as finished for good.
func TestFailedKeyCountMarksNothing(t *testing.T) {
	c := newStoreClient(t)
	storeDevice(t, c)
	db, err := sql.Open("sqlite", c.cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("ALTER TABLE whatsmeow_pre_keys RENAME TO broken"); err != nil {
		t.Fatal(err)
	}
	if again, err := New(context.Background(), c.cfg); err == nil {
		again.Close()
		t.Fatal("New succeeded although the keys cannot be counted")
	}
	if exists(c.cfg.DBPath+linkedSuffix) || exists(c.cfg.DBPath+pendingSuffix) {
		t.Fatal("marker written after a failed count")
	}
	if _, err := db.Exec("ALTER TABLE broken RENAME TO whatsmeow_pre_keys"); err != nil {
		t.Fatal(err)
	}
	again, err := New(context.Background(), c.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.Linked() {
		t.Fatal("half link counts as linked")
	}
}

// storeDevice saves a paired device with earlierPhone.
func storeDevice(t *testing.T, c *Client) {
	t.Helper()
	jid := testJID(earlierPhone)
	jid.Device = 3
	c.device.ID = &jid
	c.device.Account = &waAdv.ADVSignedDeviceIdentity{
		Details: []byte{}, AccountSignature: make([]byte, 64), AccountSignatureKey: make([]byte, 32), DeviceSignature: make([]byte, 64),
	}
	if err := c.device.Save(context.Background()); err != nil {
		t.Fatalf("save device: %v", err)
	}
}

func storedDevices(t *testing.T, c *Client) int {
	t.Helper()
	devices, err := c.container.GetAllDevices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(devices)
}

// A dead link is replaced by a fresh pairing, also when WhatsApp ends it right after the login.
func TestPairCodeReplacesDeadLink(t *testing.T) {
	gone := &events.LoggedOut{OnConnect: true, Reason: 401}
	for _, tc := range []struct {
		name          string
		phone         string
		pending       bool
		events        []any
		wantDeadCalls int
	}{
		{"refused", earlierPhone, false, []any{gone}, 1},
		{"dropped after login", earlierPhone, false, []any{&events.Connected{}, gone}, 1},
		{"half link of another number", "436601234567", true, []any{gone}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setDuration(t, &linkSettle, 5*time.Second)
			c := newStoreClient(t)
			storeDevice(t, c)
			c.pending = tc.pending
			dead, fresh := newFakeWA(), newFakeWA()
			dead.connectEvents = tc.events
			fresh.connectEvents = []any{&events.QR{}}
			fresh.pairCode = "ABCD-EFGH"
			c.newWA = func(d *store.Device, _ bool) waClient {
				if d.ID != nil {
					return dead
				}
				return fresh
			}
			code, err := c.PairCode(context.Background(), tc.phone)
			if err != nil || code != "ABCD-EFGH" {
				t.Fatalf("PairCode = %q, %v\n%s", code, err, c.Diagnosis())
			}
			if c.hasDevice() || dead.connectCalls != tc.wantDeadCalls || fresh.connectCalls != 1 || storedDevices(t, c) != 0 {
				t.Fatalf("device = %v, connects = %d and %d", c.hasDevice(), dead.connectCalls, fresh.connectCalls)
			}
		})
	}
}

// The app must offer linking again after a login that never finished, also after a restart of the app.
func TestHalfLinkIsNotLinked(t *testing.T) {
	setDuration(t, &loginGrace, 30*time.Millisecond)
	fake, c := startedStorePairing(t)
	storeDevice(t, c)
	done := waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.PairSuccess{})
	if err := waitDone(t, done); reasonOf(err) != ReasonLogin {
		t.Fatalf("err = %v, want reason login", err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := New(context.Background(), c.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.Linked() || !again.hasDevice() {
		t.Fatalf("linked = %v, device = %v; want a half link", again.Linked(), again.hasDevice())
	}
	if _, err := again.Groups(context.Background()); !errors.Is(err, ErrNotLinked) {
		t.Fatalf("Groups err = %v, want ErrNotLinked", err)
	}
	working := newFakeWA()
	working.loggedIn = true
	again.newWA = pairWith(working)
	if _, err := again.PairCode(context.Background(), earlierPhone); reasonOf(err) != ReasonAlreadyLinked || !again.Linked() {
		t.Fatalf("err = %v, linked = %v", err, again.Linked())
	}
	if _, err := os.Stat(c.cfg.DBPath + pendingSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("marker of the half link still there")
	}
}

// After whatsmeow failed to save the pairing, its half written device must not look like a link.
func TestPairErrorStartsWithFreshDevice(t *testing.T) {
	fake, c := startedStorePairing(t)
	storeDevice(t, c)
	done := waitPairedResult(t, c, context.Background())
	fake.dispatch(&events.PairError{ID: *c.device.ID, Error: &whatsmeow.PairDatabaseError{}})
	if err := waitDone(t, done); reasonOf(err) != ReasonStore {
		t.Fatalf("err = %v, want reason store", err)
	}
	if c.hasDevice() || storedDevices(t, c) != 0 {
		t.Fatal("half written device kept")
	}
}

func TestPairCodeNeedsWritableStore(t *testing.T) {
	c := newTestClient(t, newFakeWA(), false)
	c.cfg.DBPath = filepath.Join(t.TempDir(), "missing", "wa.db")
	if _, err := c.PairCode(context.Background(), "436601234567"); reasonOf(err) != ReasonStore {
		t.Fatalf("err = %v, want reason store", err)
	}
	if !strings.HasPrefix(c.Diagnosis(), "reason="+ReasonStore) {
		t.Fatalf("diagnosis = %q", c.Diagnosis())
	}
}

func TestPairCodeAfterLogOut(t *testing.T) {
	c, err := New(context.Background(), Config{DBPath: filepath.Join(t.TempDir(), "wa.db")})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.LogOut(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PairCode(context.Background(), "436601234567"); !errors.Is(err, errClosed) {
		t.Fatalf("err = %v, want errClosed", err)
	}
}

// A reused client must wait for the new login: whatsmeow's IsLoggedIn stays true after Disconnect.
func TestGroupsWaitsForEachLogin(t *testing.T) {
	fake := newFakeWA()
	fake.loggedIn = true
	c := newTestClient(t, fake, true)
	if _, err := c.Groups(context.Background()); err != nil {
		t.Fatal(err)
	}
	fake.loggedIn = false
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := c.Groups(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want to wait for the login", err)
	}
}

func TestDiagnosisHoldsNoSecrets(t *testing.T) {
	const phone, code, jid = "436601234567", "ABCD-EFGH", "436601234567:3@s.whatsapp.net"
	leak := errors.New("failed for " + jid + " with " + code)
	fake := newFakeWA()
	fake.connectEvents = []any{&events.QR{Codes: []string{"secret-ref"}}}
	fake.pairCode = code
	c := newTestClient(t, fake, false)
	if _, err := c.PairCode(context.Background(), "+"+phone); err != nil {
		t.Fatal(err)
	}
	log := c.log
	done := waitPairedResult(t, c, context.Background())
	log.Infof("Successfully paired %s", jid)
	log.Errorf("Unknown stream error: %s", leak)
	log.Errorf(logExchangeFailed, leak)
	err := waitDone(t, done)
	assertNoSecrets := func(text string) {
		t.Helper()
		for _, secret := range []string{phone, code, "ABCD", "whatsapp.net", "secret-ref"} {
			if strings.Contains(text, secret) {
				t.Fatalf("%q in %q", secret, text)
			}
		}
	}
	assertNoSecrets(c.Diagnosis() + err.Error())
	assertNoSecrets(errorClass(leak) + pairErrorClass(leak) + streamCode(phone) + serverCode(436601234567) +
		errorClass(&whatsmeow.IQError{Code: 436601234567, Text: jid}))
}

func TestTraceIsBoundedAndStops(t *testing.T) {
	var trace pairTrace
	trace.add("before begin")
	if trace.String() != "" {
		t.Fatal("recorded before begin")
	}
	trace.begin(stepConnect)
	for range maxTraceLines + 5 {
		trace.add("x")
	}
	trace.fail(ReasonNetwork)
	trace.fail(ReasonLogin)
	trace.end()
	trace.add("after end")
	text := trace.String()
	if !strings.Contains(text, "(5 more lines)") || strings.Contains(text, "after end") || !strings.HasPrefix(text, "reason=network\n") {
		t.Fatalf("trace = %q", text)
	}
}

func TestErrorClass(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{socket.ErrWithStatusCode{StatusCode: 403}, "http status 403"},
		{whatsmeow.ErrHandshakeTimeout, "handshake timeout"},
		{whatsmeow.ErrNotConnected, "connection closed"},
		{fmt.Errorf("dial: %w", syscall.ECONNABORTED), fmt.Sprintf("network errno %d", int(syscall.ECONNABORTED))},
		{context.DeadlineExceeded, "timeout"},
		{errors.New("x"), "other"},
	} {
		if got := errorClass(tc.err); got != tc.want {
			t.Errorf("errorClass(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestLinkFailureReason(t *testing.T) {
	if got := LinkFailureReason("no answer: " + (&LinkError{ReasonPasskey}).Error()); got != ReasonPasskey {
		t.Fatalf("reason = %q", got)
	}
	if got := LinkFailureReason("whatsapp: cannot connect"); got != "" {
		t.Fatalf("reason = %q, want none", got)
	}
}

// The pairing relies on log lines of whatsmeow; an update that rewords one must fail here.
func TestPairLogFormatsExistInWhatsmeow(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "go.mau.fi/whatsmeow").Output()
	if err != nil {
		t.Skipf("module directory unknown: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(strings.TrimSpace(string(out)), "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no whatsmeow sources: %v", err)
	}
	var source strings.Builder
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		source.Write(data)
	}
	for _, format := range []string{logAuthenticated, logLoginIgnored, logExchangeFailed, "pairing ref mismatch in code pair notification"} {
		if !strings.Contains(source.String(), format) {
			t.Errorf("whatsmeow no longer logs %q", format)
		}
	}
}
