package bridge

import (
	"context"

	"github.com/Adrixan/multiposter/gocore/wordpress"
)

// WordPress manages the linked blogs.
type WordPress struct {
	api *wordpress.Client
	r   *runner
}

func NewWordPress(storePath string) (*WordPress, error) {
	api, err := wordpress.New(storePath)
	if err != nil {
		return nil, err
	}
	return &WordPress{api, newRunner()}, nil
}
func (w *WordPress) Link(address, user, secret string) error {
	return socialRun(w.r, loginTimeout, func(ctx context.Context) error { return w.api.Link(ctx, address, user, secret) })
}

// BeginSignIn returns the page on which the blog itself asks for the user's password.
func (w *WordPress) BeginSignIn(address string) (string, error) {
	return socialValue(w.r, loginTimeout, func(ctx context.Context) (string, error) { return w.api.BeginSignIn(ctx, address) })
}

// FinishSignIn takes the address that page opened at the end.
func (w *WordPress) FinishSignIn(address, result string) error {
	return socialRun(w.r, loginTimeout, func(ctx context.Context) error { return w.api.FinishSignIn(ctx, address, result) })
}
func (w *WordPress) RemoveSite(id string) error {
	return socialRun(w.r, listTimeout, func(context.Context) error { return w.api.RemoveSite(id) })
}
func (w *WordPress) Linked() (bool, error)       { return socialLinked(w.r, w.api) }
func (w *WordPress) GroupsJSON() (string, error) { return socialGroups(w.r, w.api) }
func (w *WordPress) SendPhoto(id, jpegPath, caption string) error {
	return socialSend(w.r, w.api, id, jpegPath, caption)
}
func (w *WordPress) Close() { w.r.close() }
