package wordpress

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/Adrixan/multiposter/gocore/social"
)

const approved = redirect + "?site_url=https%3A%2F%2Fexample.org&user_login=author&password=ab12+cd34"

func methods(host string) string {
	return fmt.Sprintf(`{"authentication":{"application-passwords":{"endpoints":{"authorization":"https://%s/wp-admin/authorize-application.php"}}}}`, host)
}

func TestSignInOnTheBlogsOwnPage(t *testing.T) {
	for _, tc := range []struct{ name, input, host, id string }{
		{"pretty", "https://example.org/", "example.org", "site/example.org"},
		{"plain", "example.org", "example.org", "site/example.org"},
		{"www", "example.org", "www.example.org", "site/www.example.org"},
		{"bare", "www.example.org/blog", "example.org", "site/example.org/blog"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := client(t, func(w http.ResponseWriter, r *http.Request) {
				user, password, secret := r.BasicAuth()
				if r.URL.Host != tc.host {
					if secret {
						t.Fatal("password sent to the wrong name")
					}
					w.WriteHeader(301)
					return
				}
				if tc.name == "plain" && r.URL.Query().Get("rest_route") == "" {
					w.WriteHeader(404)
					return
				}
				if !secret {
					if r.URL.Query().Get("_fields") != "authentication" {
						t.Fatal("route")
					}
					fmt.Fprint(w, methods(tc.host))
					return
				}
				if user != "author" || password != "ab12cd34" {
					t.Fatal("credentials")
				}
				fmt.Fprint(w, author)
			})
			page, err := c.BeginSignIn(t.Context(), tc.input)
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(page)
			q := u.Query()
			if err != nil || u.Scheme != "https" || u.Host != tc.host || q.Get("app_name") != "Multiposter" || len(q.Get("app_id")) != 36 || q.Get("success_url") != redirect {
				t.Fatal("approval page")
			}
			if linked, _ := c.Linked(); linked {
				t.Fatal("linked before the approval")
			}
			if err := c.FinishSignIn(t.Context(), tc.input, approved); err != nil {
				t.Fatal(err)
			}
			if groups, err := c.Groups(); err != nil || len(groups) != 1 || groups[0].ID != tc.id {
				t.Fatal("wrong blog")
			}
		})
	}
}

func TestBlogsWithoutAUsableSignIn(t *testing.T) {
	for _, reply := range []string{"", "[]", "<html>", `{"authentication":[]}`, `{"authentication":{}}`,
		`{"authentication":{"application-passwords":{"endpoints":{"authorization":"http://example.org/wp-admin/"}}}}`,
		`{"authentication":{"application-passwords":{"endpoints":{"authorization":"javascript:alert(1)"}}}}`, methods("user@example.org")} {
		c := client(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, reply) })
		if _, err := c.BeginSignIn(t.Context(), "example.org"); err != social.ServerUnsupported {
			t.Errorf("%q: %v", reply, err)
		}
	}
	c := client(t, func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected request") })
	if _, err := c.BeginSignIn(t.Context(), "http://example.org"); err != social.BadInput {
		t.Fatal("insecure blog")
	}
	for _, result := range []string{"", redirect, redirect + "?user_login=author", redirect + "?password=x", "https://example.org/?user_login=a&password=b"} {
		if c.FinishSignIn(t.Context(), "example.org", result) != social.CodeInvalid {
			t.Errorf("accepted %q", result)
		}
	}
}
