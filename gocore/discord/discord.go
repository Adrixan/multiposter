// Package discord manages a local collection of incoming channel webhooks.
package discord

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Adrixan/multiposter/gocore/social"
)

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

type webhook struct{ ID, Token, Name string }

var hookPath = regexp.MustCompile(`^/api/(?:v[0-9]+/)?webhooks/([0-9]+)/([A-Za-z0-9._-]+)$`)

func parse(raw string) (webhook, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil {
		return webhook{}, social.BadInput
	}
	switch strings.ToLower(u.Host) {
	case "discord.com", "discordapp.com", "ptb.discord.com", "canary.discord.com":
	default:
		return webhook{}, social.BadInput
	}
	m := hookPath.FindStringSubmatch(u.EscapedPath())
	if m == nil || m[2] == "." || m[2] == ".." {
		return webhook{}, social.BadInput
	}
	return webhook{ID: m[1], Token: m[2]}, nil
}

func (h webhook) endpoint() string {
	return "https://discord.com/api/v10/webhooks/" + h.ID + "/" + h.Token
}

type collection map[string]webhook

func (c *Client) hooks() (collection, error) {
	hooks, err := social.Load(c.file, func(items collection) bool {
		if len(items) == 0 {
			return false
		}
		for id, h := range items {
			parsed, err := parse(h.endpoint())
			if err != nil || h.ID != id || parsed.ID != id || parsed.Token != h.Token || !social.ValidText(h.Name) {
				return false
			}
		}
		return true
	})
	if err == social.SignedOut {
		return collection{}, nil
	}
	return hooks, err
}

func (c *Client) Linked() (bool, error) {
	hooks, err := c.hooks()
	return len(hooks) > 0, err
}

func (c *Client) Groups() ([]social.Group, error) {
	hooks, err := c.hooks()
	if err != nil {
		return nil, err
	}
	groups := make([]social.Group, 0, len(hooks))
	for _, h := range hooks {
		groups = append(groups, social.Target(h.ID, h.Name))
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Title == groups[j].Title {
			return groups[i].ID < groups[j].ID
		}
		return groups[i].Title < groups[j].Title
	})
	return groups, nil
}

func (c *Client) call(ctx context.Context, req social.Request) ([]byte, error) {
	r, err := c.http.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	if r.Status == 401 || r.Status == 404 {
		return nil, social.WebhookGone
	}
	if !r.OK() {
		return nil, r.Failure()
	}
	return r.Data, nil
}

func (c *Client) AddWebhook(ctx context.Context, raw, name string) (social.Group, error) {
	var zero social.Group
	h, err := parse(raw)
	if err != nil {
		return zero, err
	}
	hooks, err := c.hooks()
	if err != nil {
		return zero, err
	}
	data, err := c.call(ctx, social.Request{URL: h.endpoint()})
	if err != nil {
		return zero, err
	}
	var info struct{ ID, Name string }
	if json.Unmarshal(data, &info) != nil || info.ID != h.ID {
		return zero, social.Rejected
	}
	h.Name = strings.TrimSpace(name)
	if h.Name == "" {
		h.Name = strings.TrimSpace(info.Name)
	}
	if !social.ValidText(h.Name) {
		return zero, social.BadInput
	}
	hooks[h.ID] = h
	if err := c.file.Save(hooks); err != nil {
		return zero, err
	}
	return social.Target(h.ID, h.Name), nil
}

func (c *Client) RenameWebhook(id, name string) error {
	name = strings.TrimSpace(name)
	if !social.ValidText(name) {
		return social.BadInput
	}
	hooks, err := c.hooks()
	if err != nil {
		return err
	}
	h, ok := hooks[id]
	if !ok {
		return social.WebhookGone
	}
	h.Name = name
	hooks[id] = h
	return c.file.Save(hooks)
}

func (c *Client) RemoveWebhook(id string) error {
	hooks, err := c.hooks()
	if err != nil {
		return err
	}
	if _, ok := hooks[id]; !ok {
		return social.WebhookGone
	}
	delete(hooks, id)
	if len(hooks) == 0 {
		return c.file.Remove()
	}
	return c.file.Save(hooks)
}

func (c *Client) SendPhoto(ctx context.Context, id, path, caption string) error {
	if utf8.RuneCountInString(caption) > 2000 {
		return social.CaptionTooLong
	}
	hooks, err := c.hooks()
	if err != nil {
		return err
	}
	h, ok := hooks[id]
	if !ok {
		return social.WebhookGone
	}
	req, err := social.Multipart(path, "files[0]", map[string]any{
		"content": caption, "allowed_mentions": map[string]any{"parse": []string{}},
	})
	if err != nil {
		return err
	}
	req.URL = h.endpoint() + "?wait=true"
	req.FinalPost = true
	_, err = c.call(ctx, req)
	return err
}
