package unofficial

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/google/uuid"
)

// The photo-only subset of py3pin's BoardsResource and upload_pin flows.
const (
	pinTool = "/pin-creation-tool/"
	bucket  = "https://pinterest-media-upload.s3-accelerate.amazonaws.com/"
)

type pinterestReply struct {
	Response struct {
		Data   json.RawMessage
		Error  json.RawMessage
		Status string
	} `json:"resource_response"`
	Resource struct{ Options struct{ Bookmarks []string } }
}

func (c *Client) pinResource(ctx context.Context, a account, step stage, action, source string, options object, out any) (string, error) {
	values := url.Values{"source_url": {source}, "data": {encode(object{"options": options, "context": nil})}, "_": {strconv.FormatInt(time.Now().UnixMilli(), 10)}}
	h := make(http.Header)
	h.Set("X-Requested-With", "XMLHttpRequest")
	h.Set("Accept", "application/json")
	h.Set("X-Pinterest-PWS-Handler", "www/[username].js")
	path := "/resource/" + action + "/"
	var body []byte
	var content string
	if strings.HasSuffix(action, "/get") {
		path += "?" + values.Encode()
	} else {
		body = []byte(values.Encode())
		content = form
	}
	var reply pinterestReply
	if err := c.request(ctx, a, step, path, content, body, h, &reply); err != nil {
		return "", err
	}
	result := reply.Response
	if msg := string(result.Error); msg != "" && msg != "null" && msg != "false" {
		if challenge(msg) {
			return "", social.Challenge
		}
		if strings.Contains(strings.ToLower(msg), "login") || strings.Contains(strings.ToLower(msg), "unauthenticated") {
			return "", social.SignedOut
		}
		return "", step.failure()
	}
	if result.Status != "" && result.Status != "success" || json.Unmarshal(result.Data, out) != nil {
		return "", step.failure()
	}
	if bookmarks := reply.Resource.Options.Bookmarks; len(bookmarks) > 0 {
		return bookmarks[0], nil
	}
	return "", nil
}

// boards lists the open boards of the signed-in account with its user name.
func (c *Client) boards(ctx context.Context, a account) (string, []social.Group, error) {
	var me struct{ Username string }
	if _, err := c.pinResource(ctx, a, identify, "UserSettingsResource/get", "/settings/", object{}, &me); err != nil {
		return "", nil, err
	}
	user := me.Username
	if !handles.MatchString(user) || user == "." || user == ".." {
		return "", nil, social.BadLogin
	}
	var mark any
	found := make([]social.Group, 0)
	seen := make(map[string]bool)
	for page := 0; page < 20; page++ {
		opts := object{"page_size": 50, "privacy_filter": "all", "sort": "custom", "username": user, "isPrefetch": false, "include_archived": true,
			"field_set_key": "profile_grid_item", "group_by": "visibility", "redux_normalize_feed": true, "bookmarks": []any{mark}}
		var boards []struct {
			ID       json.Number
			Name     string
			Archived bool `json:"is_archived"`
			Owner    struct{ Username string }
		}
		next, err := c.pinResource(ctx, a, identify, "BoardsResource/get", "/"+user+"/boards/", opts, &boards)
		if err != nil {
			return "", nil, err
		}
		for _, b := range boards {
			id := b.ID.String()
			if b.Archived || seen[id] || !numbers.MatchString(id) || !social.ValidText(b.Name) || b.Owner.Username != "" && !strings.EqualFold(b.Owner.Username, user) {
				continue
			}
			seen[id] = true
			found = append(found, social.Target(id, b.Name))
		}
		if next == "" || next == "-end-" {
			return user, found, nil
		}
		if next == mark {
			break
		}
		mark = next
	}
	return "", nil, social.Rejected
}

type ticket struct {
	ID        json.Number       `json:"upload_id"`
	URL       string            `json:"upload_url"`
	Fields    map[string]string `json:"upload_parameters"`
	Alternate map[string]string `json:"s3_upload_data"`
}

func (c *Client) pin(ctx context.Context, a account, img []byte, text string) error {
	register := object{"url": "/v3/media/uploads/register/batch/", "data": object{"media_info_list": encode([]object{{"id": uuid.NewString(), "media_type": "image-story-pin"}})}}
	var entries map[string]ticket
	if _, err := c.pinResource(ctx, a, upload, "ApiResource/create", pinTool, register, &entries); err != nil {
		return err
	}
	if len(entries) != 1 {
		return social.UploadFailed
	}
	var t ticket
	for _, entry := range entries {
		t = entry
	}
	id := t.ID.String()
	if !numbers.MatchString(id) || t.URL != "" && t.URL != bucket {
		return social.UploadFailed
	}
	if len(t.Fields) == 0 {
		t.Fields = t.Alternate
	}
	if t.Fields["key"] == "" {
		return social.UploadFailed
	}
	if err := c.putPhoto(ctx, t.Fields, img); err != nil {
		return err
	}
	sig, err := c.signature(ctx, a, id)
	if err != nil {
		return err
	}
	opts := object{"board_id": a.UID, "description": text, "link": "", "title": "", "alt_text": "", "section": nil, "upload_id": t.ID,
		"image_signature": sig, "method": "uploaded", "scrape_metric": object{"source": "www_url_scrape"}}
	var pin struct{ ID json.Number }
	if _, err := c.pinResource(ctx, a, publish, "PinResource/create", pinTool, opts, &pin); err != nil {
		return err
	}
	if !numbers.MatchString(pin.ID.String()) {
		return social.Network
	}
	return nil
}

var fieldName = regexp.MustCompile("^[A-Za-z0-9._-]{1,128}$")

func photoForm(fields map[string]string, fileField string, img []byte) (string, []byte, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for k, v := range fields {
		if k == fileField {
			continue
		}
		if !fieldName.MatchString(k) || writer.WriteField(k, v) != nil {
			return "", nil, social.UploadFailed
		}
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="`+fileField+`"; filename="photo.jpg"`)
	h.Set("Content-Type", "image/jpeg")
	part, err := writer.CreatePart(h)
	if err != nil {
		return "", nil, social.UploadFailed
	}
	if _, err = part.Write(img); err != nil || writer.Close() != nil {
		return "", nil, social.UploadFailed
	}
	return writer.FormDataContentType(), buf.Bytes(), nil
}

// Separate origin. Neither cookies nor the account CSRF value belong on this request.
func (c *Client) putPhoto(ctx context.Context, fields map[string]string, img []byte) error {
	content, data, err := photoForm(fields, "file", img)
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, bucket, bytes.NewReader(data))
	if err != nil {
		return social.UploadFailed
	}
	r.GetBody = nil
	r.Header.Set("Content-Type", content)
	r.Header.Set("Origin", services["pinterest"].origin)
	r.Header.Set("Referer", services["pinterest"].origin+"/")
	resp, err := c.rt.RoundTrip(r)
	if err != nil {
		return social.UploadFailed
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 201 && resp.StatusCode != 204 {
		return social.UploadFailed
	}
	return nil
}
func (c *Client) signature(ctx context.Context, a account, id string) (string, error) {
	for poll := 0; poll < 12; poll++ {
		var data map[string]json.RawMessage
		if _, err := c.pinResource(ctx, a, upload, "VIPResource/get", pinTool, object{"upload_ids": []string{id}}, &data); err != nil {
			return "", err
		}
		if nested, ok := data[id]; ok {
			data = nil
			if json.Unmarshal(nested, &data) != nil {
				return "", social.UploadFailed
			}
		}
		var status, sig string
		json.Unmarshal(data["status"], &status)
		json.Unmarshal(data["signature"], &sig)
		switch status {
		case "", "succeeded", "success":
			if social.Credential(sig) {
				return sig, nil
			}
			return "", social.UploadFailed
		case "pending", "processing", "in_progress":
			if social.Pause(ctx, 2*time.Second) != nil {
				return "", social.UploadFailed
			}
		default:
			return "", social.UploadFailed
		}
	}
	return "", social.UploadFailed
}
