package unofficial

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/google/uuid"
	"golang.org/x/net/html"
)

const (
	instagramSite     = "https://www.instagram.com"
	instagramWebAppID = "936619743392459"
	instagramASBDID   = "359341"
	instagramWebUA    = "Mozilla/5.0 (X11; Linux aarch64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	provenanceOrigin  = `{"origin":["EXTERNAL"]}`
)

var (
	currentUserRe = regexp.MustCompile(`"CurrentUserInitialData"\s*,\s*\[\s*\]\s*,\s*`)
	dtsgLongRe    = regexp.MustCompile(`"(NA[A-Za-z0-9_-]{20,}:[0-9]{10,}:[0-9]{9,})"`)
	dtsgInitRe    = regexp.MustCompile(`"DTSGInitialData",\[\],\{"token":"([^"]+)"`)
	dtsgAltRe     = regexp.MustCompile(`"dtsg":\{"token":"([^"]+)"`)
	revRe         = regexp.MustCompile(`"(?:server_revision|__spin_r)":([0-9]+)`)
	appIDRe       = regexp.MustCompile(`"(?:X-IG-App-ID|appId|APP_ID)":"([0-9]+)"`)
	asbdIDRe      = regexp.MustCompile(`"?(?:asbd_id|ASBD_ID)"?\s*[:=]\s*"?([0-9]+)`)
)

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

type instagramPage struct {
	dtsg, rev, appID, asbdID, wwwClaim, webSessionID string
}

type ruploadPhotoParams struct {
	MediaType          int    `json:"media_type"`
	UploadID           string `json:"upload_id"`
	UploadMediaHeight  int    `json:"upload_media_height"`
	UploadMediaWidth   int    `json:"upload_media_width"`
	ProvenanceMetadata string `json:"provenance_metadata"`
}

func newWebSessionID() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	var raw [18]byte
	_, _ = rand.Read(raw[:])
	var out [20]byte
	pos := 0
	for i, b := range raw {
		if i == 6 || i == 12 {
			out[pos] = ':'
			pos++
		}
		out[pos] = alphabet[int(b)%len(alphabet)]
		pos++
	}
	return string(out[:])
}

func firstMatch(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); len(m) > 1 {
		return m[1]
	}
	return ""
}

func (p instagramPage) uploadHeaders(entity string, size int, params ruploadPhotoParams) http.Header {
	h := make(http.Header)
	h.Set("Accept", "*/*")
	h.Set("Accept-Language", "en-US,en;q=0.9")
	h.Set("Sec-Fetch-Dest", "empty")
	h.Set("Sec-Fetch-Mode", "cors")
	h.Set("Sec-Fetch-Site", "same-site")
	h.Set("X-ASBD-ID", p.asbdID)
	h.Set("X-IG-App-ID", p.appID)
	h.Set("X-IG-Max-Touch-Points", "0")
	h.Set("X-Web-Session-ID", p.webSessionID)
	if p.rev != "" {
		h.Set("X-Instagram-AJAX", p.rev)
	}
	h.Set("Offset", "0")
	h.Set("X-Entity-Name", entity)
	h.Set("X-Entity-Length", strconv.Itoa(size))
	h.Set("X-Entity-Type", "image/jpeg")
	h.Set("X-Instagram-Rupload-Params", encode(params))
	return h
}

func (p instagramPage) publishHeaders() http.Header {
	h := make(http.Header)
	h.Set("Accept", "*/*")
	h.Set("Accept-Language", "en-US,en;q=0.9")
	h.Set("Sec-Fetch-Dest", "empty")
	h.Set("Sec-Fetch-Mode", "cors")
	h.Set("Sec-Fetch-Site", "same-origin")
	h.Set("X-ASBD-ID", p.asbdID)
	h.Set("X-IG-App-ID", p.appID)
	h.Set("X-IG-WWW-Claim", p.wwwClaim)
	h.Set("X-Requested-With", "XMLHttpRequest")
	h.Set("X-IG-Max-Touch-Points", "0")
	h.Set("X-Web-Session-ID", p.webSessionID)
	if p.rev != "" {
		h.Set("X-Instagram-AJAX", p.rev)
	}
	return h
}

func (c *Client) absorbInstagram(resp *http.Response, a *account, page *instagramPage) {
	if claim := strings.TrimSpace(resp.Header.Get("x-ig-set-www-claim")); claim != "" && len(claim) <= 512 && social.ValidText(claim) {
		page.wwwClaim = claim
	}
	changed := false
	for _, cookie := range resp.Cookies() {
		if cookie.MaxAge < 0 || cookie.Value == "" || !validValue(cookie.Value) {
			continue
		}
		switch cookie.Name {
		case "csrftoken":
			if a.CSRF != cookie.Value {
				a.CSRF, changed = cookie.Value, true
			}
		case "mid":
			if a.MID != cookie.Value {
				a.MID, changed = cookie.Value, true
			}
		case "ig_did":
			if a.IGDevice != cookie.Value {
				a.IGDevice, changed = cookie.Value, true
			}
		case "datr":
			if a.DATR != cookie.Value {
				a.DATR, changed = cookie.Value, true
			}
		}
	}
	if !changed {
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
	old.CSRF, old.MID, old.IGDevice, old.DATR = a.CSRF, a.MID, a.IGDevice, a.DATR
	m[a.id()] = old
	if c.valid(m) {
		_ = c.file.Save(m)
	}
}

// A stylesheet can mention the logged-out class on a signed-in page.
func loggedOutClass(page string) bool {
	z := html.NewTokenizer(strings.NewReader(page))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return false
		case html.StartTagToken:
			name, more := z.TagName()
			if string(name) != "html" && string(name) != "body" {
				continue
			}
			for more {
				var key, value []byte
				key, value, more = z.TagAttr()
				if string(key) == "class" && slices.Contains(strings.Fields(string(value)), "not-logged-in") {
					return true
				}
			}
			if string(name) == "body" {
				return false
			}
		}
	}
}

// Instagram can set the shared Meta USER_ID to zero for a signed-in Instagram user.
// Only interpret these fields together in the current-user module. Other page data
// can refer to unrelated accounts. The linked session already passed instagramUser.
func instagramLoggedOut(page string) bool {
	if strings.Contains(page, "not-logged-in") && loggedOutClass(page) {
		return true
	}
	match := currentUserRe.FindStringIndex(page)
	if match == nil {
		return false
	}
	var current struct {
		UserID    json.Number     `json:"USER_ID"`
		Instagram json.RawMessage `json:"IS_INSTAGRAM_USER"`
	}
	if json.NewDecoder(strings.NewReader(page[match[1]:])).Decode(&current) != nil {
		return false
	}
	switch string(current.Instagram) {
	case "1", "true":
		return false
	case "0", "false":
		return true
	}
	return current.UserID.String() == "0"
}

// bootstrapInstagram loads the web page for its CSRF/DTSG tokens and revision headers.
func (c *Client) bootstrapInstagram(ctx context.Context, a *account) (instagramPage, error) {
	page := instagramPage{
		appID:        instagramWebAppID,
		asbdID:       instagramASBDID,
		wwwClaim:     "0",
		webSessionID: newWebSessionID(),
	}
	r, err := http.NewRequestWithContext(ctx, "GET", instagramSite+"/", http.NoBody)
	if err != nil {
		return page, social.BadInput
	}
	r.GetBody = nil
	r.Header.Set("User-Agent", instagramWebUA)
	r.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	r.Header.Set("Sec-Fetch-Dest", "document")
	r.Header.Set("Sec-Fetch-Mode", "navigate")
	r.Header.Set("Sec-Fetch-Site", "none")
	r.Header.Set("Sec-Fetch-User", "?1")
	r.AddCookie(&http.Cookie{Name: "sessionid", Value: a.Key})
	r.AddCookie(&http.Cookie{Name: "csrftoken", Value: a.CSRF})
	r.AddCookie(&http.Cookie{Name: "ds_user_id", Value: a.UID})
	if a.MID != "" {
		r.AddCookie(&http.Cookie{Name: "mid", Value: a.MID})
	}
	if a.IGDevice != "" {
		r.AddCookie(&http.Cookie{Name: "ig_did", Value: a.IGDevice})
	}
	if a.DATR != "" {
		r.AddCookie(&http.Cookie{Name: "datr", Value: a.DATR})
	}
	resp, err := c.rt.RoundTrip(r)
	if err != nil {
		return page, social.Explain(social.UploadFailed, "prepare", "no_answer")
	}
	defer resp.Body.Close()
	c.absorbInstagram(resp, a, &page)
	status := strconv.Itoa(resp.StatusCode)
	if loc := resp.Header.Get("Location"); loc != "" {
		if target := checkURL(loc); target != "" {
			c.verification = target
			return page, social.Explain(social.Challenge, "prepare", status)
		}
		if strings.Contains(loc, "/login") {
			return page, social.Explain(social.SignedOut, "prepare", status)
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			c.verification = instagramSite + "/"
			return page, social.Explain(social.UploadFailed, "prepare", status, "redirect")
		}
	}
	const maxPage = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPage+1))
	if err != nil || len(data) > maxPage {
		return page, social.Explain(social.UploadFailed, "prepare", status)
	}
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return page, social.Explain(social.SignedOut, "prepare", status)
	case resp.StatusCode == 429:
		return page, social.Explain(social.RateLimited, "prepare", "429")
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return page, social.Explain(social.UploadFailed, "prepare", status)
	}
	html := string(data)
	if instagramLoggedOut(html) {
		return page, social.Explain(social.SignedOut, "prepare", "200", "logged_out")
	}
	for _, re := range []*regexp.Regexp{dtsgLongRe, dtsgInitRe, dtsgAltRe} {
		if token := firstMatch(re, html); token != "" && len(token) <= 2048 && social.ValidText(token) {
			page.dtsg = token
			break
		}
	}
	if page.dtsg == "" {
		c.verification = instagramSite + "/"
		return page, social.Explain(social.UploadFailed, "prepare", "200", "no_token")
	}
	page.rev = firstMatch(revRe, html)
	if id := firstMatch(appIDRe, html); id != "" && len(id) <= 30 {
		page.appID = id
	}
	if id := firstMatch(asbdIDRe, html); id != "" && len(id) <= 30 {
		page.asbdID = id
	}
	return page, nil
}

func (c *Client) instagramPhoto(ctx context.Context, a account, jpeg []byte, text string, width, height int) error {
	page, err := c.bootstrapInstagram(ctx, &a)
	if err != nil {
		return err
	}
	id := strconv.FormatInt(time.Now().UnixMilli(), 10)
	entity := "fb_uploader_" + id
	params := ruploadPhotoParams{
		MediaType:          1,
		UploadID:           id,
		UploadMediaHeight:  height,
		UploadMediaWidth:   width,
		ProvenanceMetadata: provenanceOrigin,
	}
	var result struct {
		Status string
		ID     json.Number `json:"upload_id"`
	}
	onResp := func(resp *http.Response) { c.absorbInstagram(resp, &a, &page) }
	if err := c.requestWith(ctx, a, upload, "/rupload_igphoto/"+entity, "image/jpeg", jpeg, page.uploadHeaders(entity, len(jpeg), params), &result, onResp); err != nil {
		return err
	}
	if result.Status != "ok" || result.ID.String() != id {
		return social.Explain(social.UploadFailed, "upload", "no_id")
	}
	// Allow processing, then configure exactly once, even on a lost response.
	if err := social.Pause(ctx, settle); err != nil {
		return social.UploadFailed
	}
	// The form and tokens of the website's own photo post, as in open-instagram-api and Matte.
	body := url.Values{
		"archive_only": {"false"}, "caption": {text}, "clips_share_preview_to_feed": {"1"}, "disable_comments": {"0"},
		"disable_oa_reuse": {"false"}, "like_and_view_counts_disabled": {"0"}, "media_share_flow": {"creation_flow"},
		"source_type": {"library"}, "upload_id": {id}, "video_subtitles_enabled": {"0"},
		"fb_dtsg": {page.dtsg}, "jazoest": {checksum(page.dtsg)},
	}
	if a.Facebook != "" {
		body.Set("share_to_facebook", "1")
		body.Set("share_to_fb_destination_id", a.Facebook)
		body.Set("share_to_fb_destination_type", "USER")
	}
	return c.configureWith(ctx, a, "/api/v1/media/configure/", body, page.publishHeaders(), onResp)
}

func (c *Client) meta(ctx context.Context, a account, jpeg []byte, text string, width, height int) error {
	if a.Service == "instagram" {
		return c.instagramPhoto(ctx, a, jpeg, text, width, height)
	}
	id := strconv.FormatInt(time.Now().UnixMilli(), 10)
	entity := "fb_uploader_" + id
	params := object{"media_type": 1, "upload_id": id, "upload_media_height": height, "upload_media_width": width, "is_sidecar": "0", "is_threads": "1"}
	headers := a.webHeaders()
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
	return c.threads(ctx, a, id, text)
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
	return c.configureWith(ctx, a, path, body, a.webHeaders(), nil)
}

func (c *Client) configureWith(ctx context.Context, a account, path string, body url.Values, h http.Header, onResp func(*http.Response)) error {
	var result struct {
		Status string
		Media  struct {
			ID   string
			PK   json.Number
			Type int `json:"media_type"`
		}
	}
	if err := c.requestWith(ctx, a, publish, path, form, []byte(body.Encode()), h, &result, onResp); err != nil {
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
