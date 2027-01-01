package unofficial

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/Adrixan/multiposter/gocore/social/socialtest"
)

func TestInstagramPublicationCheck(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		want        error
	}{
		{"html", "<html><script src='/challenge.js'></script></html>", social.Network},
		{"checkpoint", `{"status":"fail","checkpoint_url":"/challenge/private/"}`, social.Challenge},
		{"nested", `{"challenge":{"url":"https://i.instagram.com/challenge/private/"}}`, social.Challenge},
		{"conflicting", `{"status":"ok","two_factor_required":true,"media":{"id":"99","media_type":1}}`, social.Network},
		{"apiPath", `{"challenge":{"api_path":"/challenge/private/"}}`, social.Challenge},
		{"mfa", `{"two_factor_required":true}`, social.Challenge},
		{"require_login", `{"require_login":true,"status":"fail"}`, social.SignedOut},
		{"comet_signed_out", `for (;;);{"error":1357001,"errorSummary":"Not Logged In"}`, social.SignedOut},
		{"xssi_ok", `for (;;);{"status":"ok","media":{"id":"99","media_type":1}}`, nil},
		{"empty", `{"challenge":{},"status":"ok","media":{"id":"99","media_type":1}}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, instagram)
			calls := 0
			c.rt = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) { calls++; fmt.Fprint(w, tc.reply) })
			a, _ := c.parse(metaSession)
			err := c.configure(t.Context(), a, instagram.finalPath, nil)
			page := c.VerificationPage()
			if tc.name == "checkpoint" || tc.name == "nested" || tc.name == "apiPath" {
				if page != instagramSite+"/challenge/private/" {
					t.Fatal("missing check")
				}
			} else if tc.want == nil || tc.want == social.SignedOut {
				if page != "" {
					t.Fatal("unexpected fallback")
				}
			} else if page != instagramSite+"/" {
				t.Fatal("wrong fallback")
			}
			if tc.name == "html" && err != nil && social.Detail(err.Error()) != "publish 200 html" {
				t.Fatal("unmarked HTML")
			}
			if calls != 1 || !errors.Is(err, tc.want) || err != nil && strings.Contains(err.Error(), "private") {
				t.Fatalf("calls=%d, error=%v", calls, err)
			}
		})
	}
}

func TestCheckPageBoundToInstagram(t *testing.T) {
	for _, raw := range []string{
		"https://www.instagram.com.invalid/challenge/a",
		"https://www.instagram.com@other.invalid/challenge/a",
		"http://www.instagram.com/challenge/a",
		"//other.invalid/challenge/a",
		"/challenge/../accounts/",
		"/challenge/%2e%2e/",
		"/challenge/abc\\x",
		"/accounts/logout/",
		"/api/v1/challenge/1/",
		"https://evil.invalid/challenge/1",
	} {
		if checkURL(raw) != "" {
			t.Error("unsafe check URL")
		}
	}
	for _, raw := range []string{
		"/challenge/a/?ctx=b",
		"https://www.instagram.com/challenge/a/?ctx=b",
		"https://instagram.com/challenge/a/?ctx=b",
		"https://i.instagram.com/challenge/a/?ctx=b",
	} {
		if checkURL(raw) != instagramSite+"/challenge/a/?ctx=b" {
			t.Error("lost challenge")
		}
	}
}

func TestInstagramRefresh(t *testing.T) {
	c := newTestClient(t, instagram)
	calls := 0
	identity := instagram.identity
	c.rt = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != instagram.identifyPath || r.Method != "GET" {
			t.Fatal("unexpected send")
		}
		calls++
		fmt.Fprint(w, identity)
	})
	ctx := t.Context()
	if err := c.Link(ctx, metaSession+"; mid=visit; ig_did=device; datr=browser", instagram.choice); err != nil {
		t.Fatal(err)
	}
	before, _ := c.load()
	id := instagram.key
	original, err := c.InstagramCookies(id)
	if err != nil || original != metaSession+"; ds_user_id=123; mid=visit; ig_did=device; datr=browser" {
		t.Fatal("wrong verification session")
	}
	refreshed := strings.Replace(metaSession, "sample", "verified", 1)
	if err := c.RefreshInstagram(ctx, id, strings.Replace(refreshed, "123", "42", 1)); err != social.BadLogin || calls != 1 {
		t.Fatal("wrong account")
	}
	identity = `{"message":"challenge_required"}`
	if err := c.RefreshInstagram(ctx, id, refreshed); err != social.Challenge {
		t.Fatal("premature success")
	}
	identity = `{"status":"ok","user":{"pk":42,"username":"other"}}`
	if err := c.RefreshInstagram(ctx, id, refreshed); err != social.BadLogin {
		t.Fatal("server identity mismatch")
	}
	if got, _ := c.InstagramCookies(id); got != original {
		t.Fatal("failed check replaced session")
	}
	identity = instagram.identity
	if err := c.RefreshInstagram(ctx, id, refreshed); err != nil {
		t.Fatal(err)
	}
	after, _ := c.load()
	if len(after) != 1 || after[id].Device != before[id].Device || after[id].Facebook != instagram.choice || after[id].Label != before[id].Label || !strings.Contains(after[id].Key, "verified") {
		t.Fatal("account or audience changed")
	}
	if err := c.Remove(id); err != nil {
		t.Fatal(err)
	}
	if _, err := c.InstagramCookies(id); err != social.SignedOut {
		t.Fatal("removed account still accessible")
	}
	if c.RefreshInstagram(ctx, id, refreshed) != social.SignedOut {
		t.Fatal("removed account restored")
	}
}
