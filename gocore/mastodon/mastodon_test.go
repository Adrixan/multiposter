package mastodon

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/Adrixan/multiposter/gocore/social/socialtest"
)

func TestServer(t *testing.T) {
	for _, s := range []string{" Social.Test ", "https://social.test/", "@person@SOCIAL.test", "social.test/"} {
		if h, err := normalize(s); err != nil || h != "social.test" {
			t.Fatal("valid server refused")
		}
	}
	for _, s := range []string{"", "localhost", "sub.localhost", "127.0.0.1", "127.1", "https://[::1]/", "http://social.test", "social.test@evil.test", "https://user@social.test", "https://a.test?b", "social.test/a", "social.test/#", "@a@host.test/path", "@@host.test", "@a@b@c.test", "a..test", "-a.test", "https://host.test/%2f", "https://host.test:443"} {
		if _, err := normalize(s); err != social.BadInput {
			t.Fatal("invalid server accepted")
		}
	}
}

func signIn(t *testing.T, pkce bool) *Client {
	t.Helper()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "account")
	c, _ := New(path)
	if n, err := c.CaptionLimit(); err != nil || n != 500 {
		t.Fatal("unknown limit")
	}
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "social.test" {
			t.Fatal("server")
		}
		switch r.URL.Path {
		case "/api/v1/apps":
			v := socialtest.Body(t, r)
			if r.Method != "POST" || len(v) != 3 || v["client_name"] != "Multiposter" || v["redirect_uris"] != "multiposter://mastodon" || v["scopes"] != "read:accounts write:media write:statuses" {
				t.Fatal("app registration")
			}
			io.WriteString(w, `{"client_id":"client","client_secret":"private"}`)
		case "/.well-known/oauth-authorization-server":
			if !pkce {
				w.WriteHeader(404)
				return
			}
			io.WriteString(w, `{"code_challenge_methods_supported":["S256"]}`)
		default:
			t.Fatal("unexpected request")
		}
	})
	auth, err := c.BeginSignIn(ctx, "@person@social.test")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(auth)
	if err != nil || u.Host != "social.test" || u.Path != "/oauth/authorize" || u.Scheme != "https" || strings.Contains(auth, "private") {
		t.Fatal("authorize URL")
	}
	q := u.Query()
	if q.Get("client_id") != "client" || q.Get("response_type") != "code" || q.Get("scope") != scope || q.Get("redirect_uri") != redirect {
		t.Fatal("authorize fields")
	}
	if len(q.Get("state")) != 43 || pkce != (q.Get("code_challenge_method") == "S256") {
		t.Fatal("PKCE negotiation")
	}
	// Discard all in-memory state before the sign-in returns.
	c, _ = New(path)
	if ok, err := c.Linked(); ok || err != nil {
		t.Fatal("pending became linked")
	}
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			v := socialtest.Body(t, r)
			if v["code"] != "secret-code" || v["client_secret"] != "private" || v["client_id"] != "client" || v["grant_type"] != "authorization_code" || v["redirect_uri"] != redirect {
				t.Fatal("exchange")
			}
			if verifier, ok := v["code_verifier"].(string); ok != pkce {
				t.Fatal("wrong flow")
			} else if ok {
				sum := sha256.Sum256([]byte(verifier))
				if len(verifier) != 43 || base64.RawURLEncoding.EncodeToString(sum[:]) != q.Get("code_challenge") {
					t.Fatal("PKCE mismatch")
				}
			}
			io.WriteString(w, `{"access_token":"sensitive"}`)
		case "/api/v1/accounts/verify_credentials":
			if r.Header.Get("Authorization") != "Bearer sensitive" {
				t.Fatal("token")
			}
			io.WriteString(w, `{"id":"7","username":"person"}`)
		case "/api/v2/instance":
			if !pkce {
				w.WriteHeader(404)
				return
			}
			io.WriteString(w, `{"configuration":{"statuses":{"max_characters":1500}}}`)
		default:
			t.Fatal("unexpected exchange request")
		}
	})
	calls := c.http.Transport
	c.http.Transport = socialtest.Handler(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected exchange") })
	back := redirect + "?code=secret-code&state="
	for _, result := range []string{"", "secret-code", back, back + "other", redirect + "?error=access_denied&state=" + q.Get("state"),
		"https://social.test/?code=secret-code&state=" + q.Get("state"), "multiposter://mastodon.test?code=secret-code&state=" + q.Get("state")} {
		if c.FinishSignIn(ctx, result) != social.CodeInvalid {
			t.Fatal("accepted a foreign result")
		}
	}
	c.http.Transport = calls
	if err := c.FinishSignIn(ctx, back+q.Get("state")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".pending"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("pending remains")
	}
	c.http.Transport = socialtest.Handler(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected request") })
	if ok, err := c.Linked(); err != nil || !ok {
		t.Fatal("not linked")
	}
	if g, err := c.Groups(); err != nil || len(g) != 1 || g[0] != social.Target("7@social.test", "@person@social.test") {
		t.Fatal("profile")
	}
	limit := 500
	if pkce {
		limit = 1500
	}
	if n, err := c.CaptionLimit(); err != nil || n != limit {
		t.Fatal("stored limit")
	}
	return c
}

func TestRestartAndMediaPoll(t *testing.T) {
	c := signIn(t, true)
	ctx := t.Context()
	calls := 0
	key := ""
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer sensitive" {
			t.Fatal("authorization")
		}
		switch calls {
		case 1:
			if r.URL.Path != "/api/v2/media" || r.Method != "POST" {
				t.Fatal("upload")
			}
			socialtest.CheckFile(t, r, "file")
			w.WriteHeader(202)
			io.WriteString(w, `{"id":"89","url":null}`)
		case 2, 3:
			if r.URL.Path != "/api/v1/media/89" || r.Method != "GET" {
				t.Fatal("poll")
			}
			if calls == 2 {
				w.WriteHeader(206)
				io.WriteString(w, `{"id":"89","url":null}`)
				return
			}
			io.WriteString(w, `{"id":"89","url":"https://media.test"}`)
		case 4, 5:
			if r.URL.Path != "/api/v1/statuses" || r.Method != "POST" || r.GetBody != nil {
				t.Fatal("status endpoint")
			}
			v := socialtest.Body(t, r)
			if len(v) != 2 || v["status"] != "caption" || v["media_ids"].([]any)[0] != "89" {
				t.Fatal("status body")
			}
			if calls == 4 {
				key = r.Header.Get("Idempotency-Key")
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(429)
				return
			}
			if key == "" || key != r.Header.Get("Idempotency-Key") {
				t.Fatal("lost idempotency key")
			}
			io.WriteString(w, `{"id":"99"}`)
		default:
			t.Fatal("duplicate")
		}
	})
	if err := c.SendPhoto(ctx, "7@social.test", socialtest.File(t, []byte("jpeg")), "caption"); err != nil || calls != 5 {
		t.Fatal("media flow")
	}
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		v := socialtest.Body(t, r)
		if r.URL.Path != "/oauth/revoke" || v["client_id"] != "client" || v["client_secret"] != "private" || v["token"] != "sensitive" {
			t.Fatal("revoke")
		}
		w.WriteHeader(500)
	})
	if c.LogOut(ctx) != social.RemoteLogoutFailed {
		t.Fatal("failed revoke")
	}
	if ok, err := c.Linked(); err != nil || ok {
		t.Fatal("local logout")
	}
}

func TestPlainAndAmbiguousPost(t *testing.T) {
	c := signIn(t, false)
	calls := 0
	c.http.Transport = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return socialtest.Handler(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"id":"1"}`) }).RoundTrip(r)
		}
		r.Body.Close()
		return nil, errors.New("sensitive secret-code private caption person private.jpg")
	})
	err := c.SendPhoto(t.Context(), "7@social.test", socialtest.File(t, []byte("jpeg")), "caption")
	if calls != 2 || err != social.Network || err.Error() != "multiposter.social:network" {
		t.Fatal("unsafe error or duplicate send")
	}
}

func TestLostConnectionBeforeAndAfterPost(t *testing.T) {
	for _, test := range []struct {
		status int
		want   error
	}{{0, social.UploadFailed}, {502, social.Network}} {
		c := signIn(t, false)
		calls := 0
		c.http.Transport = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
			calls++
			if test.status == 0 {
				r.Body.Close()
				return nil, errors.New("connection lost")
			}
			return socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
				if calls > 1 {
					w.WriteHeader(test.status)
				}
				io.WriteString(w, `{"id":"1"}`)
			}).RoundTrip(r)
		})
		err := c.SendPhoto(t.Context(), "7@social.test", socialtest.File(t, []byte("jpeg")), "caption")
		if err != test.want {
			t.Fatalf("got %v, want %v", err, test.want)
		}
	}
}

func TestLoginFailures(t *testing.T) {
	c, _ := New(filepath.Join(t.TempDir(), "session"))
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
	if _, err := c.BeginSignIn(t.Context(), "example.test"); err != social.ServerUnsupported {
		t.Fatal("unsupported")
	}
	state := strings.Repeat("s", 43)
	back := redirect + "?code=code&state=" + state
	if c.FinishSignIn(t.Context(), back) != social.CodeInvalid {
		t.Fatal("missing pending")
	}
	if c.pending.Save(pending{App: application{Host: "social.test", ID: "abc", Secret: "secret"}, State: state}) != nil {
		t.Fatal("fixture")
	}
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(400) })
	if c.FinishSignIn(t.Context(), back) != social.CodeInvalid {
		t.Fatal("refused code")
	}
	if c.file.Save(account{}) != nil {
		t.Fatal("fixture")
	}
	if _, err := c.Linked(); err != social.Store {
		t.Fatal("invalid store")
	}
	if _, err := c.CaptionLimit(); err != social.Store {
		t.Fatal("masked store error")
	}
}
