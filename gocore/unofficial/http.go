package unofficial

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/Adrixan/multiposter/gocore/social"
)

const form = "application/x-www-form-urlencoded; charset=UTF-8"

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

// No redirects, proxies, retry or cookie jar. A lost final response is uncertain.
func (c *Client) request(ctx context.Context, a account, step stage, path, content string, body []byte, h http.Header, out any) error {
	spec := services[a.Service]
	if a.Service != c.service || !strings.HasPrefix(path, "/") {
		return social.BadInput
	}
	method := "GET"
	if body != nil {
		method = "POST"
	}
	origin := spec.origin
	if a.Service == "x" && step == upload {
		origin = "https://upload.twitter.com"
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
	r.Header.Set("User-Agent", "Multiposter")
	r.Header.Set("Origin", spec.origin)
	r.Header.Set("Referer", spec.origin+"/")
	r.AddCookie(&http.Cookie{Name: spec.cookie, Value: a.Key})
	r.AddCookie(&http.Cookie{Name: spec.csrf, Value: a.CSRF})
	if a.Service == "threads" {
		r.AddCookie(&http.Cookie{Name: "ds_user_id", Value: a.UID})
	}
	if a.Service == "x" {
		r.Header.Set("Authorization", "Bearer "+a.Bearer)
		r.Header.Set("X-CSRF-Token", a.CSRF)
		r.Header.Set("X-Twitter-Auth-Type", "OAuth2Session")
	} else {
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
	const maxReply = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil || len(data) > maxReply {
		return step.failure()
	}
	if challenge(resp.Header.Get("Location")) {
		return social.Challenge
	}
	var info struct{ Message, ErrorType, Status string }
	var flags map[string]json.RawMessage
	if json.Unmarshal(data, &flags) == nil {
		json.Unmarshal(flags["message"], &info.Message)
		json.Unmarshal(flags["error_type"], &info.ErrorType)
		json.Unmarshal(flags["status"], &info.Status)
		for _, key := range []string{"challenge", "challenge_required", "checkpoint_url", "two_factor_required", "captcha_required"} {
			if value := string(flags[key]); value != "" && value != "false" && value != "null" && value != "\"\"" {
				return social.Challenge
			}
		}
	}
	if a.Service == "x" && len(flags["errors"]) != 0 {
		if e := xError(data, step); e != nil {
			return e
		}
	}
	if flags == nil && challenge(string(data)) {
		return social.Challenge
	}
	if challenge(string(flags["error"])) || challenge(string(flags["errors"])) {
		return social.Challenge
	}
	if challenge(info.Message) || challenge(info.ErrorType) {
		return social.Challenge
	}
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403 || info.Message == "login_required" || strings.Contains(resp.Header.Get("Location"), "/login"):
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
	if out == nil && len(data) > 0 && flags == nil {
		return step.failure()
	}
	if out != nil && json.Unmarshal(data, out) != nil {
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
