package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Adrixan/multiposter/gocore/signal"
)

type fakeSignal struct {
	linked    bool
	linkURL   string
	waitErr   error
	groups    []signal.Group
	sendErr   error
	logoutErr error
	closed    bool
	started   chan struct{}
}

func (f *fakeSignal) Linked() (bool, error) { return f.linked, nil }
func (f *fakeSignal) StartLink(context.Context) (string, error) {
	return f.linkURL, nil
}
func (f *fakeSignal) WaitLinked(ctx context.Context) error {
	if f.started != nil {
		close(f.started)
		<-ctx.Done()
		return signal.FailureLinkExpired
	}
	return f.waitErr
}
func (f *fakeSignal) Groups(context.Context) ([]signal.Group, error) { return f.groups, nil }
func (f *fakeSignal) SendPhoto(context.Context, string, string, string) error {
	return f.sendErr
}
func (f *fakeSignal) LogOut(context.Context) error { return f.logoutErr }
func (f *fakeSignal) Close() error                 { f.closed = true; return nil }

func TestSignalBridge(t *testing.T) {
	f := &fakeSignal{
		linked:  true,
		linkURL: "sgnl://linkdevice?uuid=test",
		groups:  []signal.Group{{ID: "7", Title: "Name", Kind: signal.KindGroup}},
	}
	s := &Signal{api: f, r: newRunner()}
	if ok, err := s.Linked(); !ok || err != nil {
		t.Fatal("linked")
	}
	if url, err := s.LinkURL(); err != nil || url != f.linkURL {
		t.Fatal("link URL")
	}
	if err := s.WaitLinked(); err != nil {
		t.Fatal("wait")
	}
	const entry = `{"id":"7","title":"Name","kind":"group"}`
	if g, err := s.GroupsJSON(); err != nil || g != "["+entry+"]" {
		t.Fatal("group JSON")
	}
	if err := s.SendPhoto("7", "private.jpg", "caption"); err != nil {
		t.Fatal("send")
	}
	if err := s.LogOut(); err != nil {
		t.Fatal("logout")
	}
	if err := s.Close(); err != nil || !f.closed {
		t.Fatal("close")
	}
	if _, err := s.Linked(); err != errClosed {
		t.Fatal("linked after close")
	}
	if _, err := s.LinkURL(); err != errClosed {
		t.Fatal("link after close")
	}
	if err := s.WaitLinked(); err != errClosed {
		t.Fatal("wait after close")
	}
	if _, err := s.GroupsJSON(); err != errClosed {
		t.Fatal("groups after close")
	}
	if err := s.SendPhoto("7", "private.jpg", "caption"); err != errClosed {
		t.Fatal("send after close")
	}
	if err := s.LogOut(); err != errClosed {
		t.Fatal("logout after close")
	}
}

func TestSignalBridgeCancel(t *testing.T) {
	f := &fakeSignal{started: make(chan struct{})}
	s := &Signal{api: f, r: newRunner()}
	done := make(chan error, 1)
	go func() { done <- s.WaitLinked() }()
	select {
	case <-f.started:
	case <-time.After(time.Second):
		t.Fatal("wait did not start")
	}
	s.Close()
	select {
	case err := <-done:
		if !errors.Is(err, signal.FailureLinkExpired) || SignalFailure(err.Error()) != "link_expired" {
			t.Fatalf("cancellation lost the reason: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("blocked close")
	}
}

func TestSignalFailure(t *testing.T) {
	for _, token := range []string{
		"bad_input", "not_linked", "already_linked", "store", "closed", "timeout", "network", "upload",
		"send", "partial", "maybe_delivered", "remote_logout_failed",
		"link_expired", "link_canceled", "link_network", "link_rejected", "link_outdated", "link_unknown",
	} {
		if SignalFailure(signal.Failure(token).Error()) != token {
			t.Fatalf("unknown token %q", token)
		}
	}
	for _, s := range []string{"", "network", "multiposter.signal:nope", "wrapped multiposter.signal:store", "multiposter.signal:store secret"} {
		if SignalFailure(s) != "" {
			t.Fatalf("foreign error recognized: %q", s)
		}
	}
	r := newRunner()
	defer r.close()
	err := signalRun(r, time.Nanosecond, func(ctx context.Context) error { <-ctx.Done(); return signal.FailureMaybeDelivered })
	if !errors.Is(err, signal.FailureMaybeDelivered) || SignalFailure(err.Error()) != "maybe_delivered" {
		t.Fatal("deadline lost reason")
	}
	err = signalRun(r, listTimeout, func(context.Context) error { panic("secret caption private.jpg") })
	if err != errInternal || SignalFailure(err.Error()) != "" {
		t.Fatal("panic leaked")
	}
}

// The real store path: no network, no account, just the SQLite schema in a private directory.
func TestNewSignal(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "signal", "signal.db")
	s, err := NewSignal(dbPath, "Testgerät")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Linked(); ok || err != nil {
		t.Fatal("fresh store linked")
	}
	if g, err := s.GroupsJSON(); err == nil || g != "" {
		t.Fatal("groups without link")
	} else if SignalFailure(err.Error()) != "not_linked" {
		t.Fatalf("groups without link: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Dir(dbPath))
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatal("store directory not private")
	}
	fi, err = os.Stat(dbPath)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatal("store file not private")
	}
	if _, err := NewSignal("", ""); SignalFailure(err.Error()) != "bad_input" {
		t.Fatal("empty path")
	}
	broken := filepath.Join(dir, "broken", "signal.db")
	if err := os.MkdirAll(filepath.Dir(broken), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("this is not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewSignal(broken, ""); SignalFailure(err.Error()) != "store" {
		t.Fatalf("damaged store: %v", err)
	}
}
