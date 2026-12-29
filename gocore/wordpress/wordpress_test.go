package wordpress

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/Adrixan/multiposter/gocore/social/socialtest"
)

const author = `{"id":11,"capabilities":{"publish_posts":true,"upload_files":true}}`
const attachment = `{"id":42,"source_url":"https://cdn.example/photo.jpg?a=1&b=2"}`

func client(t *testing.T, handler socialtest.Handler) *Client {
	t.Helper()
	c, err := New(filepath.Join(t.TempDir(), "private", "account.json"))
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = handler
	return c
}

func TestBothSites(t *testing.T) {
	ctx := t.Context()
	var calls []string
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.URL.Host {
		case "example.org:8443":
			u, p, ok := r.BasicAuth()
			if !ok || u != "author" || p != "testpass" {
				t.Fatal("wrong direct credentials")
			}
		case "public-api.wordpress.com":
			if r.Header.Get("Authorization") != "Bearer testtoken" {
				t.Fatal("wrong cloud credentials")
			}
		default:
			t.Fatal("unexpected destination")
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/users/me"):
			if r.URL.Query().Get("context") != "edit" {
				t.Fatal("missing account context")
			}
			fmt.Fprint(w, author)
		case strings.HasSuffix(r.URL.Path, "/media"):
			socialtest.CheckFile(t, r, "file")
			w.WriteHeader(201)
			fmt.Fprint(w, attachment)
		case strings.HasSuffix(r.URL.Path, "/posts"):
			post := socialtest.Body(t, r)
			content, _ := post["content"].(string)
			if post["status"] != "publish" || !strings.Contains(content, `src="https://cdn.example/photo.jpg?a=1&amp;b=2"`) ||
				!strings.Contains(content, `&lt;b&gt;&amp; 🌅<br />&#91;gallery&#93;`) || strings.Count(content, "<img ") != 1 {
				t.Fatal("wrong photo or caption")
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"id":99,"status":"publish"}`)
		default:
			t.Fatal("unexpected request")
		}
	})
	if yes, err := c.Linked(); err != nil || yes {
		t.Fatal("empty store")
	}
	if err := c.Link(ctx, "https://Example.ORG:8443/trips/", "author", "test pass"); err != nil {
		t.Fatal(err)
	}
	// A blog linked with a WordPress.com token before 0.6.
	all, err := c.load()
	if err != nil {
		t.Fatal(err)
	}
	all["com/123"] = site{Address: "blog.example", BlogID: 123, Secret: "testtoken"}
	if err := c.file.Save(all); err != nil {
		t.Fatal(err)
	}
	// Reopen the store as the Android adapter does.
	reopened, err := New(string(c.file))
	if err != nil {
		t.Fatal(err)
	}
	reopened.http = c.http
	c = reopened
	groups, err := c.Groups()
	if err != nil || len(groups) != 2 || groups[0].ID != "com/123" || groups[1].ID != "site/example.org:8443/trips" {
		t.Fatal("incorrect identities")
	}
	b, _ := json.Marshal(groups)
	if strings.Contains(string(b), "testpass") || strings.Contains(string(b), "testtoken") || strings.Contains(string(b), "author") {
		t.Fatal("leaked credential")
	}
	info, err := os.Stat(string(c.file))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("non-private file")
	}
	jpeg := socialtest.File(t, []byte("jpeg"))
	for _, g := range groups {
		if err := c.SendPhoto(ctx, g.ID, jpeg, "<b>& 🌅\r\n[gallery]"); err != nil {
			t.Fatal(err)
		}
		if err := c.RemoveSite(g.ID); err != nil {
			t.Fatal(err)
		}
		if err := c.SendPhoto(ctx, g.ID, jpeg, "photo"); err != social.SignedOut {
			t.Fatal("stale list entry reused")
		}
	}
	if yes, err := c.Linked(); err != nil || yes {
		t.Fatal("last unlink failed")
	}
	expected := []string{
		"GET /trips/wp-json/wp/v2/users/me",
		"POST /wp/v2/sites/123/media", "POST /wp/v2/sites/123/posts",
		"POST /trips/wp-json/wp/v2/media", "POST /trips/wp-json/wp/v2/posts",
	}
	if strings.Join(calls, "|") != strings.Join(expected, "|") {
		t.Fatal("unexpected request order")
	}
}

func TestInvalidDestinationsNeverGetSecrets(t *testing.T) {
	c := client(t, func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected request") })
	for _, s := range []string{"", "http://example.org", "https://u:p@site.com", "//elsewhere", "bad host", "a.org?x", "a.org#x", "a.org/%2e%2e", "a.org/../x", "a.org:99999", "https://a.org\\@b.org"} {
		if c.Link(t.Context(), s, "author", "test") != social.BadInput {
			t.Errorf("accepted %q", s)
		}
	}
	if c.Link(t.Context(), "a.org", "", "test") != social.BadInput {
		t.Fatal("empty username")
	}
}

func TestRejectedLinkProtectsTheExistingOne(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Host {
		case "example.org":
			_, p, _ := r.BasicAuth()
			if p == "ok" {
				fmt.Fprint(w, author)
				return
			}
			w.Header().Set("Location", "https://bad.example/")
			w.WriteHeader(307)
		default:
			t.Fatal("followed redirect")
		}
	})
	if c.Link(t.Context(), "example.org", "test", "ok") != nil {
		t.Fatal("link")
	}
	if c.Link(t.Context(), "example.org", "test", "other") != social.Rejected {
		t.Fatal("redirect")
	}
	all, err := c.load()
	if err != nil || len(all) != 1 || all["site/example.org"].Secret != "ok" {
		t.Fatal("changed saved account")
	}
}

func TestFailedUploadsAndUnconfirmedPosts(t *testing.T) {
	for _, test := range []struct {
		name, media, post string
		want              error
		count             int
	}{
		{"bad media", `{"id":1,"source_url":"javascript:alert(1)"}`, "", social.ImageRejected, 1},
		{"bad status", attachment, `{"id":2,"status":"draft"}`, social.Rejected, 2},
		{"missing status", attachment, `{"id":2}`, social.Network, 2},
		{"ambiguous reply", attachment, "<html>", social.Network, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			count := 0
			c := client(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					fmt.Fprint(w, author)
					return
				}
				count++
				if count == 1 {
					fmt.Fprint(w, test.media)
				} else {
					fmt.Fprint(w, test.post)
				}
			})
			if err := c.Link(t.Context(), "example.org", "test", "test"); err != nil {
				t.Fatal(err)
			}
			err := c.SendPhoto(t.Context(), "site/example.org", socialtest.File(t, []byte("jpeg")), "text")
			if err != test.want || count != test.count {
				t.Fatalf("err %v, %d requests", err, count)
			}
		})
	}
}

func TestServerErrorAfterPostStaysUnclear(t *testing.T) {
	posts := 0
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(w, author)
			return
		}
		if posts++; posts == 1 {
			fmt.Fprint(w, attachment)
			return
		}
		w.WriteHeader(502)
	})
	if err := c.Link(t.Context(), "example.org", "test", "test"); err != nil {
		t.Fatal(err)
	}
	err := c.SendPhoto(t.Context(), "site/example.org", socialtest.File(t, []byte("jpeg")), "text")
	if err != social.Network || posts != 2 {
		t.Fatalf("got %v after %d posts", err, posts)
	}
}

func TestPlainPermalinks(t *testing.T) {
	var calls []string
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		calls = append(calls, r.URL.Path+q.Get("rest_route"))
		switch q.Get("rest_route") {
		case "":
			w.WriteHeader(404)
		case "/wp/v2/users/me":
			if q.Get("context") != "edit" {
				t.Fatal("missing user context")
			}
			fmt.Fprint(w, author)
		case "/wp/v2/media":
			fmt.Fprint(w, attachment)
		case "/wp/v2/posts":
			fmt.Fprint(w, `{"id":99,"status":"publish"}`)
		default:
			t.Fatal("unexpected route")
		}
	})
	if err := c.Link(t.Context(), "example.org/blog", "author", "pass"); err != nil {
		t.Fatal(err)
	}
	if err := c.SendPhoto(t.Context(), "site/example.org/blog", socialtest.File(t, []byte("jpeg")), "caption"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, "|") != "/blog/wp-json/wp/v2/users/me|/blog//wp/v2/users/me|/blog//wp/v2/media|/blog//wp/v2/posts" {
		t.Fatal("wrong plain routes")
	}
}

func TestReadOnlyAccounts(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ID":11,"URL":"https://example.org","capabilities":{"publish_posts":false,"upload_files":true,"other":"plugin"}}`)
	})
	if c.Link(t.Context(), "example.org", "author", "pass") != social.Rejected {
		t.Fatal("author rights required")
	}
	if linked, err := c.Linked(); linked || err != nil {
		t.Fatal("saved read-only site")
	}
}
