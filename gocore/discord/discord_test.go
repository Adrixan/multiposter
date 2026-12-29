package discord

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/Adrixan/multiposter/gocore/social/socialtest"
)

const hook = "https://discord.com/api/webhooks/42/private-token"

func TestParse(t *testing.T) {
	for _, host := range []string{"discord.com", "ptb.discord.com", "canary.discord.com", "discordapp.com"} {
		for _, version := range []string{"", "v9/", "v123/"} {
			h, err := parse("https://" + host + "/api/" + version + "webhooks/123/A.z_-?wait=no#extra")
			if err != nil || h.endpoint() != "https://discord.com/api/v10/webhooks/123/A.z_-" {
				t.Fatal("normalisation")
			}
		}
	}
	for _, raw := range []string{"", "http://discord.com/api/webhooks/42/t", "https://user@discord.com/api/webhooks/42/t", "https://discord.com:443/api/webhooks/42/t", "https://discord.com.evil.test/api/webhooks/42/t", "https://evil.test/api/webhooks/42/t", hook + "/extra", hook + "%2fother", hook + "/", hook + "%0A", "https://discord.com/api/webhooks/42/..", "https://discord.com/api/webhooks/id/token", "https://discord.com/api/v/webhooks/42/t", "https://discord.com/api/webhooks/42/"} {
		if _, err := parse(raw); err != social.BadInput {
			t.Fatal("unsafe input accepted")
		}
	}
}

func TestWebhooks(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "hooks")
	c, _ := New(path)
	if ok, err := c.Linked(); ok || err != nil {
		t.Fatal("unexpected link")
	}
	calls := 0
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "GET" || r.URL.RawQuery != "" || r.Host != "discord.com" {
			t.Fatal("lookup")
		}
		if r.URL.Path == "/api/v10/webhooks/9/token" {
			io.WriteString(w, `{"id":"9","name":"Beta"}`)
			return
		}
		io.WriteString(w, `{"id":"42","name":"Zeta"}`)
	})
	g, err := c.AddWebhook(ctx, hook+"?thread_id=1", "")
	if err != nil || g != social.Target("42", "Zeta") {
		t.Fatal("default name")
	}
	if _, err := c.AddWebhook(ctx, "https://discord.com/api/webhooks/9/token", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddWebhook(ctx, hook+"-rotated", " New "); err != nil {
		t.Fatal(err)
	}
	if groups, err := c.Groups(); err != nil || len(groups) != 2 || groups[0].ID != "9" || groups[1].Title != "New" {
		t.Fatal("update and sort")
	}
	if c.RenameWebhook("42", " ") != social.BadInput || c.RenameWebhook("42", "Alpha") != nil {
		t.Fatal("rename")
	}
	if calls != 3 {
		t.Fatal("unexpected network operation")
	}
	c, _ = New(path)
	if ok, err := c.Linked(); !ok || err != nil {
		t.Fatal("lost link")
	}
	if groups, err := c.Groups(); err != nil || groups[0] != social.Target("42", "Alpha") {
		t.Fatal("persisted rename")
	}
	photo := socialtest.File(t, []byte("jpeg"))
	calls = 0
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.String() != "https://discord.com/api/v10/webhooks/42/private-token-rotated?wait=true" {
			t.Fatal("send endpoint")
		}
		socialtest.CheckFile(t, r, "files[0]")
		var p struct {
			Content  string
			Mentions struct{ Parse []string } `json:"allowed_mentions"`
		}
		if json.Unmarshal([]byte(r.FormValue("payload_json")), &p) != nil || p.Content != "@everyone" || p.Mentions.Parse == nil || len(p.Mentions.Parse) > 0 {
			t.Fatal("mention protection")
		}
		if calls == 1 {
			w.WriteHeader(429)
			io.WriteString(w, `{"retry_after":0}`)
			return
		}
		io.WriteString(w, `{"id":"5"}`)
	})
	if c.SendPhoto(ctx, "42", photo, strings.Repeat("ü", 2001)) != social.CaptionTooLong || calls != 0 {
		t.Fatal("caption limit")
	}
	if c.SendPhoto(ctx, "42", photo, "@everyone") != nil || calls != 2 {
		t.Fatal("send")
	}
	c.http.Transport = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
		r.Body.Close()
		calls++
		return nil, errors.New(r.URL.String() + " Alpha private.jpg sensitive caption")
	})
	err = c.SendPhoto(ctx, "42", photo, "sensitive caption")
	if calls != 3 || err != social.Network || err.Error() != "multiposter.social:network" {
		t.Fatal("unsafe failure or duplicate send")
	}
	if c.RemoveWebhook("42") != nil || c.RemoveWebhook("9") != nil || calls != 3 {
		t.Fatal("local removal")
	}
	if ok, err := c.Linked(); ok || err != nil {
		t.Fatal("removal left a link")
	}
}

func TestGoneAndCorrupt(t *testing.T) {
	c, _ := New(filepath.Join(t.TempDir(), "hooks"))
	for _, status := range []int{401, 404} {
		c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) })
		if _, err := c.AddWebhook(t.Context(), hook, "private"); err != social.WebhookGone {
			t.Fatal("gone")
		}
	}
	for _, value := range []any{nil, collection{}, collection{"42": {ID: "42", Name: "test", Token: "invalid?x"}}} {
		if c.file.Save(value) != nil {
			t.Fatal("fixture")
		}
		if _, err := c.Linked(); err != social.Store {
			t.Fatal("corrupt store")
		}
	}
}
