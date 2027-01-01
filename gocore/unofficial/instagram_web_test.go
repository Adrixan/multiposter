package unofficial

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/Adrixan/multiposter/gocore/social/socialtest"
)

const (
	testInstagramDTSG = "NAc1234567890abcdefghijklmno:1700000000:1700000001"
	testInstagramRev  = "1053591692"
	testInstagramHTML = `<!DOCTYPE html><html><head><script>` +
		`{"DTSGInitialData",[],{"token":"short_token"}}` +
		`"CurrentUserInitialData",[],{"USER_ID":"123"}` +
		`{"fb_dtsg":"` + testInstagramDTSG + `","server_revision":` + testInstagramRev + `}` +
		`</script></head><body></body></html>`
)

func TestInstagramWebProtocolEnforcement(t *testing.T) {
	img, path := photo(t)
	c := newTestClient(t, instagram)
	var sawPage, sawUpload, sawPublish bool
	var uploadID string
	rotatedCSRF := "rotated_csrf"
	claim := "hmac.AR0testclaim"

	c.rt = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		w := httptest.NewRecorder()
		switch {
		case r.URL.Host == "i.instagram.com" && r.URL.Path == instagram.identifyPath:
			fmt.Fprint(w, instagram.identity)
		case r.URL.Host == "www.instagram.com" && r.URL.Path == "/" && r.Method == "GET":
			sawPage = true
			if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
				w.WriteHeader(400)
				return w.Result(), nil
			}
			if r.Header.Get("Sec-Fetch-Mode") != "navigate" || r.Header.Get("Sec-Fetch-Dest") != "document" {
				w.WriteHeader(400)
				return w.Result(), nil
			}
			w.Header().Set("x-ig-set-www-claim", claim)
			http.SetCookie(w, &http.Cookie{Name: "csrftoken", Value: rotatedCSRF, Path: "/"})
			fmt.Fprint(w, testInstagramHTML)
		case r.URL.Host == "i.instagram.com" && strings.HasPrefix(r.URL.Path, "/rupload_igphoto/"):
			sawUpload = true
			if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
				w.WriteHeader(400)
				return w.Result(), nil
			}
			if r.Header.Get("Sec-Fetch-Site") != "same-site" || r.Header.Get("Sec-Fetch-Mode") != "cors" || r.Header.Get("Sec-Fetch-Dest") != "empty" {
				w.WriteHeader(400)
				return w.Result(), nil
			}
			if r.Header.Get("Content-Type") != "image/jpeg" || r.Header.Get("X-Entity-Type") != "image/jpeg" {
				w.WriteHeader(400)
				return w.Result(), nil
			}
			if r.Header.Get("X-CSRFToken") != "" {
				w.WriteHeader(400)
				return w.Result(), nil
			}
			if r.Header.Get("X-Instagram-AJAX") != testInstagramRev || r.Header.Get("X-IG-Max-Touch-Points") != "0" || r.Header.Get("X-Web-Session-ID") == "" {
				w.WriteHeader(400)
				return w.Result(), nil
			}
			if c, err := r.Cookie("csrftoken"); err != nil || c.Value != rotatedCSRF {
				w.WriteHeader(403)
				return w.Result(), nil
			}
			var params map[string]any
			if json.Unmarshal([]byte(r.Header.Get("X-Instagram-Rupload-Params")), &params) != nil {
				w.WriteHeader(400)
				return w.Result(), nil
			}
			if params["provenance_metadata"] != `{"origin":["EXTERNAL"]}` {
				w.WriteHeader(400)
				return w.Result(), nil
			}
			uploadID, _ = params["upload_id"].(string)
			raw, _ := io.ReadAll(r.Body)
			if !bytes.Equal(raw, img) || uploadID == "" {
				w.WriteHeader(400)
				return w.Result(), nil
			}
			fmt.Fprintf(w, `{"status":"ok","upload_id":%q}`, uploadID)
		case r.URL.Host == "www.instagram.com" && r.URL.Path == "/api/v1/media/configure/":
			sawPublish = true
			// Matches documented Instagram web behavior: missing Sec-Fetch-* answers 200 HTML instead of JSON.
			if r.Header.Get("Sec-Fetch-Site") != "same-origin" || r.Header.Get("Sec-Fetch-Mode") != "cors" || r.Header.Get("Sec-Fetch-Dest") != "empty" {
				fmt.Fprint(w, `<!DOCTYPE html><html><script src="/challenge.js"></script></html>`)
				return w.Result(), nil
			}
			if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
				fmt.Fprint(w, `<!DOCTYPE html><html><body>unsupported</body></html>`)
				return w.Result(), nil
			}
			if r.Header.Get("X-CSRFToken") != rotatedCSRF {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"status":"fail","message":"csrf_error"}`)
				return w.Result(), nil
			}
			if cookie, err := r.Cookie("csrftoken"); err != nil || cookie.Value != rotatedCSRF {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"status":"fail","message":"csrf_cookie"}`)
				return w.Result(), nil
			}
			if r.Header.Get("X-Instagram-AJAX") != testInstagramRev || r.Header.Get("X-IG-WWW-Claim") != claim || r.Header.Get("X-Web-Session-ID") == "" || r.Header.Get("X-IG-Max-Touch-Points") != "0" {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"status":"fail","message":"missing_headers"}`)
				return w.Result(), nil
			}
			if r.FormValue("fb_dtsg") != testInstagramDTSG || r.FormValue("jazoest") != checksum(testInstagramDTSG) {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"status":"fail","message":"invalid_dtsg"}`)
				return w.Result(), nil
			}
			if r.FormValue("upload_id") != uploadID || r.FormValue("caption") != caption {
				w.WriteHeader(400)
				return w.Result(), nil
			}
			// Meta web responses may include the XSSI prefix.
			fmt.Fprint(w, "for (;;);"+instagram.success)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
		return w.Result(), nil
	})

	ctx := context.Background()
	if err := c.Link(ctx, metaSession+"; mid=visit; ig_did=device; datr=browser", alone); err != nil {
		t.Fatal(err)
	}
	if err := c.SendPhoto(ctx, "instagram-123", path, caption); err != nil {
		t.Fatalf("expected publish to succeed, got %v (detail=%q)", err, social.Detail(err.Error()))
	}
	if !sawPage || !sawUpload || !sawPublish {
		t.Fatalf("missing stage: page=%v upload=%v publish=%v", sawPage, sawUpload, sawPublish)
	}
	// Rotated csrftoken must persist for the next post.
	all, err := c.load()
	if err != nil || all["instagram-123"].CSRF != rotatedCSRF {
		t.Fatalf("rotated csrf not persisted: %+v %v", all["instagram-123"], err)
	}
}

func TestInstagramBootstrapStopsBeforeUpload(t *testing.T) {
	_, path := photo(t)
	for _, tc := range []struct {
		name     string
		status   int
		location string
		body     string
		want     error
		detail   string
		page     string
	}{
		{"challenge_redirect", 302, "/challenge/private/", "", social.Challenge, "prepare 302", instagramSite + "/challenge/private/"},
		{"login_redirect", 302, "/accounts/login/", "", social.SignedOut, "prepare 302", ""},
		{"logged_out_html", 200, "", `<html class="not-logged-in"></html>`, social.SignedOut, "prepare 200 logged_out", ""},
		{"user_zero_html", 200, "", `"CurrentUserInitialData",[],{"USER_ID":"0"}`, social.SignedOut, "prepare 200 logged_out", ""},
		{"missing_dtsg", 200, "", `<html><body>no tokens here</body></html>`, social.UploadFailed, "prepare 200 no_token", instagramSite + "/"},
		{"rate_limited", 429, "", "", social.RateLimited, "prepare 429", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, instagram)
			uploads := 0
			c.rt = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				switch r.URL.Path {
				case instagram.identifyPath:
					fmt.Fprint(w, instagram.identity)
				case "/":
					if tc.location != "" {
						w.Header().Set("Location", tc.location)
					}
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.body)
				default:
					uploads++
					t.Fatalf("unexpected request after failed bootstrap: %s", r.URL.Path)
				}
				return w.Result(), nil
			})
			ctx := context.Background()
			if err := c.Link(ctx, metaSession, alone); err != nil {
				t.Fatal(err)
			}
			err := c.SendPhoto(ctx, "instagram-123", path, caption)
			if !errors.Is(err, tc.want) || uploads != 0 {
				t.Fatalf("got err=%v uploads=%d, want %v", err, uploads, tc.want)
			}
			if social.Detail(err.Error()) != tc.detail {
				t.Fatalf("detail=%q want %q", social.Detail(err.Error()), tc.detail)
			}
			if c.VerificationPage() != tc.page {
				t.Fatalf("verification=%q want %q", c.VerificationPage(), tc.page)
			}
		})
	}
}
