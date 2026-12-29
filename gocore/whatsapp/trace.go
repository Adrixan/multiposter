package whatsapp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/socket"
	"go.mau.fi/whatsmeow/store"
)

const (
	maxTraceLines = 60
	// A tick that comes this late means Android froze the process or the device slept.
	traceTick    = 5 * time.Second
	tracePauseAt = 15 * time.Second
)

// pairTrace records the steps of one linking attempt for the copyable diagnosis. Callers pass only constant
// texts and numeric codes: never a phone number, pairing code, JID, key or an error text of the library.
// The zero value records nothing until begin.
type pairTrace struct {
	mu      sync.Mutex
	start   time.Time
	step    string
	reason  string
	lines   []string
	dropped int
	stop    chan struct{}
}

// now is wall-clock time, so a frozen process or a sleeping device shows up as a gap.
func now() time.Time { return time.Now().Round(0) }

// begin starts a new attempt and forgets the previous one.
func (t *pairTrace) begin(step string) {
	t.end()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.start, t.step, t.reason, t.lines, t.dropped = now(), step, "", nil, 0
	t.stop = make(chan struct{})
	go t.watch(t.stop)
}

// end stops recording; the recorded text stays available.
func (t *pairTrace) end() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stop != nil {
		close(t.stop)
		t.stop = nil
	}
}

func (t *pairTrace) setStep(step string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stop != nil {
		t.step = step
		t.addLocked(now(), "step: "+step)
	}
}

func (t *pairTrace) fail(reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stop != nil && t.reason == "" {
		t.reason = reason
	}
}

func (t *pairTrace) add(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stop != nil {
		t.addLocked(now(), text)
	}
}

func (t *pairTrace) addLocked(at time.Time, text string) {
	if len(t.lines) >= maxTraceLines {
		t.dropped++
		return
	}
	t.lines = append(t.lines, fmt.Sprintf("+%ds %s", int(at.Sub(t.start).Seconds()), text))
}

func (t *pairTrace) watch(stop <-chan struct{}) {
	ticker := time.NewTicker(traceTick)
	defer ticker.Stop()
	last := now()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			current := now()
			if gap := current.Sub(last); gap >= tracePauseAt {
				t.add(fmt.Sprintf("app was paused for %ds", int(gap.Seconds())))
			}
			last = current
		}
	}
}

// String is the diagnosis text, empty when nothing was recorded.
func (t *pairTrace) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.start.IsZero() {
		return ""
	}
	var b strings.Builder
	reason := t.reason
	if reason == "" {
		reason = "none"
	}
	fmt.Fprintf(&b, "reason=%s\nstep=%s\nwhatsapp_web=%s\n", reason, t.step, store.GetWAVersion().String())
	b.WriteString(strings.Join(t.lines, "\n"))
	if t.dropped > 0 {
		fmt.Fprintf(&b, "\n(%d more lines)", t.dropped)
	}
	return b.String()
}

// errorClass names the kind of err with constant text and numeric codes only; library error texts can hold
// addresses or account data.
func errorClass(err error) string {
	var (
		status  socket.ErrWithStatusCode
		iq      *whatsmeow.IQError
		dns     *net.DNSError
		errno   syscall.Errno
		cert    *tls.CertificateVerificationError
		network net.Error
		gone    *whatsmeow.DisconnectedError
	)
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &iq):
		return "server code " + serverCode(iq.Code)
	case errors.As(err, &status):
		return "http status " + serverCode(status.StatusCode)
	case errors.Is(err, whatsmeow.ErrHandshakeTimeout):
		return "handshake timeout"
	case errors.Is(err, whatsmeow.ErrIQTimedOut):
		return "no answer"
	case errors.As(err, &gone), errors.Is(err, whatsmeow.ErrNotConnected), errors.Is(err, socket.ErrSocketClosed):
		return "connection closed"
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &cert):
		return "tls certificate"
	case errors.As(err, &errno):
		return fmt.Sprintf("network errno %d", int(errno))
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return "timeout"
	case errors.Is(err, socket.ErrDialFailed):
		return "dial failed"
	default:
		return "other"
	}
}

// isRefusal reports whether the server answered and said no, as opposed to a network problem.
func isRefusal(err error) bool {
	var iq *whatsmeow.IQError
	return errors.As(err, &iq)
}
