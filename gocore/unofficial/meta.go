package unofficial

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/google/uuid"
)

const instagramSite = "https://www.instagram.com"

// settle is the wait between upload and publication.
var settle = 3 * time.Second

// webHeaders name the web client that the session belongs to. Photos go through the website's requests:
// the ones of the phone app accept the upload from a web session, but then refuse to publish it.
func (a account) webHeaders() http.Header {
	h := make(http.Header)
	h.Set("X-ASBD-ID", "359341")
	if a.Service == "threads" {
		h.Set("X-IG-App-ID", "238260118697367")
		return h
	}
	h.Set("X-IG-App-ID", "936619743392459")
	h.Set("X-Requested-With", "XMLHttpRequest")
	return h
}

// The account check and the linked Facebook profile follow instagrapi's auth, account and
// crossposting mixins. No password collection or sign-in retries.
func (a account) metaHeaders() http.Header {
	h := make(http.Header)
	h.Set("X-IG-App-ID", "567067343352427")
	h.Set("X-IG-Device-ID", a.Device)
	auth := encode(object{"ds_user_id": a.UID, "sessionid": a.Key, "should_use_header_over_cookies": true})
	h.Set("Authorization", "Bearer IGT:2:"+base64.StdEncoding.EncodeToString([]byte(auth)))
	return h
}

func (c *Client) instagramUser(ctx context.Context, a account) (string, error) {
	var current struct {
		Status string
		User   struct {
			PK       json.Number
			Username string
		}
	}
	err := c.request(ctx, a, identify, "/api/v1/accounts/current_user/?edit=true", "", nil, a.metaHeaders(), &current)
	if err != nil {
		return "", err
	}
	if current.Status != "ok" || current.User.PK.String() != a.UID || !handles.MatchString(current.User.Username) {
		return "", social.BadLogin
	}
	return current.User.Username, nil
}

const alone = "alone"

// audiences offers the Facebook profile that Instagram already shares to, if there is one.
// Follows media_share_to_fb_connected_services_config in instagrapi's crossposting mixin.
func (c *Client) audiences(ctx context.Context, a account) ([]social.Group, error) {
	const query, doc, root = "FxIgConnectedServicesInfoQuery", "21631519911413744205623093060", "fx_service_cache"
	user, err := c.instagramUser(ctx, a)
	if err != nil {
		return nil, err
	}
	variables := object{"service_names": []string{"CROSS_POSTING_SETTING"}, "custom_partner_params": []object{
		{"value": "FB", "key": "CROSSPOSTING_DESTINATION_APP"}, {"value": "", "key": "CROSSPOSTING_SHARE_TO_SURFACE"},
		{"value": "true", "key": "OVERRIDE_USER_VALIDATION_WITH_CXP_ELIGIBILITY_RULE"},
	}, "client_caller_name": "ig_android_service_cache_crossposting_setting", "caller_name": "fx_product_foundation_client_FXOnline_client_cache"}
	body := url.Values{"method": {"post"}, "pretty": {"false"}, "format": {"json"}, "server_timestamps": {"true"}, "locale": {"user"},
		"fb_api_req_friendly_name": {query}, "enable_canonical_naming": {"true"}, "enable_canonical_variable_overrides": {"true"},
		"enable_canonical_naming_ambiguous_type_prefixing": {"true"}, "variables": {encode(variables)}, "client_doc_id": {doc}}
	h := a.metaHeaders()
	h.Set("X-FB-Friendly-Name", query)
	h.Set("X-Client-Doc-Id", doc)
	h.Set("X-Root-Field-Name", root)
	var reply struct{ Data map[string]json.RawMessage }
	if err := c.request(ctx, a, identify, "/graphql_www", form, []byte(body.Encode()), h, &reply); err != nil {
		// Facebook is an extra. Without an answer the account still links on its own.
		if err == social.Challenge || err == social.SignedOut || ctx.Err() != nil {
			return nil, err
		}
		return nil, nil
	}
	for key, value := range reply.Data {
		if !strings.Contains(key, root) {
			continue
		}
		if id := facebookProfile(value); id != "" {
			title := "Instagram · @" + user
			return []social.Group{social.Target(alone, title), social.Target(id, title+" + Facebook")}, nil
		}
	}
	return nil, nil
}

func facebookProfile(raw json.RawMessage) string {
	var cache struct {
		Services []struct {
			Mapping []struct {
				Destinations []struct {
					ID       json.RawMessage `json:"identity_id"`
					Hidden   json.RawMessage `json:"obfuscated_identity_id"`
					Type     string          `json:"identity_type"`
					Eligible []struct {
						Surface string
						Allowed *bool `json:"is_eligible"`
					} `json:"surface_to_xpost_eligibilities"`
				} `json:"destination_identities"`
			} `json:"identity_mapping"`
		}
	}
	if json.Unmarshal(raw, &cache) != nil {
		return ""
	}
	for _, service := range cache.Services {
		for _, mapping := range service.Mapping {
			for _, d := range mapping.Destinations {
				usable := strings.EqualFold(d.Type, "USER")
				for _, e := range d.Eligible {
					if strings.EqualFold(e.Surface, "FEED") && e.Allowed != nil && !*e.Allowed {
						usable = false
					}
				}
				if !usable {
					continue
				}
				for _, value := range []json.RawMessage{d.ID, d.Hidden} {
					if id := strings.Trim(string(value), `"`); numbers.MatchString(id) {
						return id
					}
				}
			}
		}
	}
	return ""
}

func (c *Client) meta(ctx context.Context, a account, jpeg []byte, text string, width, height int) error {
	id := strconv.FormatInt(time.Now().UnixMilli(), 10)
	entity := "fb_uploader_" + id
	params := object{"media_type": 1, "upload_id": id, "upload_media_height": height, "upload_media_width": width}
	headers := a.webHeaders()
	if a.Service == "threads" {
		params["is_sidecar"], params["is_threads"] = "0", "1"
	}
	headers.Set("X-Entity-Type", "image/jpeg")
	headers.Set("Offset", "0")
	headers.Set("X-Entity-Name", entity)
	headers.Set("X-Entity-Length", strconv.Itoa(len(jpeg)))
	headers.Set("X-Instagram-Rupload-Params", encode(params))
	var result struct {
		Status string
		ID     json.Number `json:"upload_id"`
	}
	if err := c.request(ctx, a, upload, "/rupload_igphoto/"+entity, "application/octet-stream", jpeg, headers, &result); err != nil {
		return err
	}
	if result.Status != "ok" || result.ID.String() != id {
		return social.Explain(social.UploadFailed, "upload", "no_id")
	}
	// Allow processing, then configure exactly once, even on a lost response.
	if err := social.Pause(ctx, settle); err != nil {
		return social.UploadFailed
	}
	if a.Service == "threads" {
		return c.threads(ctx, a, id, text)
	}
	// The form of the website's own photo post, as in open-instagram-api and Matte.
	body := url.Values{"archive_only": {"false"}, "caption": {text}, "clips_share_preview_to_feed": {"1"}, "disable_comments": {"0"},
		"disable_oa_reuse": {"false"}, "like_and_view_counts_disabled": {"0"}, "media_share_flow": {"creation_flow"},
		"source_type": {"library"}, "upload_id": {id}, "video_subtitles_enabled": {"0"}, "jazoest": {checksum(a.CSRF)}}
	if a.Facebook != "" {
		body.Set("share_to_facebook", "1")
		body.Set("share_to_fb_destination_id", a.Facebook)
		body.Set("share_to_fb_destination_type", "USER")
	}
	return c.configure(ctx, a, "/api/v1/media/configure/", body)
}

// checksum is the jazoest field of Meta's forms: a 2 and the sum of the token's characters.
func checksum(token string) string {
	sum := 0
	for _, b := range []byte(token) {
		sum += int(b)
	}
	return "2" + strconv.Itoa(sum)
}

func (c *Client) configure(ctx context.Context, a account, path string, body url.Values) error {
	var result struct {
		Status string
		Media  struct {
			ID   string
			PK   json.Number
			Type int `json:"media_type"`
		}
	}
	if err := c.request(ctx, a, publish, path, form, []byte(body.Encode()), a.webHeaders(), &result); err != nil {
		return err
	}
	if result.Status != "ok" || result.Media.Type != 1 || result.Media.ID == "" && result.Media.PK == "" {
		return social.Explain(social.Network, "publish", "no_post")
	}
	return nil
}

// Single-image endpoint and form from threads-api-python.
func (c *Client) threads(ctx context.Context, a account, id, text string) error {
	info := object{
		"composer_session_id": uuid.NewString(), "entry_point": "create_post", "excluded_inline_media_ids": "[]",
		"is_genai_invocation_post": false, "is_reply_approval_enabled": false, "is_spoiler_media": false,
		"reply_control": 0, "reply_id": nil, "text_with_entities": object{"entities": []string{}, "text": text},
	}
	body := url.Values{"audience": {"default"}, "caption": {text}, "creator_geo_gating_info": {encode(object{"whitelist_country_codes": []string{}})},
		"is_threads": {"1"}, "should_include_permalink": {"true"}, "text_post_app_info": {encode(info)}, "upload_id": {id}}
	return c.configure(ctx, a, "/api/v1/media/configure_text_post_app_feed/", body)
}
