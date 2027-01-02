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

func (c *Client) absorbX(resp *http.Response, a *account) {
	changed := false
	for _, cookie := range resp.Cookies() {
		if cookie.Name != "ct0" || cookie.MaxAge < 0 || cookie.Value == "" || !validValue(cookie.Value) {
			continue
		}
		if a.CSRF != cookie.Value {
			a.CSRF, changed = cookie.Value, true
		}
	}
	if !changed || a.UID == "" {
		return
	}
	m, err := c.load()
	if err != nil {
		return
	}
	old, ok := m[a.id()]
	if !ok || old.Key != a.Key {
		return
	}
	old.CSRF = a.CSRF
	m[a.id()] = old
	if c.valid(m) {
		_ = c.file.Save(m)
	}
}

func (c *Client) xIdentity(ctx context.Context, a *account) (string, string, error) {
	var user struct {
		ID     string `json:"id_str"`
		Handle string `json:"screen_name"`
	}
	onResp := func(resp *http.Response) { c.absorbX(resp, a) }
	if err := c.requestWith(ctx, *a, identify, xVerify, "", nil, nil, &user, onResp); err != nil {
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
	onResp := func(resp *http.Response) { c.absorbX(resp, &a) }
	init := url.Values{"command": {"INIT"}, "total_bytes": {strconv.Itoa(len(img))}, "media_type": {"image/jpeg"}}
	var start xMedia
	if err := c.requestWith(ctx, a, upload, xUpload, form, []byte(init.Encode()), nil, &start, onResp); err != nil {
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
	if err = c.requestWith(ctx, a, upload, xUpload, content, body, nil, nil, onResp); err != nil {
		return err
	}
	finalize := url.Values{"command": {"FINALIZE"}, "media_id": {id}}
	var result xMedia
	if err = c.requestWith(ctx, a, upload, xUpload, form, []byte(finalize.Encode()), nil, &result, onResp); err != nil {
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
		if err = c.requestWith(ctx, a, upload, xUpload+"?command=STATUS&media_id="+id, "", nil, nil, &result, onResp); err != nil {
			return err
		}
	}
	return social.UploadFailed
}

// X moved photos out of legacy into media_entities2. Only the created post
// (possibly inside a wrapper such as TweetWithVisibilityResults) can confirm our upload.
type xAttachment struct {
	Type string
	ID   string `json:"id_str"`
	Key  string `json:"media_key"`
}

type xEntities struct {
	Media []xAttachment
}

type xPost struct {
	ID     string        `json:"rest_id"`
	Media  []xAttachment `json:"media_entities2"`
	Legacy struct {
		ID       string    `json:"id_str"`
		Extended xEntities `json:"extended_entities"`
		Entities xEntities
	}
}

var xUnavailableReasons = map[string]string{
	"Nudge":      "nudge",
	"Protected":  "protected",
	"Suspended":  "suspended",
	"Bounce":     "bounce",
	"Offboarded": "offboarded",
	"Deleted":    "deleted",
}

func (post xPost) confirm(id string) error {
	if post.ID != "" && post.Legacy.ID != "" && post.ID != post.Legacy.ID {
		return social.Explain(social.Network, "publish", "id_mismatch")
	}
	postID := post.ID
	if postID == "" {
		postID = post.Legacy.ID
	}
	if !numbers.MatchString(postID) {
		return social.Explain(social.Network, "publish", "no_post")
	}
	confirmed := false
	for _, media := range [][]xAttachment{post.Media, post.Legacy.Extended.Media, post.Legacy.Entities.Media} {
		if len(media) == 0 {
			continue
		}
		// A photo media_key uses the 3_ prefix. Conflicting IDs must stay uncertain.
		photo := media[0]
		if len(media) != 1 || photo.Type != "photo" || photo.ID != "" && photo.ID != id ||
			photo.Key != "" && photo.Key != "3_"+id {
			return social.Explain(social.Network, "publish", "photo_mismatch")
		}
		confirmed = confirmed || photo.ID == id || photo.Key == "3_"+id
	}
	if !confirmed {
		return social.Explain(social.Network, "publish", "no_photo")
	}
	return nil
}

func (c *Client) createPost(ctx context.Context, a account, id, text string) error {
	vars := object{
		"tweet_text":              text,
		"dark_request":            false,
		"media":                   object{"media_entities": []object{{"media_id": id, "tagged_users": []string{}}}, "possibly_sensitive": false},
		"semantic_annotation_ids": []string{},
	}
	payload := object{"variables": vars, "queryId": createID, "features": createFeatures}
	var response struct {
		Data *struct {
			Created *struct {
				Results *struct {
					Result *struct {
						xPost
						Kind   string `json:"__typename"`
						Reason string `json:"reason"`
						Tweet  *xPost
					} `json:"result"`
				} `json:"tweet_results"`
			} `json:"create_tweet"`
		} `json:"data"`
	}
	h := make(http.Header)
	h.Set("Referer", "https://x.com/compose/post")
	onResp := func(resp *http.Response) { c.absorbX(resp, &a) }
	if err := c.requestWith(ctx, a, publish, createPath, "application/json", []byte(encode(payload)), h, &response, onResp); err != nil {
		return err
	}
	if response.Data == nil {
		return social.Explain(social.Network, "publish", "no_data")
	}
	if response.Data.Created == nil {
		return social.Explain(social.Network, "publish", "no_create")
	}
	if response.Data.Created.Results == nil || response.Data.Created.Results.Result == nil {
		return social.Explain(social.Network, "publish", "no_result")
	}
	result := response.Data.Created.Results.Result
	switch result.Kind {
	case "TweetUnavailable":
		if code, ok := xUnavailableReasons[result.Reason]; ok {
			return social.Explain(social.Network, "publish", "unavailable", code)
		}
		return social.Explain(social.Network, "publish", "unavailable")
	case "TweetTombstone":
		return social.Explain(social.Network, "publish", "tombstone")
	}
	if result.Tweet != nil && (result.Kind == "TweetWithVisibilityResults" || result.xPost.ID == "" && result.xPost.Legacy.ID == "") {
		return result.Tweet.confirm(id)
	}
	return result.xPost.confirm(id)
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
