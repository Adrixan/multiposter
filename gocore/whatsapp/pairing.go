package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// Reasons why linking failed; the app maps them to its own texts.
const (
	ReasonNetwork       = "network"        // WhatsApp could not be reached
	ReasonCodeRefused   = "code_refused"   // WhatsApp refused to issue a code
	ReasonCodeExpired   = "code_expired"   // the code was not entered in time
	ReasonDisconnected  = "disconnected"   // the connection dropped before the code was confirmed
	ReasonExchange      = "exchange"       // the code was entered, but the exchange with the phone failed
	ReasonLogin         = "login"          // paired, but the first login did not finish
	ReasonPasskey       = "passkey"        // WhatsApp asks for a passkey, which this app cannot answer
	ReasonOutdated      = "outdated"       // WhatsApp refuses this client version
	ReasonTempBan       = "temp_ban"       // the account may not link devices for a while
	ReasonRejected      = "rejected"       // WhatsApp or the local check rejected the pairing
	ReasonAlreadyLinked = "already_linked" // the stored link works, nothing to do
	ReasonOtherAccount  = "other_account"  // the store holds a working link of another number: unlink first
	ReasonStore         = "store"          // the link could not be saved or removed on this phone
	ReasonRefresh       = "refresh"        // WhatsApp asks for a new code: call RefreshPairCode
)

const linkErrorPrefix = "whatsapp: linking failed: "

// LinkError is a failed linking attempt; Reason is one of the Reason constants. Diagnosis has the details.
type LinkError struct{ Reason string }

func (e *LinkError) Error() string { return linkErrorPrefix + e.Reason + "." }

// LinkFailureReason returns the reason in the message of a LinkError (also a wrapped one), else "".
func LinkFailureReason(message string) string {
	_, rest, ok := strings.Cut(message, linkErrorPrefix)
	if !ok {
		return ""
	}
	reason, _, ok := strings.Cut(rest, ".")
	if !ok {
		return ""
	}
	return reason
}

// Steps shown in the diagnosis.
const (
	stepConnect = "connect"
	stepRequest = "request code"
	stepEntry   = "wait for code entry"
	stepLogin   = "login after pairing"
	stepResume  = "finish earlier link"
	stepDone    = "linked"
)

// Timing of the pairing; vars so tests can shorten them.
var (
	// loginGrace bounds the first login after PairSuccess. It is long because whatsmeow uploads the prekeys
	// before it reports the login.
	loginGrace = 150 * time.Second
	// loginRetry is the wait for WhatsApp to accept the login before a fresh connection is tried,
	// loginRetrySoon the wait after a connection that is known to have failed.
	loginRetry     = 20 * time.Second
	loginRetrySoon = 3 * time.Second
	// linkSettle keeps the connection after the first login: the phone hands over its first data then.
	linkSettle = 8 * time.Second
	// resumeTimeout bounds the login with a link that an earlier attempt left in the store.
	resumeTimeout = 75 * time.Second
	// codeLifetime: WhatsApp closes the pairing connection after about 160 s.
	codeLifetime = 150 * time.Second
)

// Diagnosis describes the last linking attempt: reason, step and a timeline with numeric codes. It holds no
// phone number, code, key or JID.
func (c *Client) Diagnosis() string { return c.trace.String() }

// PairCode connects and returns the 8-character pairing code for phone (digits with country code, no +).
// The user enters it under WhatsApp > Linked devices > Link with phone number. The connection stays open
// after PairCode returns, independent of ctx: the phone talks to this connection when the code is entered.
// WaitPaired waits for the result and closes it; Close ends it too.
//
// When an earlier attempt already paired, PairCode finishes that login instead and returns a LinkError with
// ReasonAlreadyLinked.
//
// No QR channel on purpose: whatsmeow's QR channel disconnects the client when its context ends or its
// QR codes run out (about 160 s), which dropped the pairing while the user was still typing the code.
func (c *Client) PairCode(ctx context.Context, phone string) (string, error) {
	digits, err := normalizePhone(phone)
	if err != nil {
		return "", err
	}
	c.stopPairing() // a new code replaces an earlier attempt
	c.trace.begin(stepConnect)
	defer func() {
		if c.pairEvents == nil {
			c.trace.end()
		}
	}()
	if c.hasDevice() {
		if err := c.useEarlierLink(ctx, digits); !errors.Is(err, ErrNotLinked) {
			return "", err
		}
		c.trace.setStep(stepConnect)
	}
	if err := c.ensureDevice(); err != nil {
		return "", err
	}
	// From here on a device in the store is a half link until the first login finished.
	if err := c.setPending(true); err != nil {
		c.trace.fail(ReasonStore)
		return "", err
	}
	if err := c.openPairing(ctx); err != nil {
		if ctx.Err() != nil {
			return "", c.endOfContext(ctx, ReasonNetwork)
		}
		return "", c.failPairing(ReasonNetwork)
	}
	// PairPhone needs the pairing refs from the server, which come with the first QR event.
	for waiting := true; waiting; {
		select {
		case evt := <-c.pairEvents:
			if _, ok := evt.(*events.QR); ok {
				waiting = false
			} else if reason := c.entryFailure(evt); reason != "" {
				return "", c.failPairing(reason)
			}
		case <-ctx.Done():
			return "", c.endOfContext(ctx, ReasonNetwork)
		}
	}
	c.trace.setStep(stepRequest)
	c.pairPhone = digits
	return c.requestCode(ctx, true)
}

// RefreshPairCode returns a new code on the open connection after WaitPaired failed with ReasonRefresh.
// Call WaitPaired again afterwards.
func (c *Client) RefreshPairCode(ctx context.Context) (string, error) {
	if c.pairEvents == nil || c.pairPhone == "" {
		return "", &LinkError{ReasonDisconnected}
	}
	return c.requestCode(ctx, false)
}

func (c *Client) requestCode(ctx context.Context, push bool) (string, error) {
	code, err := c.wa.PairPhone(ctx, c.pairPhone, push, whatsmeow.PairClientChrome, "Chrome (Linux)")
	if err != nil {
		if ctx.Err() != nil {
			return "", c.endOfContext(ctx, ReasonNetwork)
		}
		c.trace.add("code request failed: " + errorClass(err))
		if isRefusal(err) {
			return "", c.failPairing(ReasonCodeRefused)
		}
		return "", c.failPairing(ReasonNetwork)
	}
	c.codeIssued = now()
	c.trace.setStep(stepEntry)
	return code, nil
}

// WaitPaired blocks until the pairing started by PairCode succeeded, failed, or ctx ends, and then closes
// the connection; only after a LinkError with ReasonRefresh it stays open for RefreshPairCode. It returns nil
// only after the first login: until then the phone shows "logging in".
func (c *Client) WaitPaired(ctx context.Context) error {
	if c.pairEvents == nil {
		return &LinkError{ReasonDisconnected}
	}
	restart := false
	for {
		select {
		case evt := <-c.pairEvents:
			switch e := evt.(type) {
			case *events.ManualLoginReconnect: // usually after PairSuccess, but the order is not guaranteed
				restart = true
				c.trace.add("restart requested, code 515")
				continue
			case *events.Disconnected:
				if restart {
					continue
				}
			case *events.PairSuccess:
				c.trace.setStep(stepLogin)
				return c.finishLogin(ctx, restart)
			case *events.PairError:
				return c.pairError(ctx, e)
			case *events.PairCodeRefresh:
				if e.ForceManualRefresh {
					c.trace.add("WhatsApp asked for a new attempt")
					return c.failPairing(ReasonCodeExpired)
				}
				c.trace.add("WhatsApp asked for a new code")
				return &LinkError{ReasonRefresh}
			}
			if reason := c.entryFailure(evt); reason != "" {
				return c.failPairing(reason)
			}
		case <-ctx.Done():
			return c.endOfContext(ctx, ReasonCodeExpired)
		}
	}
}

// entryFailure records evt and returns why it ends the pairing before PairSuccess, or "" when it does not.
func (c *Client) entryFailure(evt any) string {
	switch e := evt.(type) {
	case *events.Disconnected:
		c.trace.add("connection closed")
		if !c.codeIssued.IsZero() && now().Sub(c.codeIssued) >= codeLifetime {
			return ReasonCodeExpired
		}
		return ReasonDisconnected
	case *events.KeepAliveTimeout:
		c.trace.add(fmt.Sprintf("no keepalive answer (%d)", e.ErrorCount))
		if e.ErrorCount >= 2 {
			return ReasonDisconnected
		}
	case *events.PairPasskeyRequest:
		c.trace.add("passkey requested")
		return ReasonPasskey
	case *events.PairPasskeyError:
		c.trace.add("passkey request not readable")
		return ReasonPasskey
	case exchangeFailed:
		if staleCode(e.err) {
			c.trace.add("phone used an older code")
			return ""
		}
		c.trace.add("exchange with phone failed: " + errorClass(e.err))
		return ReasonExchange
	case *events.StreamError:
		c.trace.add("stream error " + streamCode(e.Code))
		return ReasonDisconnected
	case *events.StreamReplaced:
		c.trace.add("stream replaced")
		return ReasonDisconnected
	case *events.ConnectFailure:
		c.trace.add("connect refused, code " + serverCode(int(e.Reason)))
		return ReasonRejected
	default:
		return c.fatalFailure(evt)
	}
	return ""
}

// fatalFailure handles the refusals that no retry can fix.
func (c *Client) fatalFailure(evt any) string {
	switch e := evt.(type) {
	case *events.LoggedOut:
		c.trace.add("logged out by WhatsApp, code " + serverCode(int(e.Reason)))
		return ReasonRejected
	case *events.ClientOutdated:
		c.trace.add("client version refused, code 405")
		return ReasonOutdated
	case *events.TemporaryBan:
		c.trace.add("linking blocked, code " + serverCode(int(e.Code)))
		return ReasonTempBan
	}
	return ""
}

// pairError ends the pairing after whatsmeow could not finish it on this device. The device may hold a half
// written identity then, so the next attempt starts with a fresh one.
func (c *Client) pairError(ctx context.Context, e *events.PairError) error {
	c.trace.add("pairing failed: " + pairErrorClass(e.Error))
	reason := pairErrorReason(e.Error)
	c.closePairClient()
	if err := c.dropDevice(ctx, e.ID); err != nil {
		reason = ReasonStore
	}
	return c.failPairing(reason)
}

// finishLogin waits for the first login after PairSuccess and completes the link.
func (c *Client) finishLogin(ctx context.Context, restart bool) error {
	id := c.device.GetJID()
	err := c.awaitLogin(ctx, loginGrace, restart)
	var failed *LinkError
	switch {
	case err == nil:
		return c.completeLink()
	case errors.Is(err, ErrNotLinked):
		c.closePairClient()
		if err := c.dropDevice(ctx, id); err != nil {
			return c.failPairing(ReasonStore)
		}
		return c.failPairing(ReasonRejected)
	case errors.As(err, &failed):
		return c.failPairing(failed.Reason)
	default:
		return c.endOfContext(ctx, ReasonLogin)
	}
}

// completeLink ends a pairing whose login succeeded.
func (c *Client) completeLink() error {
	if err := c.setPending(false); err != nil {
		return c.failPairing(ReasonStore)
	}
	c.stopPairing()
	return nil
}

// awaitLogin waits until the stored device logged in and stayed connected for a moment. It returns nil then,
// ErrNotLinked when WhatsApp does not know the device, a LinkError, or the error of ctx; the caller ends the
// pairing.
//
// Only this loop reconnects (whatsmeow's own reconnects are off for a pairing client): after WhatsApp's
// restart request (stream code 515; restart says that it came already), after a lost connection, and when
// WhatsApp does not accept the login in time. An accepted login is left alone: whatsmeow still uploads the
// prekeys before it reports Connected.
func (c *Client) awaitLogin(ctx context.Context, grace time.Duration, restart bool) error {
	// The deadline bounds the login, not the settle time after it: that always runs in full, because WhatsApp can
	// still end the link then.
	end := time.Now().Add(grace)
	deadline := time.NewTimer(grace)
	defer deadline.Stop()
	wait := loginRetry
	if restart {
		wait = 0
	}
	retry := time.NewTimer(wait)
	defer retry.Stop()
	// settle runs from Connected on: the phone hands over its first data then.
	settle := time.NewTimer(linkSettle)
	settle.Stop()
	defer settle.Stop()
	settling := false
	// lost: the current connection is over. whatsmeow can still report Connected for it, because it does so even
	// when the prekey upload before failed; only a login on a live connection counts.
	lost := restart
	reconnect := func(after time.Duration) {
		lost, settling = true, false
		settle.Stop()
		deadline.Reset(time.Until(end)) // fires at once when the login came in the last moment
		retry.Reset(after)
	}
	for {
		select {
		case evt := <-c.pairEvents:
			switch evt.(type) {
			case *events.Connected:
				if lost {
					c.trace.add("login of a lost connection ignored")
				} else if !settling {
					c.trace.add("login finished")
					settling = true
					retry.Stop()
					deadline.Stop()
					settle.Reset(linkSettle)
				}
				continue
			case authenticated:
				c.trace.add("login accepted")
				if !lost {
					retry.Stop()
				}
				continue
			case *events.ManualLoginReconnect:
				c.trace.add("restart requested, code 515")
				reconnect(0)
				continue
			}
			reason := c.fatalFailure(evt)
			switch _, gone := evt.(*events.LoggedOut); {
			case gone:
				return ErrNotLinked
			case reason != "":
				return &LinkError{reason}
			case c.connectionLost(evt):
				reconnect(loginRetrySoon)
			}
		case <-retry.C:
			c.trace.add("login on a new connection")
			c.closePairClient()
			lost = false
			if err := c.openPairing(ctx); err != nil {
				reconnect(loginRetrySoon)
			} else {
				retry.Reset(loginRetry)
			}
		case <-settle.C:
			if len(c.pairEvents) > 0 { // these came first and can end the link
				settle.Reset(time.Millisecond)
				continue
			}
			c.trace.setStep(stepDone)
			return nil
		case <-deadline.C:
			return &LinkError{ReasonLogin}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// connectionLost records evt and reports whether the login needs a new connection.
func (c *Client) connectionLost(evt any) bool {
	switch e := evt.(type) {
	case *events.Disconnected:
		c.trace.add("connection closed")
	case loginIgnored:
		c.trace.add("login ignored by library")
	case *events.StreamError:
		c.trace.add("stream error " + streamCode(e.Code))
	case *events.StreamReplaced:
		c.trace.add("stream replaced")
	case *events.ConnectFailure:
		c.trace.add("connect refused, code " + serverCode(int(e.Reason)))
	case *events.KeepAliveTimeout:
		c.trace.add(fmt.Sprintf("no keepalive answer (%d)", e.ErrorCount))
		return e.ErrorCount >= 2
	default:
		return false
	}
	return true
}

// useEarlierLink handles a device that is already in the store when the user asks for a code for digits. It
// returns ErrNotLinked when that device is gone and a fresh pairing can start, else why no code is needed or
// possible. The device is dropped only after WhatsApp confirmed that the link is gone, also when it belongs to
// another number: a mistyped number must not cost a link that works.
func (c *Client) useEarlierLink(ctx context.Context, digits string) error {
	id := c.device.GetJID()
	if id.User == digits {
		return c.resume(ctx, id, ReasonAlreadyLinked)
	}
	c.trace.add("linked with another number")
	if c.pending {
		return c.resume(ctx, id, ReasonOtherAccount)
	}
	c.trace.fail(ReasonOtherAccount)
	return &LinkError{ReasonOtherAccount}
}

// resume logs in with the device id that an earlier attempt left in the store. When that works, the link is
// complete and resume returns a LinkError with reason linked.
func (c *Client) resume(ctx context.Context, id types.JID, linked string) error {
	c.trace.setStep(stepResume)
	if err := c.openPairing(ctx); err != nil {
		if ctx.Err() != nil {
			return c.endOfContext(ctx, ReasonNetwork)
		}
		return c.failPairing(ReasonNetwork)
	}
	err := c.awaitLogin(ctx, resumeTimeout, false)
	var failed *LinkError
	switch {
	case err == nil:
		if err := c.setPending(false); err != nil {
			return c.failPairing(ReasonStore)
		}
		if linked == ReasonOtherAccount { // a failure for the user, so the diagnosis names it
			return c.failPairing(linked)
		}
		c.stopPairing()
		return &LinkError{linked}
	case errors.Is(err, ErrNotLinked):
		c.trace.add("earlier link is gone")
		c.closePairClient()
		c.pairEvents = nil
		return c.replaceLink(ctx, id)
	case errors.As(err, &failed):
		return c.failPairing(failed.Reason)
	default:
		return c.endOfContext(ctx, ReasonLogin)
	}
}

// replaceLink drops the device id and returns ErrNotLinked, or why that failed.
func (c *Client) replaceLink(ctx context.Context, id types.JID) error {
	if err := c.dropDevice(ctx, id); err != nil {
		c.trace.fail(ReasonStore)
		return err
	}
	return ErrNotLinked
}

// openPairing connects a fresh client for the current device and forwards its events to a new channel. The
// connection does not depend on ctx (which only limits the dialling): it lives until closePairClient, across
// PairCode, RefreshPairCode and WaitPaired. Client, log, channel and context belong together, so nothing of
// an earlier connection can reach this one.
func (c *Client) openPairing(ctx context.Context) error {
	c.wa = c.newClient(c.device, true)
	c.pairEvents = make(chan any, 64)
	evts := c.pairEvents
	// The channel is buffered and this never blocks, because whatsmeow runs handlers on its event loop.
	forward := func(evt any) {
		select {
		case evts <- evt:
		default:
		}
	}
	c.log.sink.Store(&forward)
	c.pairHandler = c.wa.AddEventHandler(func(evt any) {
		switch evt.(type) {
		case *events.QR, *events.PairSuccess, *events.PairError, *events.ManualLoginReconnect,
			*events.Connected, *events.Disconnected, *events.ConnectFailure, *events.LoggedOut,
			*events.ClientOutdated, *events.TemporaryBan, *events.StreamError, *events.StreamReplaced,
			*events.KeepAliveTimeout, *events.PairCodeRefresh, *events.PairPasskeyRequest, *events.PairPasskeyError:
			forward(evt)
		}
	})
	lifetime, cancel := context.WithCancel(context.Background())
	c.pairCancel = cancel
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	err := c.wa.ConnectContext(lifetime)
	if err != nil {
		c.trace.add("connect failed: " + errorClass(err))
	}
	return err
}

// closePairClient retires the client of a pairing: its events no longer count and it cannot reconnect. A
// no-op when none is open.
func (c *Client) closePairClient() {
	if c.pairCancel == nil {
		return
	}
	c.wa.RemoveEventHandler(c.pairHandler)
	c.log.sink.Store(nil)
	c.wa.Disconnect() // before the cancel: a clean close, and it waits for the running event handlers
	c.pairCancel()
	// The next call builds a new client. Not here: whatsmeow may still be deleting the device after a logout.
	c.pairCancel, c.pairHandler, c.wa = nil, 0, nil
}

// stopPairing ends a pairing; a no-op without one.
func (c *Client) stopPairing() {
	if c.pairEvents == nil {
		return
	}
	c.closePairClient()
	c.pairEvents, c.pairPhone, c.codeIssued = nil, "", time.Time{}
	c.trace.end()
}

// failPairing records reason, ends the pairing and returns the error for it.
func (c *Client) failPairing(reason string) error {
	c.trace.fail(reason)
	c.stopPairing()
	return &LinkError{reason}
}

// endOfContext ends the pairing because ctx ended: a cancelled call stays a context error, a timeout gets
// the reason of the step that took too long.
func (c *Client) endOfContext(ctx context.Context, reason string) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		c.trace.add("gave up waiting")
		return c.failPairing(reason)
	}
	c.stopPairing()
	return ctx.Err()
}

// serverCode is a code of WhatsApp as text. Only three-digit numbers pass: the diagnosis must not repeat
// arbitrary numbers from the network.
func serverCode(code int) string {
	if code < 100 || code > 999 {
		return "unknown"
	}
	return strconv.Itoa(code)
}

func streamCode(code string) string {
	number, err := strconv.Atoi(code)
	if err != nil {
		return "unknown"
	}
	return serverCode(number)
}

// normalizePhone strips +, spaces, dashes and a leading 00; the result must be 8 to 15 digits and start with
// a country code, which never begins with 0.
func normalizePhone(phone string) (string, error) {
	invalid := errors.New("whatsapp: invalid phone number")
	var digits strings.Builder
	for _, ch := range phone {
		switch {
		case ch >= '0' && ch <= '9':
			digits.WriteRune(ch)
		case ch == '+' || ch == ' ' || ch == '-':
		default:
			return "", invalid
		}
	}
	number := strings.TrimPrefix(digits.String(), "00")
	if len(number) < 8 || len(number) > 15 || number[0] == '0' {
		return "", invalid
	}
	return number, nil
}
