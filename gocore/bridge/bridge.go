// Package bridge is the gomobile surface of gocore: the Android app calls it through the generated gocore.aar.
//
// gomobile passes only basic types, so group lists travel as JSON strings and every call is synchronous.
// The app calls these methods on a background thread. Each call runs under a fixed timeout and can be
// cancelled with Close; calls on one object are serialised, and a panic inside a client comes back as an
// error instead of killing the app. Errors never carry phone numbers, codes, passwords, captions or paths
// (the client packages guarantee that for their own errors; the bridge adds none of its own detail).
package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Timeouts of the single calls. Sending includes the upload of a JPEG of a few megabytes on mobile data.
const (
	loginTimeout = 90 * time.Second
	listTimeout  = 90 * time.Second
	sendTimeout  = 3 * time.Minute
	// pairTimeout bounds WaitPaired: the user switches to WhatsApp, opens Linked devices
	// and types the code; then the first login may take loginGrace.
	pairTimeout = 6 * time.Minute
)

// errInternal replaces a recovered panic; its value is not passed on because it may hold user data.
var errInternal = errors.New("internal error in the messenger client")

// errClosed is returned by calls after Close.
var errClosed = errors.New("client closed")

// runner serialises the calls of one wrapper, applies the timeout and turns panics into errors.
type runner struct {
	mu     sync.Mutex
	base   context.Context
	cancel context.CancelFunc
}

func newRunner() *runner {
	ctx, cancel := context.WithCancel(context.Background())
	return &runner{base: ctx, cancel: cancel}
}

// run executes fn with a context that ends after timeout or on close.
func (r *runner) run(timeout time.Duration, fn func(ctx context.Context) error) (err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.base.Err() != nil {
		return errClosed
	}
	ctx, cancel := context.WithTimeout(r.base, timeout)
	defer cancel()
	defer func() {
		if recover() != nil {
			err = errInternal
		}
	}()
	err = fn(ctx)
	if err != nil && ctx.Err() != nil && r.base.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("no answer within %d seconds: %w", int(timeout.Seconds()), err)
	}
	return err
}

// close cancels a running call without waiting for the lock, so it can interrupt WaitPaired or a send.
func (r *runner) close() { r.cancel() }

// groupsJSON encodes a group list as a JSON array; an empty or nil list becomes "[]".
func groupsJSON[G any](groups []G) (string, error) {
	if groups == nil {
		groups = []G{}
	}
	b, err := json.Marshal(groups)
	if err != nil {
		return "", errors.New("could not encode the group list")
	}
	return string(b), nil
}
