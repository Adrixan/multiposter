package bridge

import (
	"context"

	"github.com/Adrixan/multiposter/gocore/bluesky"
)

type blueskyAPI interface {
	socialAPI
	SignIn(context.Context, string, string) error
	LogOut(context.Context) error
}

// Bluesky exposes the account's own profile as a single photo target.
type Bluesky struct {
	api blueskyAPI
	r   *runner
}

func NewBluesky(storePath string) (*Bluesky, error) {
	r := newRunner()
	api, err := socialValue(r, listTimeout, func(context.Context) (*bluesky.Client, error) { return bluesky.New(storePath) })
	if err != nil {
		r.close()
		return nil, err
	}
	return &Bluesky{api, r}, nil
}

func (b *Bluesky) SignIn(identifier, appPassword string) error {
	return socialRun(b.r, loginTimeout, func(ctx context.Context) error { return b.api.SignIn(ctx, identifier, appPassword) })
}
func (b *Bluesky) Linked() (bool, error)       { return socialLinked(b.r, b.api) }
func (b *Bluesky) GroupsJSON() (string, error) { return socialGroups(b.r, b.api) }
func (b *Bluesky) SendPhoto(id, jpegPath, caption string) error {
	return socialSend(b.r, b.api, id, jpegPath, caption)
}
func (b *Bluesky) LogOut() error { return socialRun(b.r, loginTimeout, b.api.LogOut) }
func (b *Bluesky) Close()        { b.r.close() }
