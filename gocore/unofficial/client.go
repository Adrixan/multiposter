// Package unofficial implements the single-photo flows credited in LICENSES.txt.
package unofficial

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/google/uuid"
)

type Client struct {
	file         social.File
	service      string
	rt           http.RoundTripper
	verification string
}

func New(path, service string) (*Client, error) {
	if _, ok := services[service]; !ok {
		return nil, social.BadInput
	}
	f, err := social.NewFile(path)
	if err != nil {
		return nil, err
	}
	return &Client{file: f, service: service, rt: &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 65536}}, nil
}

type account struct {
	Service, Label, Key, CSRF, UID, Facebook, Device, Bearer string
	// Optional, issued by Instagram on the sign-in page. Old sessions lack them.
	MID      string `json:",omitempty"`
	IGDevice string `json:",omitempty"`
	DATR     string `json:",omitempty"`
}

type accounts map[string]account

var numbers = regexp.MustCompile("^[1-9][0-9]{0,29}$")
var handles = regexp.MustCompile("^[A-Za-z0-9._-]{1,80}$")
var services = map[string]struct {
	cookie, csrf, origin string
	limit                int
}{
	"threads":   {"sessionid", "csrftoken", "https://www.threads.com", 500},
	"pinterest": {"_pinterest_sess", "csrftoken", "https://www.pinterest.com", 500},
	"x":         {"auth_token", "ct0", "https://x.com", 280},
	"instagram": {"sessionid", "csrftoken", "https://i.instagram.com", 2200},
}

func (a account) id() string {
	id := a.Service + "-" + a.UID
	if a.Facebook != "" {
		id += "-fb-" + a.Facebook
	}
	return id
}

func validValue(s string) bool {
	return len(s) <= 16384 && social.Credential(s) && (&http.Cookie{Name: "value", Value: s}).Valid() == nil
}

func (c *Client) valid(all accounts) bool {
	for id, a := range all {
		if a.Service != c.service || id != a.id() || !numbers.MatchString(a.UID) || !social.ValidText(a.Label) || !validValue(a.Key) || !validValue(a.CSRF) {
			return false
		}
		if a.Service == "x" && !validValue(a.Bearer) || a.Service != "x" && a.Bearer != "" {
			return false
		}
		if a.Facebook != "" && (a.Service != "instagram" || !numbers.MatchString(a.Facebook)) {
			return false
		}
		for _, value := range []string{a.MID, a.IGDevice, a.DATR} {
			if value != "" && (a.Service != "instagram" || !validValue(value)) {
				return false
			}
		}
		if _, err := uuid.Parse(a.Device); err != nil {
			return false
		}
	}
	return len(all) > 0
}

func (c *Client) load() (accounts, error) {
	m, err := social.Load(c.file, c.valid)
	if err == social.SignedOut {
		return accounts{}, nil
	}
	return m, err
}

func (c *Client) Linked() (bool, error) { m, e := c.load(); return len(m) > 0, e }
func (c *Client) Groups() ([]social.Group, error) {
	m, e := c.load()
	groups := make([]social.Group, 0, len(m))
	for id, a := range m {
		groups = append(groups, social.Target(id, a.Label))
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })
	return groups, e
}
func (c *Client) Remove(id string) error {
	m, e := c.load()
	if e != nil {
		return e
	}
	delete(m, id)
	if len(m) == 0 {
		return c.file.Remove()
	}
	return c.file.Save(m)
}

// parse accepts only the service's own fields, never a browser cookie jar.
func (c *Client) parse(session string) (account, error) {
	spec := services[c.service]
	a := account{Service: c.service, Device: uuid.NewString()}
	if len(session) > 32768 || !social.ValidText(session) {
		return a, social.BadInput
	}
	for _, p := range strings.Split(session, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
		if !ok || !validValue(v) {
			return a, social.BadInput
		}
		switch {
		case k == spec.cookie && a.Key == "":
			a.Key = v
		case k == spec.csrf && a.CSRF == "":
			a.CSRF = v
		case c.service == "instagram" && k == "mid" && a.MID == "":
			a.MID = v
		case c.service == "instagram" && k == "ig_did" && a.IGDevice == "":
			a.IGDevice = v
		case c.service == "instagram" && k == "datr" && a.DATR == "":
			a.DATR = v
		default:
			return a, social.BadInput
		}
	}
	if a.Key == "" || a.CSRF == "" {
		return a, social.BadInput
	}
	switch c.service {
	case "x":
		a.Bearer = xWebClient
	case "threads", "instagram":
		// Both sessions start with the numeric account ID, as in SessionAuth of threads-api-python.
		uid, rest, ok := strings.Cut(a.Key, "%3A")
		if !ok || rest == "" || !numbers.MatchString(uid) {
			return a, social.BadInput
		}
		a.UID = uid
	}
	return a, nil
}

// Choices lists what a signed-in account can post to if one sign-in offers several
// destinations. An empty list means that Link needs no choice. Nothing is saved.
func (c *Client) Choices(ctx context.Context, session string) ([]social.Group, error) {
	a, err := c.parse(session)
	if err != nil {
		return nil, err
	}
	switch c.service {
	case "pinterest":
		_, boards, err := c.boards(ctx, a)
		if err == nil && len(boards) == 0 {
			err = social.NoDestination
		}
		return boards, err
	case "instagram":
		return c.audiences(ctx, a)
	}
	return nil, nil
}

// Link checks the session and saves it with the ID of one of its Choices, or "".
func (c *Client) Link(ctx context.Context, session, choice string) error {
	a, err := c.parse(session)
	if err != nil {
		return err
	}
	m, err := c.load()
	if err != nil {
		return err
	}
	if choice != "" && (c.service == "x" || c.service == "threads") {
		return social.BadInput
	}
	switch c.service {
	case "x":
		uid, user, err := c.xIdentity(ctx, &a)
		if err != nil {
			return err
		}
		a.UID, a.Label = uid, "X · @"+user
	case "pinterest":
		user, boards, err := c.boards(ctx, a)
		if err != nil {
			return err
		}
		for _, b := range boards {
			if b.ID == choice {
				a.UID, a.Label = b.ID, "Pinterest · @"+user+" · "+b.Title
			}
		}
	case "threads":
		a.Label = "Threads"
		// The service names no account here. Tell a second one apart by its ID.
		for _, old := range m {
			if old.UID != a.UID {
				a.Label = "Threads · " + a.UID
			}
		}
	case "instagram":
		user, err := c.instagramUser(ctx, a)
		if err != nil {
			return err
		}
		a.Label = "Instagram · @" + user
		if choice != "" && choice != alone {
			a.Facebook = choice
			a.Label += " + Facebook"
		}
		// A saved list must never silently acquire a Facebook destination.
		for id, old := range m {
			if old.UID == a.UID && id != a.id() {
				return social.DestinationConflict
			}
		}
	}
	m[a.id()] = a
	if !c.valid(m) {
		return social.BadInput
	}
	return c.file.Save(m)
}

func (c *Client) SendPhoto(ctx context.Context, id, path, text string) error {
	c.verification = ""
	m, err := c.load()
	if err != nil {
		return err
	}
	a, ok := m[id]
	if !ok {
		return social.SignedOut
	}
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return social.BadInput
	}
	length := utf8.RuneCountInString(text)
	if a.Service == "x" {
		length = xLength(text)
	}
	if length > services[a.Service].limit {
		return social.CaptionTooLong
	}
	f, err := os.Open(path)
	if err != nil {
		return social.ImageRejected
	}
	defer f.Close()
	const maxSize = 16 << 20
	b, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	cfg, decErr := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || len(b) > maxSize || decErr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return social.ImageRejected
	}
	switch a.Service {
	case "x":
		return c.xPhoto(ctx, a, b, text)
	case "pinterest":
		return c.pin(ctx, a, b, text)
	case "instagram":
		framed, width, height, err := frame(b, cfg.Width, cfg.Height)
		if err != nil {
			return err
		}
		return c.meta(ctx, a, framed, text, width, height)
	case "threads":
		return c.meta(ctx, a, b, text, cfg.Width, cfg.Height)
	}
	return social.BadInput
}

type object = map[string]any

func encode(v any) string { b, _ := json.Marshal(v); return string(b) }
