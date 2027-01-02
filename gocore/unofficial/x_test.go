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
					if r.Method != "POST" || seen != 3 || json.NewDecoder(r.Body).Decode(&payload) != nil || payload.QueryID != createID || payload.Variables["tweet_text"] != caption || encode(payload.Variables["media"]) != `{"media_entities":[{"media_id":"999","tagged_users":[]}],"possibly_sensitive":false}` {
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

func TestXWebProtocol(t *testing.T) {
	c := newTestClient(t, scenario{service: "x"})
	ctx := context.Background()
	img, path := photo(t)
	var seenUUID string
	posts := 0
	c.rt = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		w := httptest.NewRecorder()
		if r.Header.Get("X-Client-Transaction-Id") != "" {
			t.Fatal("must not imitate X transaction signature")
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
			if r.URL.Path == createPath {
				posts++
				fmt.Fprint(w, `{"data":{"create_tweet":{"tweet_results":{}}}}`)
				return w.Result(), nil
			}
			t.Fatalf("expected browser UA on %s, got %q", r.URL.Path, r.Header.Get("User-Agent"))
		}
		if r.Header.Get("Accept") != "*/*" || r.Header.Get("Accept-Language") == "" ||
			r.Header.Get("X-Twitter-Client-Language") != "en" ||
			r.Header.Get("X-Twitter-Active-User") != "yes" ||
			r.Header.Get("X-Twitter-Auth-Type") != "OAuth2Session" {
			t.Fatalf("missing web headers on %s: %v", r.URL.Path, r.Header)
		}
		uuid := r.Header.Get("X-Client-UUID")
		if uuid == "" || r.Header.Get("X-Twitter-Client-DeviceID") != uuid {
			t.Fatalf("missing client/device UUID headers on %s", r.URL.Path)
		}
		if seenUUID == "" {
			seenUUID = uuid
		} else if uuid != seenUUID {
			t.Fatal("device UUID changed across requests")
		}
		if r.Header.Get("Sec-Fetch-Mode") != "cors" || r.Header.Get("Sec-Fetch-Dest") != "empty" {
			t.Fatalf("missing Sec-Fetch headers on %s", r.URL.Path)
		}
		switch r.URL.Host + r.URL.Path {
		case "x.com/i/api/1.1/account/verify_credentials.json":
			if r.Header.Get("Sec-Fetch-Site") != "same-origin" || r.Header.Get("Referer") != "https://x.com/" {
				t.Fatalf("bad verify headers: %v", r.Header)
			}
			if r.Header.Get("X-Twitter-Client-User-ID") != "" {
				t.Fatal("user ID must be absent before link")
			}
			fmt.Fprint(w, `{"id_str":"482","screen_name":"sunrise"}`)
		case "upload.twitter.com/i/media/upload.json":
			if r.Header.Get("Sec-Fetch-Site") != "cross-site" || r.Header.Get("Referer") != "https://x.com/" ||
				r.Header.Get("X-Twitter-Client-User-ID") != "482" {
				t.Fatalf("bad upload headers: %v", r.Header)
			}
			switch r.FormValue("command") {
			case "INIT":
				wantCSRF := "csrf"
				if posts == 1 {
					wantCSRF = "rotated_csrf"
				}
				if cookie, err := r.Cookie("ct0"); err != nil || cookie.Value != wantCSRF || r.Header.Get("X-Csrf-Token") != wantCSRF {
					t.Fatalf("INIT csrf got header=%q, want %q", r.Header.Get("X-Csrf-Token"), wantCSRF)
				}
				if posts == 0 {
					w.Header().Add("Set-Cookie", "ct0=rotated_csrf; Path=/; Secure")
				}
				fmt.Fprint(w, `{"media_id_string":"999"}`)
			case "APPEND":
				if cookie, err := r.Cookie("ct0"); err != nil || cookie.Value != "rotated_csrf" || r.Header.Get("X-Csrf-Token") != "rotated_csrf" {
					t.Fatalf("APPEND did not adopt rotated ct0: %q", r.Header.Get("X-Csrf-Token"))
				}
				checkJPEG(t, r, "media", img)
				w.WriteHeader(204)
			case "FINALIZE":
				if cookie, err := r.Cookie("ct0"); err != nil || cookie.Value != "rotated_csrf" || r.Header.Get("X-Csrf-Token") != "rotated_csrf" {
					t.Fatalf("FINALIZE did not adopt rotated ct0: %q", r.Header.Get("X-Csrf-Token"))
				}
				fmt.Fprint(w, `{"media_id_string":"999"}`)
			default:
				t.Fatal("unknown upload command")
			}
		case "x.com" + createPath:
			posts++
			if r.Header.Get("Sec-Fetch-Site") != "same-origin" || r.Header.Get("Referer") != "https://x.com/compose/post" ||
				r.Header.Get("X-Twitter-Client-User-ID") != "482" {
				t.Fatalf("bad publish headers: %v", r.Header)
			}
			if cookie, err := r.Cookie("ct0"); err != nil || cookie.Value != "rotated_csrf" || r.Header.Get("X-Csrf-Token") != "rotated_csrf" {
				t.Fatalf("publish did not adopt rotated ct0: %q", r.Header.Get("X-Csrf-Token"))
			}
			var payload struct {
				Variables object
				QueryID   string
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if encode(payload.Variables["media"]) != `{"media_entities":[{"media_id":"999","tagged_users":[]}],"possibly_sensitive":false}` {
				fmt.Fprint(w, `{"data":{"create_tweet":{"tweet_results":{}}}}`)
				return w.Result(), nil
			}
			fmt.Fprint(w, `{"data":{"create_tweet":{"tweet_results":{"result":{"rest_id":"42","media_entities2":[{"type":"photo","id_str":"999"}]}}}}}`)
		default:
			t.Fatalf("unexpected route %s%s", r.URL.Host, r.URL.Path)
		}
		return w.Result(), nil
	})
	if err := c.Link(ctx, "auth_token=fake; ct0=csrf", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.SendPhoto(ctx, "x-482", path, caption); err != nil {
		t.Fatalf("first send failed: %v", err)
	}
	// Second send verifies the rotated ct0 persisted in the account store.
	if err := c.SendPhoto(ctx, "x-482", path, caption); err != nil {
		t.Fatalf("second send failed: %v", err)
	}
	if posts != 2 {
		t.Fatalf("posts=%d, want 2", posts)
	}
}

func TestXResponseShapes(t *testing.T) {
	cases := []struct {
		name  string
		reply string
		want  error
		code  string
	}{
		{"noData", `{}`, social.Network, "publish no_data"},
		{"nullData", `{"data":null}`, social.Network, "publish no_data"},
		{"noCreate", `{"data":{}}`, social.Network, "publish no_create"},
		{"nullCreate", `{"data":{"create_tweet":null}}`, social.Network, "publish no_create"},
		{"noResults", `{"data":{"create_tweet":{}}}`, social.Network, "publish no_result"},
		{"emptyResults", `{"data":{"create_tweet":{"tweet_results":{}}}}`, social.Network, "publish no_result"},
		{"unavailableNudge", `{"data":{"create_tweet":{"tweet_results":{"result":{"__typename":"TweetUnavailable","reason":"Nudge"}}}}}`, social.Network, "publish unavailable nudge"},
		{"unavailableFreeText", `{"data":{"create_tweet":{"tweet_results":{"result":{"__typename":"TweetUnavailable","reason":"Private @handle sentence"}}}}}`, social.Network, "publish unavailable"},
		{"tombstone", `{"data":{"create_tweet":{"tweet_results":{"result":{"__typename":"TweetTombstone"}}}}}`, social.Network, "publish tombstone"},
		{"emptyResult", `{"data":{"create_tweet":{"tweet_results":{"result":{}}}}}`, social.Network, "publish no_post"},
		{"wrappedOtherType", `{"data":{"create_tweet":{"tweet_results":{"result":{"__typename":"TweetWithLimitedActions","tweet":{"rest_id":"42","media_entities2":[{"type":"photo","id_str":"999"}]}}}}}}`, nil, ""},
		{"legacyID", `{"data":{"create_tweet":{"tweet_results":{"result":{"legacy":{"id_str":"42","extended_entities":{"media":[{"type":"photo","id_str":"999"}]}}}}}}}`, nil, ""},
		{"idMismatch", `{"data":{"create_tweet":{"tweet_results":{"result":{"rest_id":"42","legacy":{"id_str":"43","extended_entities":{"media":[{"type":"photo","id_str":"999"}]}}}}}}}`, social.Network, "publish id_mismatch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, scenario{service: "x"})
			ctx := context.Background()
			_, path := photo(t)
			posts := 0
			c.rt = socialtest.Transport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				w := httptest.NewRecorder()
				switch r.URL.Host + r.URL.Path {
				case "x.com/i/api/1.1/account/verify_credentials.json":
					fmt.Fprint(w, `{"id_str":"482","screen_name":"sunrise"}`)
				case "upload.twitter.com/i/media/upload.json":
					switch r.FormValue("command") {
					case "INIT", "FINALIZE":
						fmt.Fprint(w, `{"media_id_string":"999"}`)
					case "APPEND":
						w.WriteHeader(204)
					}
				case "x.com" + createPath:
					posts++
					fmt.Fprint(w, tc.reply)
				default:
					t.Fatalf("unexpected route %s%s", r.URL.Host, r.URL.Path)
				}
				return w.Result(), nil
			})
			if err := c.Link(ctx, "auth_token=fake; ct0=csrf", ""); err != nil {
				t.Fatal(err)
			}
			err := c.SendPhoto(ctx, "x-482", path, caption)
			if !errors.Is(err, tc.want) || posts != 1 {
				t.Fatalf("err=%v want=%v posts=%d", err, tc.want, posts)
			}
			if tc.code != "" && social.Detail(err.Error()) != tc.code {
				t.Fatalf("detail=%q want=%q", social.Detail(err.Error()), tc.code)
			}
		})
	}
}
