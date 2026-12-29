package bridge

import (
	"context"
	"errors"
	"time"

	"github.com/Adrixan/multiposter/gocore/signal"
)

// signalWaitTimeout bounds WaitLinked: the link address expires after about a minute, the library
// closes its provisioning socket after two.
const signalWaitTimeout = 150 * time.Second

// signalAPI is the part of signal.Client the bridge uses; tests replace it with a fake.
type signalAPI interface {
	Linked() (bool, error)
	StartLink(ctx context.Context) (string, error)
	WaitLinked(ctx context.Context) error
	Groups(ctx context.Context) ([]signal.Group, error)
	SendPhoto(ctx context.Context, id, path, caption string) error
	LogOut(ctx context.Context) error
	Close() error
}

// Signal wraps a Signal linked-device client for the app. Linking needs the phone's own Signal app to
// scan the QR code from a second screen; see docs/signal.md.
type Signal struct {
	api signalAPI
	r   *runner
}

// NewSignal opens (or creates) the store at dbPath in app storage. deviceName is shown under
// Signal > Settings > Linked devices. It does not connect.
func NewSignal(dbPath, deviceName string) (*Signal, error) {
	r := newRunner()
	var c *signal.Client
	err := r.run(listTimeout, func(ctx context.Context) error {
		var err error
		c, err = signal.New(ctx, signal.Config{DBPath: dbPath, DeviceName: deviceName})
		return err
	})
	if err != nil {
		r.close()
		return nil, err
	}
	return &Signal{api: c, r: r}, nil
}

// Linked reports whether the store holds a linked device. A damaged store is an error (token "store"),
// never "not linked".
func (s *Signal) Linked() (bool, error) {
	return signalValue(s.r, listTimeout, func(context.Context) (bool, error) { return s.api.Linked() })
}

// LinkURL starts a linking attempt and returns the sgnl://linkdevice address for a QR code. The phone's
// own Signal app must scan it from a second screen within about a minute. Call WaitLinked next; a new
// LinkURL cancels the earlier attempt.
func (s *Signal) LinkURL() (string, error) {
	return signalValue(s.r, loginTimeout, func(ctx context.Context) (string, error) { return s.api.StartLink(ctx) })
}

// WaitLinked blocks until the phone confirmed the link, the attempt failed or the address expired;
// Close ends it early. SignalFailure names the reason.
func (s *Signal) WaitLinked() error {
	return signalRun(s.r, signalWaitTimeout, func(ctx context.Context) error { return s.api.WaitLinked(ctx) })
}

// GroupsJSON returns the groups and chats the account can post to as a JSON array of
// {"id","title","kind"} (kind is "group" or "chat").
func (s *Signal) GroupsJSON() (string, error) {
	return signalValue(s.r, listTimeout, func(ctx context.Context) (string, error) {
		groups, err := s.api.Groups(ctx)
		if err != nil {
			return "", err
		}
		return groupsJSON(groups)
	})
}

// SendPhoto posts the JPEG at path with caption to the group or chat id. Token "partial": some
// recipients missed it; token "maybe_delivered": it may already be delivered, check Signal before
// repeating.
func (s *Signal) SendPhoto(id, path, caption string) error {
	return signalRun(s.r, sendTimeout, func(ctx context.Context) error { return s.api.SendPhoto(ctx, id, path, caption) })
}

// LogOut removes the device on Signal's side and deletes the store. The local store is gone even when
// it fails with token "remote_logout_failed"; create a new Signal object to link again.
func (s *Signal) LogOut() error {
	return signalRun(s.r, loginTimeout, func(ctx context.Context) error { return s.api.LogOut(ctx) })
}

// Close cancels a running call and releases the store; the object is unusable afterwards.
func (s *Signal) Close() error {
	s.r.close()
	s.r.mu.Lock()
	defer s.r.mu.Unlock()
	return s.api.Close()
}

// SignalFailure returns the stable reason token from a failed call, or "" for other errors:
// bad_input, not_linked, already_linked, store, closed, timeout, network, upload, send, partial,
// maybe_delivered, remote_logout_failed, link_expired, link_canceled, link_network, link_rejected,
// link_outdated, link_unknown.
func SignalFailure(message string) string { return signal.Token(message) }

func signalRun(r *runner, d time.Duration, fn func(context.Context) error) error {
	err := r.run(d, fn)
	// runner adds an explanatory deadline prefix. Keep only the typed reason at the mobile boundary.
	var failure signal.Failure
	if errors.As(err, &failure) {
		return failure
	}
	return err
}

func signalValue[T any](r *runner, d time.Duration, fn func(context.Context) (T, error)) (T, error) {
	var result T
	err := signalRun(r, d, func(ctx context.Context) error {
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
