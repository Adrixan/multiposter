// Package wordpress publishes photo posts on independent WordPress sites and WordPress.com.
package wordpress

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Adrixan/multiposter/gocore/social"
)

const cloud = "https://public-api.wordpress.com"

type Client struct {
	file social.File
	http social.HTTP
}

func New(path string) (*Client, error) {
	file, err := social.NewFile(path)
	if err != nil {
		return nil, err
	}
	return &Client{file: file}, nil
}

// Blogs with a BlogID were linked with a WordPress.com token before 0.6. They keep
// working, but new ones cannot be added. The token only ever goes to the fixed API host. Site names are display data,
// never the destination of a cloud request. Bind lists to the numeric blog ID.
type site struct {
	Address string
	BlogID  int64
	User    string
	Secret  string
	Plain   bool
}

func (s site) id() string {
	if s.BlogID > 0 {
		return "com/" + strconv.FormatInt(s.BlogID, 10)
	}
	return "site/" + s.Address
}

func (s site) target() social.Group {
	title := s.Address
	if s.BlogID > 0 {
		title += " (WordPress.com)"
	}
	return social.Target(s.id(), title)
}

var (
	hostnameLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	subdirectory  = regexp.MustCompile(`^(/[a-zA-Z0-9_~-][a-zA-Z0-9._~-]*)*$`)
)

func address(input string) (string, error) {
	raw := strings.TrimSpace(input)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || strings.ContainsAny(raw, "?#%") || strings.HasSuffix(u.Host, ":") {
		return "", social.BadInput
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || len(host) > 253 {
		return "", social.BadInput
	}
	for _, label := range strings.Split(host, ".") {
		if !hostnameLabel.MatchString(label) {
			return "", social.BadInput
		}
	}
	path := strings.TrimSuffix(u.Path, "/")
	if !subdirectory.MatchString(path) {
		return "", social.BadInput
	}
	if p := u.Port(); p != "" {
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil || port == 0 {
			return "", social.BadInput
		}
		if port != 443 {
			host += ":" + strconv.FormatUint(port, 10)
		}
	}
	return host + path, nil
}

func (s site) valid() bool {
	addr, err := address(s.Address)
	return err == nil && addr == s.Address && social.Credential(s.Secret) &&
		((s.BlogID > 0 && s.User == "") || (s.BlogID == 0 && social.ValidText(s.User) && !strings.Contains(s.User, ":")))
}

type sites map[string]site

func (c *Client) load() (sites, error) {
	all, err := social.Load(c.file, func(items sites) bool {
		if len(items) == 0 {
			return false
		}
		for id, s := range items {
			if !s.valid() || s.id() != id {
				return false
			}
		}
		return true
	})
	if err == social.SignedOut {
		return sites{}, nil
	}
	return all, err
}

func (c *Client) Linked() (bool, error) {
	all, err := c.load()
	return len(all) > 0, err
}

func (c *Client) Groups() ([]social.Group, error) {
	all, err := c.load()
	if err != nil {
		return nil, err
	}
	result := make([]social.Group, 0, len(all))
	for _, s := range all {
		result = append(result, s.target())
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Title < result[j].Title })
	return result, nil
}

func (c *Client) RemoveSite(id string) error {
	all, err := c.load()
	if err != nil {
		return err
	}
	if _, ok := all[id]; !ok {
		return social.SignedOut
	}
	delete(all, id)
	if len(all) == 0 {
		return c.file.Remove()
	}
	return c.file.Save(all)
}

// Link uses read-only requests. Never probe a different host with a rejected credential.
func (c *Client) Link(ctx context.Context, raw, user, secret string) error {
	addr, err := address(raw)
	if err != nil {
		return err
	}
	all, err := c.load()
	if err != nil {
		return err
	}
	// WordPress displays its generated application passwords in groups of four.
	s := site{Address: addr, User: strings.TrimSpace(user), Secret: strings.ReplaceAll(strings.TrimSpace(secret), " ", "")}
	if !s.valid() {
		return social.BadInput
	}
	err = c.checkUser(ctx, s)
	// Plain permalinks use the same host and credentials but no /wp-json/ rewrite.
	// Discover the route during sign-in only. Never replay a write to try another URL.
	if err == social.ServerUnsupported {
		s.Plain = true
		err = c.checkUser(ctx, s)
	}
	if err == social.SignedOut {
		return social.BadLogin
	}
	if err != nil {
		return err
	}
	all[s.id()] = s
	return c.file.Save(all)
}

func (c *Client) checkUser(ctx context.Context, s site) error {
	data, err := c.call(ctx, s, "users/me?context=edit&_fields=id,capabilities", social.Request{})
	if err != nil {
		return err
	}
	var me struct {
		ID           int64
		Capabilities struct {
			Upload  bool `json:"upload_files"`
			Publish bool `json:"publish_posts"`
		}
	}
	if json.Unmarshal(data, &me) != nil || me.ID <= 0 {
		return social.ServerUnsupported
	}
	if !me.Capabilities.Upload || !me.Capabilities.Publish {
		return social.Rejected
	}
	return nil
}
