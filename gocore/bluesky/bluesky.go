// Package bluesky publishes a single JPEG using an AT Protocol app-password session.
package bluesky

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/Adrixan/multiposter/gocore/social"
)

const (
	entry  = "https://bsky.social"
	xrpc   = "/xrpc/com.atproto."
	upload = "repo.uploadBlob"
	create = "repo.createRecord"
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

type session struct {
	DID, Handle, PDS string
	Access           string `json:"accessJwt"`
	Refresh          string `json:"refreshJwt"`
}

func secureEndpoint(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(s, "?#")
}

func valid(s session) bool {
	return strings.HasPrefix(s.DID, "did:") && social.Credential(s.DID) && social.Credential(s.Handle) &&
		secureEndpoint(s.PDS) && social.Credential(s.Access) && social.Credential(s.Refresh)
}

func (c *Client) SignIn(ctx context.Context, identifier, password string) error {
	identifier = strings.TrimPrefix(strings.TrimSpace(identifier), "@")
	if !social.Credential(identifier) || !social.ValidText(password) {
		return social.BadInput
	}
	r, err := c.http.Do(ctx, social.Request{URL: entry + xrpc + "server.createSession", JSON: map[string]string{
		"identifier": identifier, "password": password,
	}})
	if err != nil {
		return err
	}
	if !r.OK() {
		if problem(r).Error == "AuthFactorTokenRequired" {
			return social.TwoFactor
		}
		if r.Status == 400 || r.Status == 401 || r.Status == 403 {
			return social.BadLogin
		}
		return r.Failure()
	}
	var result struct {
		session
		DIDDoc struct {
			Service []struct{ ID, ServiceEndpoint string }
		}
	}
	if json.Unmarshal(r.Data, &result) != nil {
		return social.Rejected
	}
	s := result.session
	s.PDS = entry
	for _, svc := range result.DIDDoc.Service {
		if strings.HasSuffix(svc.ID, "#atproto_pds") && secureEndpoint(svc.ServiceEndpoint) {
			s.PDS = strings.TrimRight(svc.ServiceEndpoint, "/")
			break
		}
	}
	if !valid(s) {
		return social.Rejected
	}
	return c.file.Save(s)
}

func (c *Client) Linked() (bool, error) {
	_, err := social.Load(c.file, valid)
	if err == social.SignedOut {
		return false, nil
	}
	return err == nil, err
}

func (c *Client) Groups() ([]social.Group, error) {
	s, err := social.Load(c.file, valid)
	if err != nil {
		return nil, err
	}
	return []social.Group{social.Target(s.DID, "@"+s.Handle)}, nil
}

func (c *Client) LogOut(ctx context.Context) error {
	s, err := social.Load(c.file, valid)
	if err == social.SignedOut {
		return nil
	}
	if err == nil {
		r, e := c.http.Do(ctx, social.Request{URL: s.PDS + xrpc + "server.deleteSession", Bearer: s.Refresh, Body: []byte{}})
		if e != nil || !r.OK() {
			err = social.RemoteLogoutFailed
		}
	}
	return c.file.Unlink(err)
}

func (c *Client) refresh(ctx context.Context, s *session) error {
	r, err := c.http.Do(ctx, social.Request{URL: s.PDS + xrpc + "server.refreshSession", Bearer: s.Refresh, Body: []byte{}})
	if err != nil {
		return err
	}
	if r.Status >= 400 && r.Status < 500 {
		return social.SignedOut
	}
	if !r.OK() {
		return r.Failure()
	}
	var next session
	if json.Unmarshal(r.Data, &next) != nil || next.DID != s.DID {
		return social.SignedOut
	}
	next.PDS = s.PDS
	if !valid(next) {
		return social.SignedOut
	}
	if err := c.file.Save(next); err != nil {
		return err
	}
	*s = next
	return nil
}

type apiError struct{ Error, Message string }

func problem(r social.Response) apiError {
	var p apiError
	if json.Unmarshal(r.Data, &p) != nil {
		return apiError{}
	}
	return p
}

// A send shares one refresh allowance across the upload and record creation.
type send struct {
	*Client
	session
	refreshed bool
}

func (s *send) call(ctx context.Context, method string, req social.Request) ([]byte, error) {
	req.URL = s.PDS + xrpc + method
	for {
		req.Bearer = s.Access
		r, err := s.http.Do(ctx, req)
		if err != nil {
			if !req.FinalPost {
				err = social.BeforePost(err)
			}
			return nil, err
		}
		if r.OK() {
			return r.Data, nil
		}
		p := problem(r)
		if (r.Status == 400 || r.Status == 401) && p.Error == "ExpiredToken" {
			if s.refreshed {
				return nil, social.SignedOut
			}
			if err := s.refresh(ctx, &s.session); err != nil {
				return nil, social.BeforePost(err)
			}
			s.refreshed = true
			continue
		}
		if r.Status == 400 || r.Status == 422 {
			if p.Error == "InvalidToken" || p.Error == "AuthRequired" {
				return nil, social.SignedOut
			}
			if method == upload || strings.Contains(p.Error, "Blob") {
				return nil, social.ImageRejected
			}
			msg := strings.ToLower(p.Message)
			if strings.Contains(msg, "grapheme") || strings.Contains(msg, "text") || p.Error == "TextTooLong" {
				return nil, social.CaptionTooLong
			}
		}
		return nil, r.Failure()
	}
}

func (c *Client) SendPhoto(ctx context.Context, id, path, caption string) error {
	if len(caption) > 3000 {
		return social.CaptionTooLong
	}
	account, err := social.Load(c.file, valid)
	if err != nil {
		return err
	}
	if account.DID != id {
		return social.BadInput
	}
	photo, err := prepare(ctx, path)
	if err != nil {
		return err
	}
	s := send{Client: c, session: account}
	data, err := s.call(ctx, upload, social.Request{Body: photo.data, ContentType: "image/jpeg"})
	if err != nil {
		return err
	}
	var result struct{ Blob map[string]any }
	if json.Unmarshal(data, &result) != nil || len(result.Blob) == 0 {
		return social.ImageRejected
	}
	const collection = "app.bsky.feed.post"
	record := map[string]any{
		"$type": collection, "text": caption, "createdAt": time.Now().UTC().Format(time.RFC3339Nano),
		"embed": map[string]any{"$type": "app.bsky.embed.images", "images": []any{
			map[string]any{"alt": "", "image": result.Blob, "aspectRatio": map[string]int{"width": photo.width, "height": photo.height}},
		}},
	}
	if facets := detect(caption); len(facets) > 0 {
		record["facets"] = facets
	}
	_, err = s.call(ctx, create, social.Request{FinalPost: true, JSON: map[string]any{
		"repo": id, "collection": collection, "record": record,
	}})
	return err
}
