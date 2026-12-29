package wordpress

import (
	"context"
	"encoding/json"
	"html"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Adrixan/multiposter/gocore/social"
)

func (c *Client) call(ctx context.Context, s site, route string, req social.Request) ([]byte, error) {
	if s.BlogID > 0 {
		req.URL = cloud + "/wp/v2/sites/" + strconv.FormatInt(s.BlogID, 10) + "/" + route
		req.Bearer = s.Secret
	} else {
		base := "https://" + s.Address
		if s.Plain {
			req.URL = base + "/?rest_route=/wp/v2/" + strings.Replace(route, "?", "&", 1)
		} else {
			req.URL = base + "/wp-json/wp/v2/" + route
		}
		req.BasicUser, req.BasicPassword = s.User, s.Secret
	}
	res, err := c.http.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	if res.Status == 404 {
		return nil, social.ServerUnsupported
	}
	if !res.OK() {
		return nil, res.Failure()
	}
	return res.Data, nil
}

// Preserve plain text even on sites with shortcode plugins enabled.
func markup(src, caption string) string {
	text := strings.ReplaceAll(caption, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.NewReplacer("[", "&#91;", "]", "&#93;", "\n", "<br />").Replace(html.EscapeString(text))
	return `<figure class="wp-block-image"><img src="` + html.EscapeString(src) + `" alt="" /><figcaption>` + text + `</figcaption></figure>`
}

func (c *Client) SendPhoto(ctx context.Context, id, path, caption string) error {
	if strings.TrimSpace(caption) == "" || !utf8.ValidString(caption) || strings.ContainsRune(caption, 0) {
		return social.BadInput
	}
	all, err := c.load()
	if err != nil {
		return err
	}
	s, ok := all[id]
	if !ok {
		return social.SignedOut
	}
	req, err := social.Multipart(path, "file", nil)
	if err != nil {
		return err
	}
	data, err := c.call(ctx, s, "media", req)
	if err != nil {
		return social.BeforePost(err)
	}
	var media struct {
		ID     int64
		Source string `json:"source_url"`
	}
	if json.Unmarshal(data, &media) != nil || media.ID <= 0 {
		return social.ImageRejected
	}
	u, err := url.Parse(media.Source)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || !social.Credential(media.Source) {
		return social.ImageRejected
	}
	// Inline the photo once. Setting featured_media as well would duplicate it in many themes.
	post := map[string]string{"status": "publish", "content": markup(media.Source, caption)}
	data, err = c.call(ctx, s, "posts", social.Request{JSON: post, FinalPost: true})
	if err != nil {
		return err
	}
	var created struct {
		ID     int64
		Status string
	}
	if json.Unmarshal(data, &created) != nil || created.ID <= 0 || created.Status == "" {
		return social.Network
	}
	if created.Status != "publish" {
		return social.Rejected
	}
	return nil
}
