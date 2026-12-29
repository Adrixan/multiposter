package signal

import (
	"context"
	"errors"
	"net/http"

	"github.com/coder/websocket"
	"go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/store"
)

// linkAttempt is one StartLink attempt. Its context lives from StartLink until WaitLinked, Close, LogOut
// or the next StartLink ends it, independent of the callers' contexts.
type linkAttempt struct {
	ctx    context.Context
	cancel context.CancelFunc
	// events carries the provisioning responses; buffered so the pump never blocks (at most three
	// responses follow the URL).
	events chan linkEvent
}

type linkEvent struct {
	state signalmeow.ProvisioningState
	url   string
	data  *store.DeviceData
	err   error
}

// StartLink opens the provisioning socket and returns the sgnl://linkdevice address for a QR code. The
// phone's own Signal app must scan it from a second screen. The address stays valid for about a minute;
// WaitLinked reports FailureLinkExpired when it runs out. A new StartLink cancels the earlier attempt.
func (c *Client) StartLink(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return "", FailureClosed
	}
	c.stopLinkLocked()
	c.mu.Unlock()
	dev, err := c.api.Device(ctx)
	if err != nil {
		return "", sanitize(err, FailureStore)
	}
	if dev != nil && dev.IsDeviceLoggedIn() {
		return "", FailureAlreadyLinked
	}
	actx, cancel := context.WithCancel(context.Background())
	ch := c.api.Provision(actx, c.cfg.DeviceName)
	a := &linkAttempt{ctx: actx, cancel: cancel, events: make(chan linkEvent, 4)}
	go pumpLink(a, ch)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		cancel()
		go drainLink(a.events)
		return "", FailureClosed
	}
	c.link = a
	c.mu.Unlock()
	select {
	case ev := <-a.events:
		if ev.err != nil {
			return "", c.failLink(a, linkReason(ev.err, false))
		}
		if ev.state != signalmeow.StateProvisioningURLReceived || ev.url == "" {
			return "", c.failLink(a, FailureLinkUnknown)
		}
		return ev.url, nil
	case <-ctx.Done():
		c.failLink(a, FailureLinkCanceled)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", FailureTimeout
		}
		return "", ctx.Err()
	}
}

// WaitLinked blocks until the phone confirmed the link, the attempt failed or ctx ends. The typed
// failures are FailureLinkExpired, FailureLinkCanceled, FailureLinkNetwork, FailureLinkRejected,
// FailureLinkOutdated and FailureLinkUnknown. Close ends it early.
func (c *Client) WaitLinked(ctx context.Context) error {
	c.mu.Lock()
	a := c.link
	c.mu.Unlock()
	if a == nil {
		return FailureLinkCanceled
	}
	for {
		select {
		case ev, ok := <-a.events:
			if !ok {
				return c.failLink(a, FailureLinkUnknown)
			}
			switch ev.state {
			case signalmeow.StateProvisioningURLReceived, signalmeow.StateProvisioningProcessingResponse:
				continue
			case signalmeow.StateProvisioningDataReceived:
				if ev.err != nil {
					return c.failLink(a, linkReason(ev.err, true))
				}
				c.mu.Lock()
				if c.link == a {
					c.link = nil
				}
				c.mu.Unlock()
				a.cancel()
				go drainLink(a.events)
				return nil
			default:
				return c.failLink(a, linkReason(ev.err, true))
			}
		case <-a.ctx.Done():
			if ctx.Err() != nil {
				return c.endOfWait(ctx)
			}
			return FailureLinkCanceled // a new StartLink, Close or LogOut ended this attempt
		case <-ctx.Done():
			return c.endOfWait(ctx)
		}
	}
}

// endOfWait ends the attempt because the caller's context ended: a timeout means the address expired.
func (c *Client) endOfWait(ctx context.Context) error {
	c.stopLink()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return FailureLinkExpired
	}
	return ctx.Err()
}

// pumpLink drains the provisioning channel until it closes and answers the phone's confirmation
// immediately, so the library's ten-second continue window holds even while no WaitLinked runs.
func pumpLink(a *linkAttempt, ch chan signalmeow.ProvisioningResponse) {
	defer close(a.events)
	for r := range ch {
		if r.State == signalmeow.StateProvisioningProcessingResponse && r.AllowContinue != nil {
			r.AllowContinue()
		}
		a.events <- linkEvent{state: r.State, url: r.ProvisioningURL, data: r.ProvisioningData, err: r.Err}
	}
}

func drainLink(events chan linkEvent) {
	for range events {
	}
}

// failLink ends attempt a and returns its failure.
func (c *Client) failLink(a *linkAttempt, f Failure) error {
	c.mu.Lock()
	if c.link == a {
		c.link = nil
	}
	c.mu.Unlock()
	a.cancel()
	go drainLink(a.events)
	return f
}

// stopLink ends the running attempt; a no-op without one.
func (c *Client) stopLink() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopLinkLocked()
}

func (c *Client) stopLinkLocked() {
	if c.link == nil {
		return
	}
	a := c.link
	c.link = nil
	a.cancel()
	go drainLink(a.events)
}

// linkReason maps a provisioning error to a token. afterURL tells whether the address was already
// issued: connection problems before it are a network failure, after it an unknown one.
func linkReason(err error, afterURL bool) Failure {
	switch {
	case err == nil:
		return FailureLinkUnknown
	case errors.Is(err, context.Canceled):
		return FailureLinkCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return FailureLinkExpired
	case websocket.CloseStatus(err) == websocket.StatusGoingAway:
		return FailureLinkExpired // the server closed the provisioning socket
	}
	var linkErr signalmeow.DeviceLinkError
	if errors.As(err, &linkErr) {
		// Statuses of PUT /v1/devices/link: 409 means the account's other devices need a capability
		// this client lacks (an app update fixes it); 403, 411 and 429 are refusals.
		if linkErr.StatusCode == http.StatusConflict {
			return FailureLinkOutdated
		}
		return FailureLinkRejected
	}
	if !afterURL {
		return FailureLinkNetwork
	}
	return FailureLinkUnknown
}
