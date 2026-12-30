package unofficial

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/Adrixan/multiposter/gocore/social/socialtest"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func checkJPEG(t *testing.T, r *http.Request, field string, img []byte) {
	t.Helper()
	if r.ParseMultipartForm(1<<20) != nil {
		t.Fatal("multipart")
	}
	f, h, err := r.FormFile(field)
	if err != nil {
		t.Fatal("missing photo")
	}
	defer f.Close()
	raw, e := io.ReadAll(f)
	if e != nil || !bytes.Equal(raw, img) || h.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatal("invalid jpeg part")
	}
}

func TestPinterest(t *testing.T) {
	const other = "https://pinterest-media-upload.s3.us-east-1.amazonaws.com/"
	for _, tc := range []struct {
		name  string
		want  error
		posts int
	}{
		{"success", nil, 1}, {"expired", social.SignedOut, 0}, {"challenge", social.Challenge, 0}, {"upload", social.UploadFailed, 0},
		{"host", social.UploadFailed, 0}, {"fakeHost", social.UploadFailed, 0}, {"region", nil, 1}, {"signature", social.UploadFailed, 0},
		{"slow", nil, 1}, {"failed", social.UploadFailed, 0}, {"refused", social.Rejected, 1}, {"lost", social.Network, 1}, {"malformed", social.Network, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, scenario{service: "pinterest"})
			ctx := context.Background()
			posts, seen, boards, polls := 0, 0, 0, 0
			img, path := photo(t)
			c.rt = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				w := httptest.NewRecorder()
				if r.GetBody != nil || r.URL.Scheme != "https" {
					t.Fatal("unsafe request")
				}
				if address := r.URL.String(); address == bucket || tc.name == "region" && address == other {
					if r.Header.Get("Cookie")+r.Header.Get("Authorization")+r.Header.Get("X-CSRFToken") != "" || tc.name == "host" {
						t.Fatal("credential or host leak")
					}
					checkJPEG(t, r, "file", img)
					if r.FormValue("key") != "ticket" || r.FormValue("size") != "7" || r.Method != "POST" {
						t.Fatal("bucket form")
					}
					seen++
					if tc.name == "upload" {
						w.WriteHeader(403)
					} else {
						w.WriteHeader(204)
					}
					return w.Result(), nil
				}
				if r.URL.Host != "www.pinterest.com" || r.Header.Get("X-CSRFToken") != "csrf" {
					t.Fatal("account routing")
				}
				var body struct{ Options object }
				if json.Unmarshal([]byte(r.FormValue("data")), &body) != nil {
					t.Fatal("options")
				}
				var data string
				switch r.URL.Path {
				case "/resource/UserSettingsResource/get/":
					data = `{"username":"sunrise"}`
				case "/resource/BoardsResource/get/":
					if body.Options["username"] != "sunrise" {
						t.Fatal("profile")
					}
					boards++
					if boards == 1 {
						fmt.Fprint(w, `{"resource_response":{"data":[]},"resource":{"options":{"bookmarks":["page2"]}}}`)
						return w.Result(), nil
					}
					if encode(body.Options["bookmarks"]) != `["page2"]` {
						t.Fatal("pagination")
					}
					data = `[{"name":"Sky","id":"456","owner":{"username":"sunrise"}},{"name":"Old","id":"457","is_archived":true},
						{"name":"Shared","id":"458","owner":{"username":"else"}},{"type":"more"}]`
				case "/resource/ApiResource/create/":
					if tc.name == "expired" {
						w.WriteHeader(401)
						return w.Result(), nil
					}
					if tc.name == "challenge" {
						fmt.Fprint(w, `{"resource_response":{"error":{"message":"captcha_required"}}}`)
						return w.Result(), nil
					}
					host := bucket
					switch tc.name {
					case "host":
						host = "https://example.invalid/"
					case "fakeHost":
						host = "https://pinterest-media-upload.s3.amazonaws.com.example.invalid/"
					case "region":
						host = other
					}
					data = fmt.Sprintf(`{"note":"new","entry":{"upload_id":"999","upload_url":%q,"upload_parameters":{"key":"ticket","size":7,"none":null}}}`, host)
				case "/resource/VIPResource/get/":
					if seen != 1 || encode(body.Options["upload_ids"]) != `["999"]` {
						t.Fatal("upload ID")
					}
					data = `{"999":{"status":"succeeded","signature":"image"}}`
					polls++
					if tc.name == "signature" {
						data = `{"status":"succeeded"}`
					}
					if tc.name == "failed" {
						data = `{"999":{"status":"failed"}}`
					}
					if tc.name == "slow" && polls < 20 {
						data = []string{`{}`, `{"999":{"status":"registered"}}`, `{"999":{"status":"processing","signature":null}}`}[polls%3]
					}
				case "/resource/PinResource/create/":
					posts++
					o := body.Options
					if r.Method != "POST" || seen != 1 || o["description"] != caption || o["image_signature"] != "image" || o["upload_id"] != float64(999) || o["board_id"] != "456" {
						t.Fatal("wrong pin")
					}
					if tc.name == "lost" {
						return nil, context.DeadlineExceeded
					}
					if tc.name == "refused" {
						fmt.Fprint(w, `{"resource_response":{"error":{"message":"A sentence","code":29}}}`)
						return w.Result(), nil
					}
					data = `{"id":"987"}`
					if tc.name == "malformed" {
						data = "{}"
					}
				default:
					t.Fatal("unexpected route")
				}
				fmt.Fprintf(w, `{"resource_response":{"status":"success","data":%s}}`, data)
				return w.Result(), nil
			})
			const session = "_pinterest_sess=sample; csrftoken=csrf"
			choices, err := c.Choices(ctx, session)
			if err != nil || len(choices) != 1 || choices[0] != social.Target("456", "Sky") {
				t.Fatalf("boards %v %v", choices, err)
			}
			boards = 0
			if err := c.Link(ctx, session, "457"); err != social.BadInput {
				t.Fatal("linked a board of someone else")
			}
			boards = 0
			if err := c.Link(ctx, session, "456"); err != nil {
				t.Fatal(err)
			}
			if groups, _ := c.Groups(); len(groups) != 1 || groups[0].Title != "Pinterest · @sunrise · Sky" {
				t.Fatal("label")
			}
			if err := c.SendPhoto(ctx, "pinterest-456", path, caption); !errors.Is(err, tc.want) || posts != tc.posts {
				t.Fatalf("%v posts=%d", err, posts)
			} else if want, ok := map[string]string{"upload": "storage 403", "signature": "processing succeeded", "failed": "processing failed",
				"host": "upload no_ticket", "refused": "publish 200 29"}[tc.name]; ok && social.Detail(err.Error()) != want {
				t.Fatalf("detail %v", err)
			}
		})
	}
}

func TestPinterestNeedsABoardAndASession(t *testing.T) {
	for _, tc := range []struct {
		user string
		want error
	}{{`{"username":"sunrise"}`, social.NoDestination}, {`{}`, social.BadLogin}} {
		c := newTestClient(t, scenario{service: "pinterest"})
		c.rt = socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
			data := "[]"
			if r.URL.Path == "/resource/UserSettingsResource/get/" {
				data = tc.user
			}
			fmt.Fprintf(w, `{"resource_response":{"status":"success","data":%s}}`, data)
		})
		if _, err := c.Choices(t.Context(), "_pinterest_sess=sample; csrftoken=csrf"); err != tc.want {
			t.Fatalf("got %v, want %v", err, tc.want)
		}
	}
}
