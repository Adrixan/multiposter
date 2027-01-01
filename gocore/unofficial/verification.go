package unofficial

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/Adrixan/multiposter/gocore/social"
)

// Only website routes. A private API path is not a page a person can visit.
var checkPath = regexp.MustCompile(`^/(challenge|checkpoint|accounts/login/two_factor|accounts/confirm_email|auth_platform/codeentry)(/[a-zA-Z0-9_=-]+)*/?$`)

func checkURL(raw string) string {
	if len(raw) > 4096 || strings.ContainsAny(raw, "\\\r\n\t#") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || u.RawPath != "" || !checkPath.MatchString(u.Path) {
		return ""
	}
	switch {
	case strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//"):
	case u.Scheme == "https" && (u.Host == "www.instagram.com" || u.Host == "instagram.com" || u.Host == "i.instagram.com"):
	default:
		return ""
	}
	return instagramSite + u.RequestURI()
}

func instagramCheck(flags map[string]json.RawMessage) string {
	var checkpoint string
	json.Unmarshal(flags["checkpoint_url"], &checkpoint)
	var nested struct {
		URL     string
		APIPath string `json:"api_path"`
	}
	json.Unmarshal(flags["challenge"], &nested)
	for _, raw := range []string{checkpoint, nested.URL, nested.APIPath} {
		if page := checkURL(raw); page != "" {
			return page
		}
	}
	for _, key := range []string{
		"challenge", "challenge_required", "checkpoint_url", "checkpoint_required",
		"two_factor_required", "captcha_required", "verification_required",
	} {
		switch string(flags[key]) {
		case "", "false", "null", `""`, "{}", "[]", "0":
		default:
			return instagramSite + "/"
		}
	}
	return ""
}

// VerificationPage is transient and never part of a diagnostic or the account store.
func (c *Client) VerificationPage() string { return c.verification }

func (c *Client) InstagramCookies(id string) (string, error) {
	m, err := c.load()
	if err != nil {
		return "", err
	}
	a, ok := m[id]
	if !ok || c.service != "instagram" {
		return "", social.SignedOut
	}
	pairs := []string{"sessionid=" + a.Key, "csrftoken=" + a.CSRF, "ds_user_id=" + a.UID}
	if a.MID != "" {
		pairs = append(pairs, "mid="+a.MID)
	}
	if a.IGDevice != "" {
		pairs = append(pairs, "ig_did="+a.IGDevice)
	}
	if a.DATR != "" {
		pairs = append(pairs, "datr="+a.DATR)
	}
	return strings.Join(pairs, "; "), nil
}

// A check cannot create a new destination or alter its Facebook audience. Never replay a send here.
func (c *Client) RefreshInstagram(ctx context.Context, id, session string) error {
	m, err := c.load()
	if err != nil {
		return err
	}
	old, ok := m[id]
	if !ok || c.service != "instagram" {
		return social.SignedOut
	}
	a, err := c.parse(session)
	if err != nil {
		return err
	}
	if a.UID != old.UID {
		return social.BadLogin
	}
	a.Device, a.Facebook, a.Label = old.Device, old.Facebook, old.Label
	if _, err = c.instagramUser(ctx, a); err != nil {
		return err
	}
	m[id] = a
	return c.file.Save(m)
}
