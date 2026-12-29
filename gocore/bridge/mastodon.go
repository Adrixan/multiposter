package bridge

import (
	"context"

	"github.com/Adrixan/multiposter/gocore/mastodon"
)

type mastodonAPI interface {
	socialAPI
	BeginSignIn(context.Context, string) (string, error)
	FinishSignIn(context.Context, string) error
	CaptionLimit() (int, error)
	LogOut(context.Context) error
}

// Mastodon signs in on the page of the user's own server.
type Mastodon struct {
	api mastodonAPI
	r   *runner
}

func NewMastodon(storePath string) (*Mastodon, error) {
	r := newRunner()
	api, err := socialValue(r, listTimeout, func(context.Context) (*mastodon.Client, error) { return mastodon.New(storePath) })
	if err != nil {
		r.close()
		return nil, err
	}
	return &Mastodon{api, r}, nil
}

func (m *Mastodon) BeginSignIn(server string) (string, error) {
	return socialValue(m.r, loginTimeout, func(ctx context.Context) (string, error) { return m.api.BeginSignIn(ctx, server) })
}
func (m *Mastodon) FinishSignIn(result string) error {
	return socialRun(m.r, loginTimeout, func(ctx context.Context) error { return m.api.FinishSignIn(ctx, result) })
}
func (m *Mastodon) Linked() (bool, error)       { return socialLinked(m.r, m.api) }
func (m *Mastodon) GroupsJSON() (string, error) { return socialGroups(m.r, m.api) }
func (m *Mastodon) CaptionLimit() (int, error) {
	return socialValue(m.r, listTimeout, func(context.Context) (int, error) { return m.api.CaptionLimit() })
}
func (m *Mastodon) SendPhoto(id, jpegPath, caption string) error {
	return socialSend(m.r, m.api, id, jpegPath, caption)
}
func (m *Mastodon) LogOut() error { return socialRun(m.r, loginTimeout, m.api.LogOut) }
func (m *Mastodon) Close()        { m.r.close() }
