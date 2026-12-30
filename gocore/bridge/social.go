package bridge

import (
	"context"
	"time"

	"github.com/Adrixan/multiposter/gocore/social"
)

// SocialFailure returns the stable reason from a social client exception, or "".
func SocialFailure(message string) string { return social.Token(message) }

// SocialDetail returns the short error code of a social client exception, or "".
func SocialDetail(message string) string { return social.Detail(message) }

type socialAPI interface {
	Linked() (bool, error)
	Groups() ([]social.Group, error)
	SendPhoto(context.Context, string, string, string) error
}

func socialRun(r *runner, d time.Duration, fn func(context.Context) error) error {
	err := r.run(d, fn)
	// runner adds an explanatory deadline prefix. Keep only the typed reason
	// at the mobile boundary, including local unlink failures on a deadline.
	return social.Typed(err)
}

func socialValue[T any](r *runner, d time.Duration, fn func(context.Context) (T, error)) (T, error) {
	var result T
	err := socialRun(r, d, func(ctx context.Context) error {
		var err error
		result, err = fn(ctx)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

func socialGroups(r *runner, api socialAPI) (string, error) {
	return socialValue(r, listTimeout, func(context.Context) (string, error) {
		groups, err := api.Groups()
		if err != nil {
			return "", err
		}
		return groupsJSON(groups)
	})
}

func socialLinked(r *runner, api socialAPI) (bool, error) {
	return socialValue(r, listTimeout, func(context.Context) (bool, error) { return api.Linked() })
}

func socialSend(r *runner, api socialAPI, id, path, caption string) error {
	return socialRun(r, sendTimeout, func(ctx context.Context) error { return api.SendPhoto(ctx, id, path, caption) })
}
