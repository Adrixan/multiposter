package bridge

import (
	"context"
	"github.com/Adrixan/multiposter/gocore/unofficial"
)

// PhotoNetwork binds a single service to its private account file.
type PhotoNetwork struct {
	api *unofficial.Client
	r   *runner
}

func NewPhotoNetwork(storePath, service string) (*PhotoNetwork, error) {
	api, err := unofficial.New(storePath, service)
	if err != nil {
		return nil, err
	}
	return &PhotoNetwork{api, newRunner()}, nil
}

// ChoicesJSON lists the destinations of a fresh sign-in, or [] if there is nothing to choose.
func (n *PhotoNetwork) ChoicesJSON(session string) (string, error) {
	return socialValue(n.r, loginTimeout, func(ctx context.Context) (string, error) {
		choices, err := n.api.Choices(ctx, session)
		if err != nil {
			return "", err
		}
		return groupsJSON(choices)
	})
}
func (n *PhotoNetwork) Link(session, choice string) error {
	return socialRun(n.r, loginTimeout, func(ctx context.Context) error { return n.api.Link(ctx, session, choice) })
}
func (n *PhotoNetwork) Remove(id string) error {
	return socialRun(n.r, listTimeout, func(context.Context) error { return n.api.Remove(id) })
}
func (n *PhotoNetwork) Linked() (bool, error)       { return socialLinked(n.r, n.api) }
func (n *PhotoNetwork) GroupsJSON() (string, error) { return socialGroups(n.r, n.api) }
func (n *PhotoNetwork) SendPhoto(id, jpegPath, caption string) error {
	return socialSend(n.r, n.api, id, jpegPath, caption)
}
func (n *PhotoNetwork) Close() { n.r.close() }

func (n *PhotoNetwork) VerificationPage() (string, error) {
	return socialValue(n.r, listTimeout, func(context.Context) (string, error) { return n.api.VerificationPage(), nil })
}
func (n *PhotoNetwork) InstagramCookies(id string) (string, error) {
	return socialValue(n.r, listTimeout, func(context.Context) (string, error) { return n.api.InstagramCookies(id) })
}
func (n *PhotoNetwork) RefreshInstagram(id, session string) error {
	return socialRun(n.r, loginTimeout, func(ctx context.Context) error { return n.api.RefreshInstagram(ctx, id, session) })
}
