package unofficial

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/Adrixan/multiposter/gocore/social/socialtest"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestX(t *testing.T) {
	for _, tc := range []struct {
		name  string
		want  error
		posts int
	}{
		{"success", nil, 1}, {"expired", social.SignedOut, 0}, {"challenge", social.Challenge, 0}, {"upload", social.UploadFailed, 0},
		{"append", social.UploadFailed, 0}, {"missing", social.UploadFailed, 0}, {"lost", social.Network, 1}, {"noPhoto", social.Network, 1}, {"blocked", social.Challenge, 1},
		{"unsigned", social.Rejected, 1}, {"limit", social.Network, 1},
		{"current", nil, 1}, {"wrapped", nil, 1}, {"mediaKey", nil, 1}, {"regular", nil, 1},
		{"conflict", social.Network, 1}, {"wrong", social.Network, 1}, {"video", social.Network, 1},
		{"empty", social.Network, 1}, {"quoted", social.Network, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, scenario{service: "x"})
			ctx := context.Background()
			posts, seen := 0, 0
			img, path := photo(t)
			c.rt = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				w := httptest.NewRecorder()
				if r.GetBody != nil || r.URL.Scheme != "https" || r.Header.Get("Authorization") != "Bearer "+xWebClient || r.Header.Get("X-Csrf-Token") != "csrf" {
					t.Fatal("request boundary")
				}
				if _, err := r.Cookie("bearer"); err == nil {
					t.Fatal("unexpected cookie")
				}
				switch r.URL.Host + r.URL.Path {
				case "x.com/i/api/1.1/account/verify_credentials.json":
					fmt.Fprint(w, `{"id_str":"482","screen_name":"sunrise"}`)
				case "upload.twitter.com/i/media/upload.json":
					if r.Method != "POST" {
						t.Fatal("upload must use POST")
					}
					switch r.FormValue("command") {
					case "INIT":
						if tc.name == "expired" {
							w.WriteHeader(401)
							break
						}
						if tc.name == "challenge" {
							fmt.Fprint(w, `{"errors":[{"code":326}]}`)
							break
						}
						if seen != 0 || r.FormValue("media_type") != "image/jpeg" {
							t.Fatal("INIT")
						}
						seen++
						fmt.Fprint(w, `{"media_id_string":"999"}`)
					case "APPEND":
						if seen != 1 || r.FormValue("media_id") != "999" {
							t.Fatal("APPEND")
						}
						checkJPEG(t, r, "media", img)
						seen++
						if tc.name == "append" {
							w.WriteHeader(500)
						} else {
							w.WriteHeader(204)
						}
					case "FINALIZE":
						if seen != 2 || r.FormValue("media_id") != "999" {
							t.Fatal("FINALIZE")
						}
						seen++
						switch tc.name {
						case "upload":
							fmt.Fprint(w, `{"media_id_string":"999","processing_info":{"state":"failed"}}`)
						case "missing":
							fmt.Fprint(w, `{}`)
						default:
							fmt.Fprint(w, `{"media_id_string":"999"}`)
						}
					default:
						t.Fatal("unknown command")
					}
				case "x.com" + createPath:
					posts++
					var payload struct {
						Variables object
						QueryID   string
					}
					if r.Method != "POST" || seen != 3 || json.NewDecoder(r.Body).Decode(&payload) != nil || payload.QueryID != createID || payload.Variables["tweet_text"] != caption || encode(payload.Variables["media"]) != `{"media_entities":[{"media_id":"999"}],"possibly_sensitive":false}` {
						t.Fatal("wrong post")
					}
					switch tc.name {
					case "lost":
						return nil, context.DeadlineExceeded
					case "blocked":
						fmt.Fprint(w, `{"errors":[{"extensions":{"code":"226"}}]}`)
					case "unsigned":
						w.WriteHeader(404)
					case "limit":
						fmt.Fprint(w, `{"errors":[{"message":"Sentence with a name","code":344}],"data":{}}`)
					case "current", "wrapped", "mediaKey", "regular", "conflict", "wrong", "video", "empty", "quoted":
						media := object{"type": "photo", "id_str": "999"}
						tweet := object{"rest_id": "42", "media_entities2": []object{media}}
						switch tc.name {
						case "wrapped":
							tweet = object{"__typename": "TweetWithVisibilityResults", "tweet": tweet}
						case "mediaKey":
							delete(media, "id_str")
							media["media_key"] = "3_999"
						case "regular":
							tweet = object{"rest_id": "42", "legacy": object{"entities": object{"media": []object{media}}}}
						case "conflict":
							tweet["legacy"] = object{"extended_entities": object{"media": []object{{"type": "photo", "id_str": "555"}}}}
						case "wrong":
							media["id_str"] = "998"
						case "video":
							media["type"] = "video"
						case "empty":
							tweet = object{}
						case "quoted":
							tweet = object{"rest_id": "44", "quoted_tweet_results": object{"result": tweet}}
						}
						fmt.Fprint(w, encode(object{"data": object{"create_tweet": object{"tweet_results": object{"result": tweet}}}}))
					case "noPhoto":
						fmt.Fprint(w, `{"data":{"create_tweet":{"tweet_results":{"result":{"rest_id":"42"}}}}}`)
					default:
						fmt.Fprint(w, `{"data":{"create_tweet":{"tweet_results":{"result":{"rest_id":"42","legacy":{"extended_entities":{"media":[{"id_str":"999","type":"photo"}]}}}}}}}`)
					}
				default:
					t.Fatal("unexpected route or fallback")
				}
				return w.Result(), nil
			})
			if err := c.Link(ctx, "auth_token=fake; ct0=csrf", ""); err != nil {
				t.Fatal(err)
			}
			if err := c.SendPhoto(ctx, "x-482", path, strings.Repeat("日", 141)); err != social.CaptionTooLong {
				t.Fatal("X weights")
			}
			if err := c.SendPhoto(ctx, "x-482", path, caption); !errors.Is(err, tc.want) || posts != tc.posts {
				t.Fatalf("%v posts=%d", err, posts)
			} else if want, ok := map[string]string{"unsigned": "publish 404", "limit": "publish 200 344", "blocked": "publish 200 226",
				"conflict": "publish photo_mismatch", "wrong": "publish photo_mismatch", "video": "publish photo_mismatch",
				"noPhoto": "publish no_photo", "quoted": "publish no_photo", "empty": "publish no_post"}[tc.name]; ok && social.Detail(err.Error()) != want {
				t.Fatalf("detail %v", err)
			}
		})
	}
	if xLength("Ä🙂 https://example.invalid/") != 27 {
		t.Fatal("URL weight")
	}
}
