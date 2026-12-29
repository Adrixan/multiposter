package bridge

import (
	"context"
	"encoding/json"

	"github.com/Adrixan/multiposter/gocore/discord"
	"github.com/Adrixan/multiposter/gocore/social"
)

type discordAPI interface {
	socialAPI
	AddWebhook(context.Context, string, string) (social.Group, error)
	RenameWebhook(string, string) error
	RemoveWebhook(string) error
}

// Discord stores named incoming webhooks locally.
type Discord struct {
	api discordAPI
	r   *runner
}

func NewDiscord(storePath string) (*Discord, error) {
	r := newRunner()
	api, err := socialValue(r, listTimeout, func(context.Context) (*discord.Client, error) { return discord.New(storePath) })
	if err != nil {
		r.close()
		return nil, err
	}
	return &Discord{api, r}, nil
}

func (d *Discord) AddWebhook(url, name string) (string, error) {
	return socialValue(d.r, loginTimeout, func(ctx context.Context) (string, error) {
		group, err := d.api.AddWebhook(ctx, url, name)
		if err != nil {
			return "", err
		}
		data, err := json.Marshal(group)
		if err != nil {
			return "", social.Rejected
		}
		return string(data), nil
	})
}
func (d *Discord) RenameWebhook(id, name string) error {
	return socialRun(d.r, listTimeout, func(context.Context) error { return d.api.RenameWebhook(id, name) })
}
func (d *Discord) RemoveWebhook(id string) error {
	return socialRun(d.r, listTimeout, func(context.Context) error { return d.api.RemoveWebhook(id) })
}
func (d *Discord) Linked() (bool, error)       { return socialLinked(d.r, d.api) }
func (d *Discord) GroupsJSON() (string, error) { return socialGroups(d.r, d.api) }
func (d *Discord) SendPhoto(id, jpegPath, caption string) error {
	return socialSend(d.r, d.api, id, jpegPath, caption)
}
func (d *Discord) Close() { d.r.close() }
