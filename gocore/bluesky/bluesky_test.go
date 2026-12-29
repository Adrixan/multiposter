package bluesky

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/Adrixan/multiposter/gocore/social/socialtest"
)

func TestFacets(t *testing.T) {
	for _, tc := range []struct {
		text       string
		start, end int
		key, value string
	}{
		{"#Start!", 0, 6, "tag", "Start"},
		{"ä😀 https://ex.test/x.", 7, 24, "uri", "https://ex.test/x"},
		{"ä😀 #Grün,", 7, 13, "tag", "Grün"},
		{"(http://a.test/p(q)).", 1, 19, "uri", "http://a.test/p(q)"},
		{"https://a.test/#frag!", 0, 20, "uri", "https://a.test/#frag"},
	} {
		f := detect(tc.text)
		if len(f) != 1 || f[0].Index.Start != tc.start || f[0].Index.End != tc.end || f[0].Features[0][tc.key] != tc.value {
			t.Error("wrong rich text range", tc.start, tc.end)
		}
	}
	if len(detect("a#inword #123 and ftp://example.test")) != 0 {
		t.Fatal("spurious facet")
	}
	if f := detect("#Start, ä😀 https://ex.test/x. #Grün!"); len(f) != 3 || f[2].Index.Start != 34 || f[2].Index.End != 40 {
		t.Fatal("combined facets")
	}
}

func fixture(t *testing.T, large bool) string {
	t.Helper()
	var b bytes.Buffer
	if jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 20, 10)), nil) != nil {
		t.Fatal("encode")
	}
	if large {
		b.Write(bytes.Repeat([]byte{1}, imageLimit))
	}
	return socialtest.File(t, b.Bytes())
}

func TestReencode(t *testing.T) {
	p, err := prepare(t.Context(), fixture(t, true))
	if err != nil || len(p.data) > imageLimit {
		t.Fatal("image too large")
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(p.data)); err != nil || cfg.Width != 20 || cfg.Height != 10 {
		t.Fatal("bad output")
	}
	if _, err := prepare(t.Context(), socialtest.File(t, []byte("no JPEG"))); err != social.ImageRejected {
		t.Fatal("invalid image accepted")
	}
}

const login = `{"did":"did:plc:a","handle":"user.test","accessJwt":"access","refreshJwt":"refresh","didDoc":{"service":[{"id":"#other","serviceEndpoint":"https://other.test"},{"id":"did:plc:a#atproto_pds","serviceEndpoint":"https://pds.test/"}]}}`
const blob = `{"blob":{"$type":"blob","ref":{"$link":"cid"},"mimeType":"image/jpeg","size":10}}`

func signed(t *testing.T) *Client {
	t.Helper()
	c, _ := New(filepath.Join(t.TempDir(), "session"))
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.String() != "https://bsky.social/xrpc/com.atproto.server.createSession" {
			t.Fatal("login endpoint")
		}
		v := socialtest.Body(t, r)
		if v["identifier"] != "user.test" || v["password"] != "app-secret" {
			t.Fatal("credentials")
		}
		io.WriteString(w, login)
	})
	if err := c.SignIn(t.Context(), "@user.test", "app-secret"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(string(c.file))
	if err != nil || bytes.Contains(b, []byte("app-secret")) {
		t.Fatal("stored password")
	}
	c.http.Transport = socialtest.Handler(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected network call") })
	if ok, err := c.Linked(); !ok || err != nil {
		t.Fatal("link")
	}
	if g, err := c.Groups(); err != nil || len(g) != 1 || g[0] != social.Target("did:plc:a", "@user.test") {
		t.Fatal("profile")
	}
	return c
}

func TestSignInFailures(t *testing.T) {
	c, _ := New(filepath.Join(t.TempDir(), "session"))
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{401, `{"message":"app-secret user.test"}`, social.BadLogin},
		{400, `{"error":"AuthFactorTokenRequired"}`, social.TwoFactor},
		{200, "{}", social.Rejected},
	} {
		c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); io.WriteString(w, tc.body) })
		err := c.SignIn(t.Context(), "user.test", "app-secret")
		if err != tc.want || strings.Contains(err.Error(), "user.test") || strings.Contains(err.Error(), "app-secret") {
			t.Fatal("unsafe login failure")
		}
	}
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.Replace(login, "https://pds.test", "http://pds.test", 1))
	})
	if c.SignIn(t.Context(), "user.test", "app-secret") != nil {
		t.Fatal("fallback login")
	}
	if s, err := social.Load(c.file, valid); err != nil || s.PDS != "https://bsky.social" {
		t.Fatal("insecure endpoint")
	}
	if c.file.Save(session{}) != nil {
		t.Fatal("fixture")
	}
	if _, err := c.Linked(); err != social.Store {
		t.Fatal("corrupt store")
	}
}

func TestSendRefreshAndLogout(t *testing.T) {
	c := signed(t)
	count := 0
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		count++
		if r.Host != "pds.test" || r.Method != "POST" {
			t.Fatal("PDS")
		}
		token := r.Header.Get("Authorization")
		switch count {
		case 1:
			if token != "Bearer access" || r.URL.Path != "/xrpc/com.atproto.repo.uploadBlob" || r.Header.Get("Content-Type") != "image/jpeg" {
				t.Fatal("upload")
			}
			io.WriteString(w, blob)
		case 2:
			if token != "Bearer access" || r.URL.Path != "/xrpc/com.atproto.repo.createRecord" {
				t.Fatal("record")
			}
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"ExpiredToken"}`)
		case 3:
			if token != "Bearer refresh" || r.URL.Path != "/xrpc/com.atproto.server.refreshSession" {
				t.Fatal("refresh")
			}
			io.WriteString(w, `{"accessJwt":"new","refreshJwt":"next","did":"did:plc:a","handle":"user.test"}`)
		case 4:
			s, err := social.Load(c.file, valid)
			if err != nil || s.Access != "new" || s.Refresh != "next" || token != "Bearer new" {
				t.Fatal("rotation not durable before replay")
			}
			body := socialtest.Body(t, r)
			post := body["record"].(map[string]any)
			if body["repo"] != "did:plc:a" || body["collection"] != "app.bsky.feed.post" || post["$type"] != "app.bsky.feed.post" || post["text"] != "#Hallo" || len(post["facets"].([]any)) != 1 {
				t.Fatal("post")
			}
			stamp := post["createdAt"].(string)
			if _, err := time.Parse(time.RFC3339Nano, stamp); err != nil || !strings.HasSuffix(stamp, "Z") {
				t.Fatal("UTC")
			}
			embed := post["embed"].(map[string]any)
			img := embed["images"].([]any)[0].(map[string]any)
			ratio := img["aspectRatio"].(map[string]any)
			if embed["$type"] != "app.bsky.embed.images" || img["alt"] != "" || ratio["width"] != 20.0 || ratio["height"] != 10.0 || img["image"].(map[string]any)["$type"] != "blob" {
				t.Fatal("embed")
			}
			io.WriteString(w, "{}")
		case 5:
			if token != "Bearer next" || r.URL.Path != "/xrpc/com.atproto.server.deleteSession" {
				t.Fatal("logout")
			}
			w.WriteHeader(503)
		default:
			t.Fatal("duplicate")
		}
	})
	if err := c.SendPhoto(t.Context(), "did:plc:a", fixture(t, false), "#Hallo"); err != nil || count != 4 {
		t.Fatal("send")
	}
	if c.LogOut(t.Context()) != social.RemoteLogoutFailed || count != 5 {
		t.Fatal("remote logout failure")
	}
	if ok, err := c.Linked(); ok || err != nil {
		t.Fatal("local session survived")
	}
}

func TestRefusedRefresh(t *testing.T) {
	c := signed(t)
	calls := 0
	c.http.Transport = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(400)
		if calls == 1 {
			io.WriteString(w, `{"error":"ExpiredToken"}`)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "refreshSession") {
			t.Fatal("unexpected replay")
		}
		io.WriteString(w, `{"error":"InvalidToken"}`)
	})
	if err := c.SendPhoto(t.Context(), "did:plc:a", fixture(t, false), ""); err != social.SignedOut || calls != 2 {
		t.Fatal("refusal")
	}
}

func TestLostUploadIsNoPost(t *testing.T) {
	c := signed(t)
	calls := 0
	c.http.Transport = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
		calls++
		r.Body.Close()
		return nil, errors.New("connection lost")
	})
	if err := c.SendPhoto(t.Context(), "did:plc:a", fixture(t, false), "a"); err != social.UploadFailed || calls != 1 {
		t.Fatalf("got %v after %d calls", err, calls)
	}
}

func TestPostFailures(t *testing.T) {
	c := signed(t)
	path := fixture(t, false)
	if c.SendPhoto(t.Context(), "did:plc:a", path, strings.Repeat("ü", 1501)) != social.CaptionTooLong {
		t.Fatal("byte limit")
	}
	for _, want := range []error{social.Network, social.CaptionTooLong} {
		calls := 0
		c.http.Transport = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 2 && want == social.Network {
				r.Body.Close()
				return nil, errors.New("access user.test private.jpg")
			}
			return socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
				if calls == 1 {
					io.WriteString(w, blob)
					return
				}
				w.WriteHeader(400)
				json.NewEncoder(w).Encode(map[string]string{"error": "InvalidRequest", "message": "text exceeds 300 graphemes"})
			}).RoundTrip(r)
		})
		if err := c.SendPhoto(context.Background(), "did:plc:a", path, strings.Repeat("a", 301)); err != want || calls != 2 {
			t.Fatal("replayed or misclassified post")
		}
	}
}
