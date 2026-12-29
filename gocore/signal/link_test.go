package signal

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/store"
)

const testURL = "sgnl://linkdevice?uuid=test&pub_key=test"

// linkFake hands out one provisioning channel per attempt and records its context.
type linkFake struct {
	fakeAPI
	chans []chan signalmeow.ProvisioningResponse
	ctxs  []context.Context
	urls  int
}

func newLinkFake() *linkFake {
	f := &linkFake{chans: []chan signalmeow.ProvisioningResponse{make(chan signalmeow.ProvisioningResponse, 4)}}
	f.provFunc = func(ctx context.Context, _ string) chan signalmeow.ProvisioningResponse {
		idx := len(f.ctxs)
		f.ctxs = append(f.ctxs, ctx)
		for len(f.chans) <= idx {
			f.chans = append(f.chans, make(chan signalmeow.ProvisioningResponse, 4))
		}
		if f.urls > 0 {
			f.chans[idx] <- signalmeow.ProvisioningResponse{State: signalmeow.StateProvisioningURLReceived, ProvisioningURL: testURL}
		}
		return f.chans[idx]
	}
	return f
}

func (f *linkFake) withURL() *linkFake { f.urls = 1; return f }

func startLink(t *testing.T, f *linkFake) *Client {
	t.Helper()
	c := newTestClient(t, f)
	url, err := c.StartLink(context.Background())
	if err != nil || url != testURL {
		t.Fatalf("StartLink() = %q, %v", url, err)
	}
	return c
}

func TestLinkSuccess(t *testing.T) {
	f := newLinkFake().withURL()
	c := startLink(t, f)
	continued := make(chan struct{})
	f.chans[0] <- signalmeow.ProvisioningResponse{
		State:         signalmeow.StateProvisioningProcessingResponse,
		AllowContinue: func() { close(continued) },
	}
	f.chans[0] <- signalmeow.ProvisioningResponse{
		State:            signalmeow.StateProvisioningDataReceived,
		ProvisioningData: &store.DeviceData{ACI: uuid.New(), DeviceID: 2},
	}
	close(f.chans[0])
	if err := c.WaitLinked(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-continued:
	case <-time.After(time.Second):
		t.Fatal("AllowContinue not called")
	}
	if err := c.WaitLinked(context.Background()); !errors.Is(err, FailureLinkCanceled) {
		t.Fatal("wait after success")
	}
}

// The phone's confirmation must be answered even while no WaitLinked runs: the library allows ten
// seconds for it.
func TestLinkAllowContinueWithoutWait(t *testing.T) {
	f := newLinkFake().withURL()
	c := startLink(t, f)
	continued := make(chan struct{})
	f.chans[0] <- signalmeow.ProvisioningResponse{
		State:         signalmeow.StateProvisioningProcessingResponse,
		AllowContinue: func() { close(continued) },
	}
	select {
	case <-continued:
	case <-time.After(time.Second):
		t.Fatal("AllowContinue not called without WaitLinked")
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-f.ctxs[0].Done():
	case <-time.After(time.Second):
		t.Fatal("attempt not canceled on close")
	}
}

func TestLinkReasons(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want Failure
	}{
		{name: "server closed", err: websocket.CloseError{Code: websocket.StatusGoingAway}, want: FailureLinkExpired},
		{name: "library timeout", err: fmt.Errorf("read: %w", context.DeadlineExceeded), want: FailureLinkExpired},
		{name: "canceled", err: fmt.Errorf("read: %w", context.Canceled), want: FailureLinkCanceled},
		{name: "code refused", err: signalmeow.DeviceLinkError{StatusCode: 403}, want: FailureLinkRejected},
		{name: "device limit", err: signalmeow.DeviceLinkError{StatusCode: 411}, want: FailureLinkRejected},
		{name: "rate limited", err: signalmeow.DeviceLinkError{StatusCode: 429}, want: FailureLinkRejected},
		{name: "missing capability", err: signalmeow.DeviceLinkError{StatusCode: 409}, want: FailureLinkOutdated},
		{name: "other refusal", err: signalmeow.DeviceLinkError{StatusCode: 500}, want: FailureLinkRejected},
		{name: "unknown", err: errors.New("decrypt failed"), want: FailureLinkUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLinkFake().withURL()
			c := startLink(t, f)
			f.chans[0] <- signalmeow.ProvisioningResponse{State: signalmeow.StateProvisioningError, Err: tc.err}
			close(f.chans[0])
			err := c.WaitLinked(context.Background())
			wantFailure(t, err, tc.want)
			select {
			case <-f.ctxs[0].Done():
			case <-time.After(time.Second):
				t.Fatal("attempt not canceled after failure")
			}
		})
	}
}

func TestLinkNetworkBeforeURL(t *testing.T) {
	f := newLinkFake()
	c := newTestClient(t, f)
	f.chans[0] <- signalmeow.ProvisioningResponse{State: signalmeow.StateProvisioningError, Err: errors.New("dial failed")}
	close(f.chans[0])
	_, err := c.StartLink(context.Background())
	wantFailure(t, err, FailureLinkNetwork)
}

func TestLinkUnexpectedState(t *testing.T) {
	f := newLinkFake()
	c := newTestClient(t, f)
	f.chans[0] <- signalmeow.ProvisioningResponse{State: signalmeow.StateProvisioningDataReceived}
	close(f.chans[0])
	_, err := c.StartLink(context.Background())
	wantFailure(t, err, FailureLinkUnknown)
}

func TestLinkSecondAttemptCancelsFirst(t *testing.T) {
	f := newLinkFake().withURL()
	c := startLink(t, f)
	done := make(chan error, 1)
	go func() { done <- c.WaitLinked(context.Background()) }()
	time.Sleep(50 * time.Millisecond) // let WaitLinked block on the first attempt
	url, err := c.StartLink(context.Background())
	if err != nil || url != testURL {
		t.Fatalf("second StartLink() = %q, %v", url, err)
	}
	select {
	case err := <-done:
		wantFailure(t, err, FailureLinkCanceled)
	case <-time.After(2 * time.Second):
		t.Fatal("first WaitLinked not canceled")
	}
	select {
	case <-f.ctxs[0].Done():
	default:
		t.Fatal("first attempt context still live")
	}
	// The second attempt still works.
	f.chans[1] <- signalmeow.ProvisioningResponse{State: signalmeow.StateProvisioningDataReceived, ProvisioningData: &store.DeviceData{ACI: uuid.New()}}
	close(f.chans[1])
	if err := c.WaitLinked(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestWaitLinkedContext(t *testing.T) {
	t.Run("cancel", func(t *testing.T) {
		f := newLinkFake().withURL()
		c := startLink(t, f)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- c.WaitLinked(ctx) }()
		time.Sleep(50 * time.Millisecond)
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("cancel ignored")
		}
		select {
		case <-f.ctxs[0].Done():
		case <-time.After(time.Second):
			t.Fatal("attempt not canceled")
		}
	})
	t.Run("deadline", func(t *testing.T) {
		f := newLinkFake().withURL()
		c := startLink(t, f)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		wantFailure(t, c.WaitLinked(ctx), FailureLinkExpired)
	})
	t.Run("no attempt", func(t *testing.T) {
		c := newTestClient(t, newLinkFake())
		wantFailure(t, c.WaitLinked(context.Background()), FailureLinkCanceled)
	})
}

func TestStartLinkGuards(t *testing.T) {
	t.Run("already linked", func(t *testing.T) {
		f := newLinkFake().withURL()
		f.dev = linkedDevice()
		c := newTestClient(t, f)
		_, err := c.StartLink(context.Background())
		wantFailure(t, err, FailureAlreadyLinked)
		if f.provCalls != 0 {
			t.Fatal("provisioning started while linked")
		}
	})
	t.Run("damaged store", func(t *testing.T) {
		f := newLinkFake().withURL()
		f.devErr = errors.New("bad db")
		c := newTestClient(t, f)
		_, err := c.StartLink(context.Background())
		wantFailure(t, err, FailureStore)
	})
	t.Run("device name", func(t *testing.T) {
		f := newLinkFake().withURL()
		c := newTestClient(t, f)
		if _, err := c.StartLink(context.Background()); err != nil {
			t.Fatal(err)
		}
		if f.provName != "Multiposter" {
			t.Fatal("device name not passed")
		}
	})
}
