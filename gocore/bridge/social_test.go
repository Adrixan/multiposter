package bridge

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Adrixan/multiposter/gocore/social"
)

type fakeSocial struct{ started chan struct{} }

func (f *fakeSocial) Linked() (bool, error) { return true, nil }
func (f *fakeSocial) Groups() ([]social.Group, error) {
	return []social.Group{social.Target("7", "Name")}, nil
}
func (f *fakeSocial) SendPhoto(ctx context.Context, id, path, caption string) error {
	if _, ok := ctx.Deadline(); !ok {
		panic("unbounded send")
	}
	close(f.started)
	<-ctx.Done()
	return social.Timeout
}
func (f *fakeSocial) AddWebhook(context.Context, string, string) (social.Group, error) {
	return social.Target("7", "Name"), nil
}
func (f *fakeSocial) RenameWebhook(string, string) error { return nil }
func (f *fakeSocial) RemoveWebhook(string) error         { return nil }

func TestSocialBridge(t *testing.T) {
	f := &fakeSocial{started: make(chan struct{})}
	d := &Discord{api: f, r: newRunner()}
	const entry = `{"id":"7","title":"Name","kind":"group"}`
	if g, err := d.AddWebhook("", ""); err != nil || g != entry {
		t.Fatal("webhook JSON")
	}
	if g, err := d.GroupsJSON(); err != nil || g != "["+entry+"]" {
		t.Fatal("group JSON")
	}
	done := make(chan error, 1)
	go func() { done <- d.SendPhoto("7", "private.jpg", "caption") }()
	select {
	case <-f.started:
	case <-time.After(time.Second):
		t.Fatal("send did not start")
	}
	d.Close()
	select {
	case err := <-done:
		if err != social.Timeout {
			t.Fatal("cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("blocked close")
	}
	if _, err := d.Linked(); err != errClosed {
		t.Fatal("client still usable")
	}
	if _, err := d.AddWebhook("", ""); err != errClosed {
		t.Fatal("add after close")
	}
	if d.RemoveWebhook("") != errClosed || d.RenameWebhook("", "") != errClosed {
		t.Fatal("mutation after close")
	}
}

func TestSocialConstructors(t *testing.T) {
	dir := t.TempDir()
	b, err := NewBluesky(filepath.Join(dir, "bluesky"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewMastodon(filepath.Join(dir, "mastodon"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDiscord(filepath.Join(dir, "discord"))
	if err != nil {
		t.Fatal(err)
	}
	for _, linked := range []func() (bool, error){b.Linked, m.Linked, d.Linked} {
		if ok, err := linked(); ok || err != nil {
			t.Fatal("new link")
		}
	}
	if limit, err := m.CaptionLimit(); err != nil || limit != 500 {
		t.Fatal("default limit")
	}
	if g, err := d.GroupsJSON(); err != nil || g != "[]" {
		t.Fatal("empty list")
	}
	b.Close()
	m.Close()
	d.Close()
	if b.SignIn("", "") != errClosed || b.LogOut() != errClosed || m.LogOut() != errClosed || m.FinishSignIn("") != errClosed {
		t.Fatal("closed login")
	}
	if _, err := m.BeginSignIn(""); err != errClosed {
		t.Fatal("closed authorization")
	}
	if _, err := m.CaptionLimit(); err != errClosed {
		t.Fatal("closed limit")
	}
	if _, err := NewBluesky(""); err != social.BadInput {
		t.Fatal("empty path")
	}
}

func TestSocialFailure(t *testing.T) {
	for _, token := range []string{"bad_input", "bad_login", "two_factor", "signed_out", "code_invalid", "server_unsupported", "webhook_gone", "caption_too_long", "image_rejected", "rate_limited", "network", "timeout", "rejected", "store", "remote_logout_failed"} {
		if SocialFailure(social.Failure(token).Error()) != token {
			t.Fatal("unknown token")
		}
	}
	for _, s := range []string{"", "network", "multiposter.social:nope", "wrapped multiposter.social:timeout", "multiposter.social:store secret"} {
		if SocialFailure(s) != "" {
			t.Fatal("foreign error recognized")
		}
	}
	if SocialDetail("multiposter.social:rejected:publish 404") != "publish 404" || SocialDetail("multiposter.social:rejected:A name") != "" || SocialDetail("nope:publish 404") != "" {
		t.Fatal("detail")
	}
	r := newRunner()
	defer r.close()
	err := socialRun(r, time.Nanosecond, func(ctx context.Context) error {
		<-ctx.Done()
		return social.Explain(social.UploadFailed, "processing", "registered", "A Name", "secret=value")
	})
	if SocialFailure(err.Error()) != "upload_failed" || SocialDetail(err.Error()) != "processing registered" {
		t.Fatal("deadline lost detail")
	}
	err = socialRun(r, time.Nanosecond, func(ctx context.Context) error { <-ctx.Done(); return social.Timeout })
	if err != social.Timeout || SocialFailure(err.Error()) != "timeout" {
		t.Fatal("deadline lost reason")
	}
	err = socialRun(r, listTimeout, func(context.Context) error { panic("secret caption private.jpg") })
	if err != errInternal || SocialFailure(err.Error()) != "" {
		t.Fatal("panic leaked")
	}
}
