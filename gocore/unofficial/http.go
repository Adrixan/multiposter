package unofficial

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/Adrixan/multiposter/gocore/social"
)

const (
	form      = "application/x-www-form-urlencoded; charset=UTF-8"
	browserUA = "Mozilla/5.0 (X11; Linux aarch64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
)

type stage int

const (
	identify stage = iota
	upload
	publish
)

func (s stage) failure() error {
	switch s {
	case upload:
		return social.UploadFailed
	case publish:
		return social.Network
	default:
		return social.Rejected
	}
}

func (s stage) String() string { return [...]string{"account", "upload", "publish"}[s] }

// answer keeps what an error message may show about a reply.
type answer struct {
	status int
	code   string
	failed bool
}

// refused is true if the service says that it did not publish. Its own errors (5xx), conflicts and
// anything unreadable stay uncertain.
func (a answer) refused() bool {
	switch a.status {
	case 408, 409, 425:
		return false
	}
	return a.failed || a.status >= 400 && a.status < 500
}

func (c *Client) request(ctx context.Context, a account, step stage, path, content string, body []byte, h http.Header, out any) error {
	return c.requestWith(ctx, a, step, path, content, body, h, out, nil)
}

func (c *Client) requestWith(ctx context.Context, a account, step stage, path, content string, body []byte, h http.Header, out any, onResp func(*http.Response)) error {
	var got answer
	err := c.exchange(ctx, a, step, path, content, body, h, out, &got, onResp)
	if a.Service == "instagram" && step != identify && err == social.Challenge && c.verification == "" {
		c.verification = instagramSite + "/"
	}
	if err == nil || step == identify {
		return err
	}
	if step == publish && err == social.Network && got.refused() {
		err = social.Rejected
	}
	status := "no_answer"
	if got.status != 0 {
		status = strconv.Itoa(got.status)
	}
	return social.Explain(err, step.String(), status, got.code)
}

// Error identifiers of the services, such as feedback_required or 226. Their sentences never pass.
var identifier = regexp.MustCompile("^([a-z]{1,20}(_[a-z]{1,20}){1,4}|[0-9]{1,6})$")

func errorCode(flags map[string]json.RawMessage, message, kind string) string {
	var pin struct {
		Error struct {
			API  json.Number `json:"api_error_code"`
			Code json.Number
		}
	}
	json.Unmarshal(flags["resource_response"], &pin)
	var list []struct {
		Code       json.Number
		Extensions struct{ Code json.Number }
	}
	json.Unmarshal(flags["errors"], &list)
	codes := []string{kind, message, pin.Error.API.String(), pin.Error.Code.String()}
	for _, e := range list {
		codes = append(codes, e.Code.String(), e.Extensions.Code.String())
	}
	for _, code := range codes {
		if identifier.MatchString(code) {
			return code
		}
	}
	for part, code := range map[string]string{"aspect ratio": "aspect_ratio", "useragent": "user_agent"} {
		if strings.Contains(strings.ToLower(message), part) {
			return code
		}
	}
	return ""
}

// No redirects, proxies, retry or cookie jar. A lost final response is uncertain.
func (c *Client) exchange(ctx context.Context, a account, step stage, path, content string, body []byte, h http.Header, out any, got *answer, onResp func(*http.Response)) error {
	spec := services[a.Service]
	if a.Service != c.service || !strings.HasPrefix(path, "/") {
		return social.BadInput
	}
	method := "GET"
	if body != nil {
		method = "POST"
	}
	origin, page := spec.origin, spec.origin
	switch {
	case a.Service == "x" && step == upload:
		origin = "https://upload.twitter.com"
	case a.Service == "instagram" && step != identify:
		// Its website uploads to the app's host and publishes on its own.
		page = instagramSite
		if step == publish {
			origin = page
		}
	}
	r, err := http.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(body))
	if err != nil {
		return social.BadInput
	}
	r.GetBody = nil
	if h != nil {
		r.Header = h.Clone()
	}
	if content != "" {
		r.Header.Set("Content-Type", content)
	}
	instagramSend := a.Service == "instagram" && step != identify
	if instagramSend || a.Service == "x" {
		r.Header.Set("User-Agent", browserUA)
	} else {
		r.Header.Set("User-Agent", "Multiposter")
	}
	r.Header.Set("Origin", page)
	if r.Header.Get("Referer") == "" {
		r.Header.Set("Referer", page+"/")
	}
	r.AddCookie(&http.Cookie{Name: spec.cookie, Value: a.Key})
	r.AddCookie(&http.Cookie{Name: spec.csrf, Value: a.CSRF})
	if a.Service == "instagram" {
		if a.MID != "" {
			r.AddCookie(&http.Cookie{Name: "mid", Value: a.MID})
		}
		if a.IGDevice != "" {
			r.AddCookie(&http.Cookie{Name: "ig_did", Value: a.IGDevice})
		}
		if a.DATR != "" {
			r.AddCookie(&http.Cookie{Name: "datr", Value: a.DATR})
		}
	}
	if a.Service == "threads" || instagramSend {
		r.AddCookie(&http.Cookie{Name: "ds_user_id", Value: a.UID})
	}
	if a.Service == "x" {
		r.Header.Set("Authorization", "Bearer "+a.Bearer)
		r.Header.Set("X-CSRF-Token", a.CSRF)
		r.Header.Set("X-Twitter-Auth-Type", "OAuth2Session")
		r.Header.Set("X-Twitter-Active-User", "yes")
		r.Header.Set("X-Twitter-Client-Language", "en")
		r.Header.Set("Accept", "*/*")
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
		r.Header.Set("Sec-Fetch-Dest", "empty")
		r.Header.Set("Sec-Fetch-Mode", "cors")
		if step == upload {
			r.Header.Set("Sec-Fetch-Site", "cross-site")
		} else {
			r.Header.Set("Sec-Fetch-Site", "same-origin")
		}
		if a.Device != "" {
			r.Header.Set("X-Client-UUID", a.Device)
			r.Header.Set("X-Twitter-Client-DeviceID", a.Device)
		}
		if a.UID != "" {
			r.Header.Set("X-Twitter-Client-User-ID", a.UID)
		}
	} else if !(instagramSend && step == upload) {
		r.Header.Set("X-CSRFToken", a.CSRF)
	}
	resp, err := c.rt.RoundTrip(r)
	if err != nil {
		if step == upload {
			return social.UploadFailed
		}
		return social.Network
	}
	defer resp.Body.Close()
	if onResp != nil {
		onResp(resp)
	}
	got.status = resp.StatusCode
	const maxReply = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil || len(data) > maxReply {
		return step.failure()
	}
	if instagramSend {
		if page := checkURL(resp.Header.Get("Location")); page != "" {
			c.verification = page
			return social.Challenge
		}
	} else if challenge(resp.Header.Get("Location")) {
		return social.Challenge
	}
	jsonData := data
	if instagramSend {
		jsonData = bytes.TrimPrefix(bytes.TrimSpace(data), []byte("for (;;);"))
	}
	var info struct {
		Message      string
		ErrorType    string `json:"error_type"`
		Status       string
		RequireLogin bool `json:"require_login"`
		ErrorCode    int  `json:"error"`
	}
	var flags map[string]json.RawMessage
	if json.Unmarshal(jsonData, &flags) == nil {
		json.Unmarshal(flags["message"], &info.Message)
		json.Unmarshal(flags["error_type"], &info.ErrorType)
		json.Unmarshal(flags["status"], &info.Status)
		json.Unmarshal(flags["require_login"], &info.RequireLogin)
		json.Unmarshal(flags["error"], &info.ErrorCode)
		got.code = errorCode(flags, info.Message, info.ErrorType)
		got.failed = info.Status == "fail"
		if instagramSend {
			if page := instagramCheck(flags); page != "" {
				c.verification = page
				// Contradictory replies cannot establish that the post is missing.
				if step == publish && (info.Status == "ok" || len(flags["media"]) > 0 && string(flags["media"]) != "null") {
					return social.Network
				}
				return social.Challenge
			}
		} else {
			for _, key := range []string{"challenge", "challenge_required", "checkpoint_url", "two_factor_required", "captcha_required"} {
				if value := string(flags[key]); value != "" && value != "false" && value != "null" && value != "\"\"" {
					return social.Challenge
				}
			}
		}
	}
	if a.Service == "x" && len(flags["errors"]) != 0 {
		if e := xError(data, step); e != nil {
			return e
		}
	}
	if instagramSend && flags == nil && resp.StatusCode == http.StatusOK && bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
		got.code = "html"
		c.verification = instagramSite + "/"
		return step.failure()
	}
	if !instagramSend && flags == nil && challenge(string(data)) {
		return social.Challenge
	}
	if challenge(string(flags["error"])) || challenge(string(flags["errors"])) {
		return social.Challenge
	}
	if challenge(info.Message) || challenge(info.ErrorType) {
		return social.Challenge
	}
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403 || info.Message == "login_required" || info.RequireLogin || info.ErrorCode == 1357001 || strings.Contains(resp.Header.Get("Location"), "/login"):
		return social.SignedOut
	case resp.StatusCode == 429:
		return social.RateLimited
	case resp.StatusCode < 200 || resp.StatusCode >= 300 || info.Status == "fail" || info.Status == "error":
		return step.failure()
	}
	// Even a reply with a plausible upload ID is unsafe if it also reports an error.
	for _, key := range []string{"error", "errors"} {
		switch string(flags[key]) {
		case "", "false", "null", "[]", "{}", "\"\"":
		default:
			return step.failure()
		}
	}
	if out == nil && len(jsonData) > 0 && flags == nil {
		return step.failure()
	}
	if out != nil && json.Unmarshal(jsonData, out) != nil {
		return step.failure()
	}
	return nil
}
func challenge(s string) bool {
	lower := strings.ToLower(s)
	for _, key := range []string{"challenge", "checkpoint", "captcha", "two_factor", "two_step", "two-step", "verification_required"} {
		if strings.Contains(lower, key) {
			return true
		}
	}
	return false
}
