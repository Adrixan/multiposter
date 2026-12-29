// Package mastodon signs in on the server's own page and posts to the signed-in account.
package mastodon

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Adrixan/multiposter/gocore/social"
)

const (
	redirect     = "multiposter://mastodon"
	scope        = "read:accounts write:media write:statuses"
	defaultLimit = 500
)

type Client struct {
	file, pending social.File
	http          social.HTTP
}

func New(path string) (*Client, error) {
	f, err := social.NewFile(path)
	if err != nil {
		return nil, err
	}
	return &Client{file: f, pending: f + ".pending"}, nil
}

var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
var numeric = regexp.MustCompile(`^[0-9]+$`)

func normalize(input string) (string, error) {
	s := strings.TrimSpace(input)
	if strings.HasPrefix(s, "@") {
		user, host, ok := strings.Cut(s[1:], "@")
		if !ok || !social.Credential(user) || strings.ContainsAny(user, "/:?#") || strings.ContainsAny(host, "/:?#") {
			return "", social.BadInput
		}
		s = host
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.User != nil || strings.ContainsAny(s, "?#") || u.EscapedPath() != "" && u.EscapedPath() != "/" {
		return "", social.BadInput
	}
	h := strings.ToLower(u.Host)
	parts := strings.Split(h, ".")
	if len(h) > 253 || len(parts) < 2 || net.ParseIP(h) != nil || strings.HasSuffix(h, ".localhost") || numeric.MatchString(parts[len(parts)-1]) {
		return "", social.BadInput
	}
	for _, part := range parts {
		if !label.MatchString(part) {
			return "", social.BadInput
		}
	}
	return h, nil
}

type application struct {
	Host   string
	ID     string `json:"client_id"`
	Secret string `json:"client_secret"`
}

func (a application) valid() bool {
	host, err := normalize(a.Host)
	return err == nil && a.Host == host && social.Credential(a.ID) && social.Credential(a.Secret)
}

type pending struct {
	App             application
	Verifier, State string
}

func randomValue() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func (c *Client) BeginSignIn(ctx context.Context, server string) (string, error) {
	host, err := normalize(server)
	if err != nil {
		return "", err
	}
	origin := "https://" + host
	r, err := c.http.Do(ctx, social.Request{URL: origin + "/api/v1/apps", JSON: map[string]string{
		"client_name": "Multiposter", "redirect_uris": redirect, "scopes": scope,
	}})
	if err != nil {
		return "", err
	}
	var p pending
	if !r.OK() || json.Unmarshal(r.Data, &p.App) != nil {
		return "", social.ServerUnsupported
	}
	p.App.Host = host
	if !p.App.valid() {
		return "", social.ServerUnsupported
	}
	p.State = randomValue()
	q := url.Values{"client_id": {p.App.ID}, "redirect_uri": {redirect}, "response_type": {"code"}, "scope": {scope}, "state": {p.State}}
	meta, err := c.http.Do(ctx, social.Request{URL: origin + "/.well-known/oauth-authorization-server"})
	if err != nil {
		return "", err
	}
	if meta.Status != 404 {
		var m struct {
			Methods []string `json:"code_challenge_methods_supported"`
		}
		if !meta.OK() || json.Unmarshal(meta.Data, &m) != nil {
			return "", social.ServerUnsupported
		}
		if slices.Contains(m.Methods, "S256") {
			p.Verifier = randomValue()
			digest := sha256.Sum256([]byte(p.Verifier))
			q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(digest[:]))
			q.Set("code_challenge_method", "S256")
		}
	}
	if err := c.pending.Save(p); err != nil {
		return "", err
	}
	return origin + "/oauth/authorize?" + q.Encode(), nil
}

type account struct {
	App                 application
	Token, ID, Username string
	Limit               int
}

func (a account) target() social.Group {
	return social.Target(a.ID+"@"+a.App.Host, "@"+a.Username+"@"+a.App.Host)
}

func (c *Client) load() (account, error) {
	return social.Load(c.file, func(a account) bool {
		return a.App.valid() && social.Credential(a.Token) && social.Credential(a.ID) && social.Credential(a.Username) && a.Limit >= 0
	})
}

// FinishSignIn takes the address that the server's page opened at the end of the sign-in.
func (c *Client) FinishSignIn(ctx context.Context, result string) error {
	fields, ok := strings.CutPrefix(result, redirect+"?")
	q, err := url.ParseQuery(fields)
	code := q.Get("code")
	if !ok || err != nil || !social.Credential(code) {
		return social.CodeInvalid
	}
	p, err := social.Load(c.pending, func(p pending) bool {
		return p.App.valid() && len(p.State) == 43 && (p.Verifier == "" || len(p.Verifier) == 43)
	})
	if err == social.SignedOut {
		return social.CodeInvalid
	}
	if err != nil {
		return err
	}
	if q.Get("state") != p.State {
		return social.CodeInvalid
	}
	origin := "https://" + p.App.Host
	payload := map[string]string{
		"client_id": p.App.ID, "client_secret": p.App.Secret, "redirect_uri": redirect,
		"grant_type": "authorization_code", "code": code, "scope": scope,
	}
	if p.Verifier != "" {
		payload["code_verifier"] = p.Verifier
	}
	r, err := c.http.Do(ctx, social.Request{URL: origin + "/oauth/token", JSON: payload})
	if err != nil {
		return err
	}
	if r.Status == 400 || r.Status == 401 || r.Status == 422 {
		return social.CodeInvalid
	}
	var token struct {
		Access string `json:"access_token"`
	}
	if !r.OK() || json.Unmarshal(r.Data, &token) != nil || !social.Credential(token.Access) {
		return social.Rejected
	}
	r, err = c.http.Do(ctx, social.Request{URL: origin + "/api/v1/accounts/verify_credentials", Bearer: token.Access})
	if err != nil {
		return err
	}
	if !r.OK() {
		return r.Failure()
	}
	var profile struct{ ID, Username string }
	if json.Unmarshal(r.Data, &profile) != nil || !social.Credential(profile.ID) || !social.Credential(profile.Username) {
		return social.Rejected
	}
	a := account{App: p.App, Token: token.Access, ID: profile.ID, Username: profile.Username, Limit: c.limit(ctx, origin)}
	if err := c.file.Save(a); err != nil {
		return err
	}
	return c.pending.Remove()
}

func (c *Client) limit(ctx context.Context, origin string) int {
	r, err := c.http.Do(ctx, social.Request{URL: origin + "/api/v2/instance"})
	var instance struct {
		Configuration struct {
			Statuses struct {
				Max int `json:"max_characters"`
			}
		}
	}
	if err == nil && r.OK() && json.Unmarshal(r.Data, &instance) == nil && instance.Configuration.Statuses.Max > 0 {
		return instance.Configuration.Statuses.Max
	}
	return defaultLimit
}

func (c *Client) CaptionLimit() (int, error) {
	a, err := c.load()
	if err == social.SignedOut || err == nil && a.Limit == 0 {
		return defaultLimit, nil
	}
	return a.Limit, err
}

func (c *Client) Linked() (bool, error) {
	_, err := c.load()
	if err == social.SignedOut {
		return false, nil
	}
	return err == nil, err
}

func (c *Client) Groups() ([]social.Group, error) {
	a, err := c.load()
	if err != nil {
		return nil, err
	}
	return []social.Group{a.target()}, nil
}

func (c *Client) LogOut(ctx context.Context) error {
	a, err := c.load()
	pendingErr := c.pending.Remove()
	if err == nil {
		r, e := c.http.Do(ctx, social.Request{URL: "https://" + a.App.Host + "/oauth/revoke", JSON: map[string]string{
			"client_id": a.App.ID, "client_secret": a.App.Secret, "token": a.Token,
		}})
		if e != nil || !r.OK() {
			err = social.RemoteLogoutFailed
		}
	} else if err == social.SignedOut {
		err = nil
	}
	if pendingErr != nil {
		err = pendingErr
	}
	return c.file.Unlink(err)
}

func (c *Client) SendPhoto(ctx context.Context, id, path, caption string) error {
	a, err := c.load()
	if err != nil {
		return err
	}
	if id != a.target().ID {
		return social.BadInput
	}
	req, err := social.Multipart(path, "file", nil)
	if err != nil {
		return err
	}
	origin := "https://" + a.App.Host
	req.URL, req.Bearer = origin+"/api/v2/media", a.Token
	r, err := c.http.Do(ctx, req)
	if err != nil {
		return social.BeforePost(err)
	}
	if r.Status == 422 {
		return social.ImageRejected
	}
	if !r.OK() {
		return r.Failure()
	}
	var media struct{ ID string }
	if json.Unmarshal(r.Data, &media) != nil || !numeric.MatchString(media.ID) {
		return social.ImageRejected
	}
	for delay := 250 * time.Millisecond; r.Status == 202 || r.Status == 206; delay = min(2*delay, 4*time.Second) {
		if err := social.Pause(ctx, delay); err != nil {
			return social.BeforePost(err)
		}
		r, err = c.http.Do(ctx, social.Request{URL: origin + "/api/v1/media/" + media.ID, Bearer: a.Token})
		if err != nil {
			return social.BeforePost(err)
		}
		if r.Status == 422 {
			return social.ImageRejected
		}
		if !r.OK() {
			return r.Failure()
		}
	}
	if r.Status != 200 {
		return social.ImageRejected
	}
	r, err = c.http.Do(ctx, social.Request{URL: origin + "/api/v1/statuses", Bearer: a.Token, Key: randomValue(), FinalPost: true,
		JSON: map[string]any{"status": caption, "media_ids": []string{media.ID}}})
	if err != nil {
		return err
	}
	if r.Status == 422 && len([]rune(caption)) > a.Limit {
		return social.CaptionTooLong
	}
	if !r.OK() {
		return r.Failure()
	}
	return nil
}
