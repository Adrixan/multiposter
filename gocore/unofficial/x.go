package unofficial

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Adrixan/multiposter/gocore/social"
)

// Use a bundled CreateTweet ID, reviewed on 2026-12-29: TwitterInternalAPIDocument and OldTweetDeck name it
// together with the feature switches below. A change requires review.
// Never refresh the ID and re-submit, or use the statuses/update fallback.
const (
	createID = "XDnXQiTvqHPuGYj-cyt0dQ"
	// The constant that x.com hands to every visitor's browser, as in gobird. It names the
	// web client and grants nothing without a signed-in session.
	xWebClient = "AAAAAAAAAAAAAAAAAAAAANRILgAAAAAAnNwIzUejRCOuH5E6I8xnZz4puTs%3D1Zv7ttfk8LF81IUq16cHjhLTvJu4FA33AGWWjCpTnA"
	createPath = "/i/api/graphql/" + createID + "/CreateTweet"
	xUpload    = "/i/media/upload.json"
	// Without the version X answers 404 to everybody, which looked like a refusal after a good sign-in.
	xVerify = "/i/api/1.1/account/verify_credentials.json?skip_status=true&include_entities=false"
)

func (c *Client) xIdentity(ctx context.Context, a account) (string, string, error) {
	var user struct {
		ID     string `json:"id_str"`
		Handle string `json:"screen_name"`
	}
	if err := c.request(ctx, a, identify, xVerify, "", nil, nil, &user); err != nil {
		return "", "", err
	}
	if !numbers.MatchString(user.ID) || !handles.MatchString(user.Handle) {
		return "", "", social.BadLogin
	}
	return user.ID, user.Handle, nil
}

type xMedia struct {
	ID       string `json:"media_id_string"`
	Progress *struct {
		State   string
		Seconds int `json:"check_after_secs"`
	} `json:"processing_info"`
}

func (c *Client) xPhoto(ctx context.Context, a account, img []byte, text string) error {
	if len(img) > 5<<20 {
		return social.ImageRejected
	}
	init := url.Values{"command": {"INIT"}, "total_bytes": {strconv.Itoa(len(img))}, "media_type": {"image/jpeg"}}
	var start xMedia
	if err := c.request(ctx, a, upload, xUpload, form, []byte(init.Encode()), nil, &start); err != nil {
		return err
	}
	id := start.ID
	if !numbers.MatchString(id) {
		return social.UploadFailed
	}
	fields := map[string]string{"command": "APPEND", "segment_index": "0", "media_id": id}
	content, body, err := photoForm(fields, "media", img)
	if err != nil {
		return err
	}
	if err = c.request(ctx, a, upload, xUpload, content, body, nil, nil); err != nil {
		return err
	}
	finalize := url.Values{"command": {"FINALIZE"}, "media_id": {id}}
	var result xMedia
	if err = c.request(ctx, a, upload, xUpload, form, []byte(finalize.Encode()), nil, &result); err != nil {
		return err
	}
	for poll := 0; poll < 10; poll++ {
		if result.ID != id {
			return social.UploadFailed
		}
		if result.Progress == nil || result.Progress.State == "succeeded" {
			return c.createPost(ctx, a, id, text)
		}
		if result.Progress.State != "pending" && result.Progress.State != "in_progress" {
			return social.Explain(social.UploadFailed, "processing", result.Progress.State)
		}
		delay := max(1, result.Progress.Seconds)
		if delay > 30 || social.Pause(ctx, time.Duration(delay)*time.Second) != nil {
			return social.UploadFailed
		}
		result = xMedia{}
		if err = c.request(ctx, a, upload, xUpload+"?command=STATUS&media_id="+id, "", nil, nil, &result); err != nil {
			return err
		}
	}
	return social.UploadFailed
}

func (c *Client) createPost(ctx context.Context, a account, id, text string) error {
	vars := object{"tweet_text": text, "dark_request": false, "media": object{"media_entities": []object{{"media_id": id}}, "possibly_sensitive": false}, "semantic_annotation_ids": []string{}}
	payload := object{"variables": vars, "queryId": createID, "features": createFeatures}
	var response struct {
		Data struct {
			Created struct {
				Results struct {
					Result struct {
						ID     string `json:"rest_id"`
						Legacy struct {
							Entities struct {
								Media []struct {
									Type string
									Key  string `json:"id_str"`
								}
							} `json:"extended_entities"`
						}
					}
				} `json:"tweet_results"`
			} `json:"create_tweet"`
		}
	}
	h := make(http.Header)
	h.Set("X-Twitter-Active-User", "yes")
	if err := c.request(ctx, a, publish, createPath, "application/json", []byte(encode(payload)), h, &response); err != nil {
		return err
	}
	post := response.Data.Created.Results.Result
	media := post.Legacy.Entities.Media
	if !numbers.MatchString(post.ID) || len(media) != 1 || media[0].Type != "photo" || media[0].Key != id {
		return social.Explain(social.Network, "publish", "no_photo")
	}
	return nil
}

func xError(data []byte, step stage) error {
	var report struct {
		Errors []struct {
			Code       json.Number
			Message    string
			Extensions struct{ Code json.Number }
		}
	}
	if json.Unmarshal(data, &report) != nil {
		return step.failure()
	}
	for _, e := range report.Errors {
		code := e.Code.String()
		if code == "" {
			code = e.Extensions.Code.String()
		}
		switch code {
		case "226", "326", "353":
			return social.Challenge
		case "32", "89", "215":
			return social.SignedOut
		case "88":
			return social.RateLimited
		}
		if challenge(e.Message) {
			return social.Challenge
		}
	}
	if len(report.Errors) > 0 {
		return step.failure()
	}
	return nil
}

// Approximate twitter-text weights. Count complex emoji sequences conservatively.
var httpLink = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"\p{Z}]+`)

func xLength(text string) int {
	count := 0
	text = httpLink.ReplaceAllStringFunc(text, func(s string) string {
		link := strings.TrimRight(s, ".,!?;:…*'‘’“”«»]}|")
		count += 23
		return s[len(link):]
	})
	for _, r := range text {
		count++
		if r > 0x10ff && !(r >= 0x2000 && r <= 0x200d || r >= 0x2010 && r <= 0x201f || r >= 0x2032 && r <= 0x2037) {
			count++
		}
	}
	return count
}

// CreateTweet feature switches of X's web client for createID, with no external overrides.
var createFeatures = map[string]bool{
	"premium_content_api_read_enabled":                                        false,
	"communities_web_enable_tweet_community_results_fetch":                    true,
	"c9s_tweet_anatomy_moderator_badge_enabled":                               true,
	"responsive_web_grok_analyze_button_fetch_trends_enabled":                 false,
	"responsive_web_grok_analyze_post_followups_enabled":                      true,
	"rweb_cashtags_composer_attachment_enabled":                               true,
	"responsive_web_jetfuel_frame":                                            true,
	"rweb_sports_post_context_enabled":                                        true,
	"x_elections_post_context_enabled":                                        true,
	"responsive_web_grok_share_attachment_enabled":                            true,
	"responsive_web_grok_annotations_enabled":                                 true,
	"responsive_web_edit_tweet_api_enabled":                                   true,
	"rweb_conversational_replies_downvote_enabled":                            false,
	"graphql_is_translatable_rweb_tweet_is_translatable_enabled":              true,
	"view_counts_everywhere_api_enabled":                                      true,
	"longform_notetweets_consumption_enabled":                                 true,
	"responsive_web_twitter_article_tweet_consumption_enabled":                true,
	"content_disclosure_indicator_enabled":                                    true,
	"content_disclosure_ai_generated_indicator_enabled":                       true,
	"responsive_web_grok_show_grok_translated_post":                           true,
	"responsive_web_grok_analysis_button_from_backend":                        true,
	"post_ctas_fetch_enabled":                                                 true,
	"longform_notetweets_rich_text_read_enabled":                              true,
	"longform_notetweets_inline_media_enabled":                                false,
	"profile_label_improvements_pcf_label_in_post_enabled":                    true,
	"responsive_web_profile_redirect_enabled":                                 true,
	"rweb_tipjar_consumption_enabled":                                         false,
	"verified_phone_label_enabled":                                            false,
	"responsive_web_nested_quote_preview_enabled":                             true,
	"articles_preview_enabled":                                                true,
	"rweb_cashtags_enabled":                                                   true,
	"responsive_web_grok_community_note_auto_translation_is_enabled":          true,
	"freedom_of_speech_not_reach_fetch_enabled":                               true,
	"standardized_nudges_misinfo":                                             true,
	"tweet_with_visibility_results_prefer_gql_limited_actions_policy_enabled": true,
	"responsive_web_grok_image_annotation_enabled":                            true,
	"responsive_web_grok_imagine_annotation_enabled":                          true,
	"responsive_web_graphql_timeline_navigation_enabled":                      true,
	"responsive_web_made_on_x_label_enabled":                                  false,
}
