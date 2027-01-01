package unofficial

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/Adrixan/multiposter/gocore/social/socialtest"
)

const caption = "Guten Morgen! ☀\n& +"
const metaSession = "sessionid=123%3Asample; csrftoken=csrf"

type scenario struct {
	service, session, choice, key       string
	identifyPath, uploadPath, finalPath string
	identity, success                   string
	limit                               int
}

var instagram = scenario{
	"instagram", metaSession, "456", "instagram-123-fb-456",
	"/api/v1/accounts/current_user/", "/rupload_igphoto/", "/api/v1/media/configure/",
	`{"status":"ok","user":{"pk":123,"username":"sunrise"}}`, `{"status":"ok","media":{"id":"99_123","media_type":1}}`, 2200,
}

func newTestClient(t *testing.T, s scenario) *Client {
	t.Helper()
	c, err := New(filepath.Join(t.TempDir(), "private", "account.json"), s.service)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func photo(t *testing.T) ([]byte, string) {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 24, 30)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes(), socialtest.File(t, b.Bytes())
}

func TestInstagram(t *testing.T) { exercise(t, instagram) }
func TestThreads(t *testing.T) {
	s := scenario{"threads", metaSession, "", "threads-123", "", "/rupload_igphoto/", "/api/v1/media/configure_text_post_app_feed/", "", instagram.success, 500}
	c := newTestClient(t, s)
	for _, session := range []string{"sessionid=sample; csrftoken=csrf", "sessionid=123; csrftoken=csrf", "sessionid=0%3Aa; csrftoken=csrf"} {
		if err := c.Link(context.Background(), session, ""); err != social.BadInput {
			t.Fatal("session without an account")
		}
	}
	if err := c.Link(context.Background(), s.session, "456"); err != social.BadInput {
		t.Fatal("unknown choice")
	}
	if choices, err := c.Choices(context.Background(), s.session); err != nil || len(choices) != 0 {
		t.Fatal("needless choice")
	}
	for _, session := range []string{metaSession, strings.Replace(metaSession, "123", "456", 1)} {
		if err := c.Link(context.Background(), session, ""); err != nil {
			t.Fatal(err)
		}
	}
	if groups, err := c.Groups(); err != nil || groups[0].Title != "Threads" || groups[1].Title != "Threads · 456" {
		t.Fatal("accounts look the same")
	}
	exercise(t, s)
}
func TestInstagramAlone(t *testing.T) {
	s := instagram
	s.choice = alone
	s.key = "instagram-123"
	exercise(t, s)
}
func init() { settle, pinPause = 0, 0 }

func exercise(t *testing.T, s scenario) {
	t.Helper()

	for _, tc := range []struct {
		name  string
		want  error
		posts int
	}{
		{"success", nil, 1}, {"expired", social.SignedOut, 0}, {"challenge", social.Challenge, 0},
		{"conflicting", social.UploadFailed, 0}, {"checkpoint", social.Challenge, 1}, {"factor", social.Challenge, 0},
		{"upload", social.UploadFailed, 0}, {"missing", social.UploadFailed, 0}, {"redirect", social.UploadFailed, 0},
		{"refused", social.Rejected, 1}, {"outage", social.Network, 1}, {"lost", social.Network, 1}, {"malformed", social.Network, 1}, {"limit", social.CaptionTooLong, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			img, path := photo(t)
			c := newTestClient(t, s)
			posts := 0
			uploads := 0
			var uploadID string
			c.rt = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				if r.URL.Scheme != "https" || r.GetBody != nil {
					t.Fatal("unsafe request")
				}
				w := httptest.NewRecorder()
				path := r.URL.Path
				host := "i.instagram.com"
				if path == s.finalPath || path == "/" {
					host = "www.instagram.com"
				}
				if s.service == "threads" {
					host = "www.threads.com"
				}
				if strings.Contains(s.session, "; mid=") {
					for k, v := range map[string]string{"mid": "visit", "ig_did": "device", "datr": "browser"} {
						if !strings.Contains(s.session, k+"=") {
							continue
						}
						cookie, e := r.Cookie(k)
						if e != nil || cookie.Value != v {
							t.Fatal("missing Instagram device cookie")
						}
					}
				}
				if path != s.identifyPath && path != "/" {
					app := map[string]string{"threads": "238260118697367", "instagram": "936619743392459"}[s.service]
					if r.Header.Get("X-IG-App-ID") != app || r.Header.Get("Origin") != "https://www."+s.service+".com" {
						t.Fatal("not the web client")
					}
					uid, e := r.Cookie("ds_user_id")
					if e != nil || uid.Value != "123" || r.Header.Get("Authorization") != "" {
						t.Fatal("web identity")
					}
				}
				wantCSRF := !(s.service == "instagram" && (path == "/" || strings.HasPrefix(path, s.uploadPath)))
				if r.URL.Host != host || wantCSRF && r.Header.Get("X-CSRFToken") != "csrf" {
					t.Fatal("session routing")
				}
				switch {
				case s.service == "instagram" && path == "/":
					fmt.Fprint(w, testInstagramHTML)
				case path == s.identifyPath:
					fmt.Fprint(w, s.identity)
				case strings.HasPrefix(path, s.uploadPath):
					uploads++
					switch tc.name {
					case "factor":
						fmt.Fprint(w, `{"two_factor_required":true}`)
					case "expired":
						w.WriteHeader(401)
					case "challenge":
						w.WriteHeader(403)
						fmt.Fprint(w, `{"message":"challenge_required"}`)
					case "upload":
						w.WriteHeader(500)
					case "missing":
						fmt.Fprint(w, `{"status":"ok"}`)
					case "redirect":
						w.Header().Set("Location", "https://elsewhere.invalid/")
						w.WriteHeader(307)
					default:
						var params map[string]any
						if json.Unmarshal([]byte(r.Header.Get("X-Instagram-Rupload-Params")), &params) != nil {
							t.Fatal("params")
						}
						if s.service == "threads" && (params["is_threads"] != "1" || params["upload_media_width"] != float64(24)) {
							t.Fatal("threads params")
						}
						uploadID, _ = params["upload_id"].(string)
						raw, e := io.ReadAll(r.Body)
						if e != nil || !bytes.Equal(raw, img) || uploadID == "" || r.Header.Get("X-Entity-Type") != "image/jpeg" || r.Header.Get("X-Entity-Name") != "fb_uploader_"+uploadID {
							t.Fatal("photo")
						}
						if tc.name == "conflicting" {
							fmt.Fprintf(w, `{"status":"ok","upload_id":%q,"error":"image_rejected"}`, uploadID)
						} else {
							fmt.Fprintf(w, `{"status":"ok","upload_id":%q}`, uploadID)
						}
					}
				case path == s.finalPath:
					posts++
					if r.Method != "POST" || uploads != 1 || uploadID == "" {
						t.Fatal("publish without upload")
					}
					verifyPost(t, r, s, uploadID)
					if tc.name == "lost" {
						return nil, context.DeadlineExceeded
					}
					switch tc.name {
					case "checkpoint":
						w.WriteHeader(400)
						fmt.Fprint(w, `{"status":"fail","message":"challenge_required","checkpoint_url":"/challenge/private"}`)
					case "malformed":
						fmt.Fprint(w, "{}")
					case "refused":
						w.WriteHeader(400)
						fmt.Fprint(w, `{"message":"feedback_required","status":"fail"}`)
					case "outage":
						w.WriteHeader(502)
					default:
						fmt.Fprint(w, s.success)
					}
				default:
					t.Fatalf("unexpected route %s", path)
				}
				return w.Result(), nil
			})
			ctx := context.Background()
			if err := c.Link(ctx, s.session, s.choice); err != nil {
				t.Fatal(err)
			}
			groups, err := c.Groups()
			if err != nil || len(groups) != 1 || groups[0].ID != s.key || strings.Contains(encode(groups), "csrf") {
				t.Fatal("destination")
			}
			text := caption
			if tc.name == "limit" {
				text = strings.Repeat("a", s.limit+1)
			}
			if err = c.SendPhoto(ctx, s.key, path, text); !errors.Is(err, tc.want) || posts != tc.posts || uploads > 1 {
				t.Fatalf("err %v, posts %d uploads %d", err, posts, uploads)
			}
			details := map[string]string{"checkpoint": "publish 400 challenge_required", "refused": "publish 400 feedback_required", "outage": "publish 502", "lost": "publish no_answer",
				"malformed": "publish no_post", "upload": "upload 500", "expired": "upload 401", "missing": "upload no_id"}
			if want, ok := details[tc.name]; ok && social.Detail(err.Error()) != want {
				t.Fatalf("detail %q, want %q", err, want)
			}
			if err = c.Remove(s.key); err != nil {
				t.Fatal(err)
			}
			if err = c.SendPhoto(ctx, s.key, path, text); err != social.SignedOut {
				t.Fatal("stale list entry")
			}
		})
	}
}

func verifyPost(t *testing.T, r *http.Request, s scenario, id string) {
	t.Helper()
	if s.service == "threads" {
		if r.FormValue("caption") != caption || r.FormValue("upload_id") != id || r.FormValue("is_threads") != "1" || r.FormValue("text_post_app_info") == "" {
			t.Fatal("wrong Threads post")
		}
		return
	}
	if r.FormValue("caption") != caption || r.FormValue("upload_id") != id || r.FormValue("media_share_flow") != "creation_flow" || r.FormValue("fb_dtsg") != testInstagramDTSG || r.FormValue("jazoest") != checksum(testInstagramDTSG) {
		t.Fatal("wrong caption or image")
	}
	p := r.PostForm
	if s.choice == alone {
		if p.Has("share_to_facebook") || p.Has("share_to_fb_destination_id") {
			t.Fatal("unexpected co-post")
		}
		return
	}
	if p.Get("share_to_fb_destination_id") != "456" || p.Get("share_to_fb_destination_type") != "USER" || p.Get("share_to_facebook") != "1" {
		t.Fatal("co-post missing")
	}
}

func TestInstagramWebSession(t *testing.T) {
	// The sign-in page can supply device cookies. Losing them makes the next request look like a different visit.
	s := instagram
	s.session += "; mid=visit; ig_did=device; datr=browser"
	s.choice, s.key = alone, "instagram-123"
	exercise(t, s)
}

func TestInstagramDeviceCookiesAreScoped(t *testing.T) {
	for _, service := range []string{"instagram", "threads", "x", "pinterest"} {
		c := newTestClient(t, scenario{service: service})
		for _, name := range []string{"mid", "ig_did", "datr"} {
			s := metaSession + "; " + name + "=one"
			if service == "x" {
				s = "auth_token=fake; ct0=csrf; " + name + "=one"
			} else if service == "pinterest" {
				s = "_pinterest_sess=fake; csrftoken=csrf; " + name + "=one"
			}
			if _, err := c.parse(s); (err == nil) != (service == "instagram") {
				t.Fatal("wrong cookie scope", service, name)
			}
			if _, err := c.parse(s + "; " + name + "=two"); err != social.BadInput {
				t.Fatal("duplicate device cookie")
			}
		}
	}
}

func TestExplicitConsentAndSessionIsolation(t *testing.T) {
	c := newTestClient(t, instagram)
	calls := 0
	c.rt = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, instagram.identity)
	})
	ctx := context.Background()
	for _, s := range []string{"", metaSession + "; other=value", metaSession + "; csrftoken=dup", metaSession + "\r\nX: bad"} {
		if err := c.Link(ctx, s, ""); err != social.BadInput {
			t.Fatal("accepted invalid session")
		}
	}
	if calls != 0 {
		t.Fatal("invalid input reached service")
	}
	if err := c.Link(ctx, metaSession, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Link(ctx, metaSession, "456"); err != social.DestinationConflict {
		t.Fatal("changed list audience")
	}
	groups, _ := c.Groups()
	if len(groups) != 1 || groups[0].ID != "instagram-123" {
		t.Fatal("changed previous target")
	}
	if err := c.Link(ctx, strings.Replace(metaSession, "123", "999", 1), ""); err != social.BadLogin {
		t.Fatal("wrong account")
	}
}

func TestFacebookIsOfferedOnlyWhenInstagramSharesThere(t *testing.T) {
	const services = `{"data":{"1$fx_service_cache(x:$x)":{"services":[{"identity_mapping":[{"destination_identities":[%s]}]}]}}}`
	for _, tc := range []struct {
		name, reply string
		status      int
		want        string
		err         error
	}{
		{"profile", fmt.Sprintf(services, `{"identity_id":"77","identity_type":"USER","surface_to_xpost_eligibilities":[{"surface":"FEED","is_eligible":true}]}`), 200, "77", nil},
		{"number", fmt.Sprintf(services, `{"obfuscated_identity_id":78,"identity_type":"USER"}`), 200, "78", nil},
		{"page", fmt.Sprintf(services, `{"identity_id":"77","identity_type":"PAGE"}`), 200, "", nil},
		{"refused", fmt.Sprintf(services, `{"identity_id":"77","identity_type":"USER","surface_to_xpost_eligibilities":[{"surface":"FEED","is_eligible":false}]}`), 200, "", nil},
		{"unlinked", `{"data":{"fx_service_cache":{"services":[]}}}`, 200, "", nil},
		{"unknown", `{"data":{"other":[]}}`, 200, "", nil},
		{"unsupported", ``, 500, "", nil},
		{"challenge", `{"message":"challenge_required"}`, 400, "", social.Challenge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, instagram)
			c.rt = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Host != "i.instagram.com" {
					t.Fatal("host")
				}
				if r.URL.Path == instagram.identifyPath {
					fmt.Fprint(w, instagram.identity)
					return
				}
				if r.URL.Path != "/graphql_www" || r.Method != "POST" || r.FormValue("client_doc_id") == "" || !strings.Contains(r.FormValue("variables"), "CROSS_POSTING_SETTING") {
					t.Fatal("query")
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.reply)
			})
			choices, err := c.Choices(t.Context(), metaSession)
			if err != tc.err {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(choices) != 0 {
					t.Fatal("offered an unusable destination")
				}
				return
			}
			if len(choices) != 2 || choices[0].ID != alone || choices[1].ID != tc.want || choices[1].Title != "Instagram · @sunrise + Facebook" {
				t.Fatalf("%v", choices)
			}
			if linked, err := c.Linked(); linked || err != nil {
				t.Fatal("saved before the choice")
			}
		})
	}
}
