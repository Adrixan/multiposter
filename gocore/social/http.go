package social

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"strconv"
	"time"
)

// RoundTrip deliberately bypasses redirect handling, cookie jars and environment proxies.
// Use a single shared pool with Go's default TLS checks.
var direct = &http.Transport{
	IdleConnTimeout:        45 * time.Second,
	TLSHandshakeTimeout:    15 * time.Second,
	MaxResponseHeaderBytes: 64 << 10,
}

type HTTP struct{ Transport http.RoundTripper }

type Request struct {
	URL, Bearer, Key         string
	BasicUser, BasicPassword string
	JSON                     any
	Body                     []byte
	ContentType              string
	FinalPost                bool // A transport failure after dispatch leaves delivery uncertain.
}

type Response struct {
	Status int
	Data   []byte
}

func (r Response) OK() bool { return r.Status >= 200 && r.Status < 300 }

func (r Response) Failure() error {
	switch r.Status {
	case 401, 403:
		return SignedOut
	case 413, 415:
		return ImageRejected
	case 429:
		return RateLimited
	}
	return Rejected
}

const maxResponse = 2 << 20

// Do makes a GET without a payload or a POST with one. Only a definite 429
// with an explicit, short retry delay permits replay here.
func (c HTTP) Do(ctx context.Context, in Request) (Response, error) {
	var zero Response
	if in.JSON != nil {
		b, err := json.Marshal(in.JSON)
		if err != nil {
			return zero, BadInput
		}
		in.Body, in.ContentType = b, "application/json"
	}
	for attempt := 0; ; attempt++ {
		resp, headers, err := c.once(ctx, in)
		if err == nil && in.FinalPost && resp.Status >= 500 {
			// A gateway error can hide a post that the service did accept.
			return zero, Network
		}
		if err != nil || resp.Status != 429 {
			return resp, err
		}
		wait, ok := retryDelay(headers, resp.Data)
		if attempt != 0 || !ok {
			return zero, RateLimited
		}
		if err := Pause(ctx, wait); err != nil {
			return zero, err
		}
	}
}

func (c HTTP) once(ctx context.Context, in Request) (Response, http.Header, error) {
	var zero Response
	method := http.MethodGet
	if in.Body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, in.URL, bytes.NewReader(in.Body))
	if err != nil || req.URL.Scheme != "https" || req.URL.Hostname() == "" || req.URL.User != nil {
		return zero, nil, BadInput
	}
	// Even POSTs with Idempotency-Key must not be replayed by net/http.
	req.GetBody = nil
	if in.ContentType != "" {
		req.Header.Set("Content-Type", in.ContentType)
	}
	if in.BasicUser != "" {
		if in.Bearer != "" || in.BasicPassword == "" {
			return zero, nil, BadInput
		}
		req.SetBasicAuth(in.BasicUser, in.BasicPassword)
	}
	if in.Bearer != "" {
		req.Header.Set("Authorization", "Bearer "+in.Bearer)
	}
	if in.Key != "" {
		req.Header.Set("Idempotency-Key", in.Key)
	}
	rt := c.Transport
	if rt == nil {
		rt = direct
	}
	if ctx.Err() != nil {
		return zero, nil, Timeout
	}
	res, err := rt.RoundTrip(req)
	if err != nil {
		return zero, nil, in.transportError(ctx, err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return zero, nil, Rejected
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return zero, nil, in.transportError(ctx, err)
	}
	if len(data) > maxResponse {
		return zero, nil, Network
	}
	return Response{res.StatusCode, data}, res.Header, nil
}

func (in Request) transportError(ctx context.Context, err error) error {
	if in.FinalPost {
		// Even a deadline may mean the server accepted the post before the reply was lost.
		return Network
	}
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
		return Timeout
	}
	return Network
}

// BeforePost names a lost connection during the upload. No post was requested
// yet, so the outcome is certain and a retry cannot publish twice.
func BeforePost(err error) error {
	if errors.Is(err, Network) || errors.Is(err, Timeout) {
		return UploadFailed
	}
	return err
}

func retryDelay(h http.Header, body []byte) (time.Duration, bool) {
	s := h.Get("Retry-After")
	if s == "" {
		var rate struct {
			Retry json.Number `json:"retry_after"`
		}
		if json.Unmarshal(body, &rate) != nil {
			return 0, false
		}
		s = rate.Retry.String()
	}
	seconds, err := strconv.ParseFloat(s, 64)
	if err != nil {
		date, err := http.ParseTime(s)
		if err != nil {
			return 0, false
		}
		seconds = time.Until(date).Seconds()
	}
	if math.IsNaN(seconds) || seconds < 0 || seconds > 10 {
		return 0, false
	}
	return time.Duration(seconds * float64(time.Second)), true
}

func Pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return Timeout
	case <-timer.C:
		return nil
	}
}

// Multipart uses a constant filename, never the source path.
func Multipart(path, field string, payload any) (Request, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil || w.WriteField("payload_json", string(data)) != nil {
			return Request{}, BadInput
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return Request{}, ImageRejected
	}
	defer f.Close()
	p, err := w.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="` + field + `"; filename="photo.jpg"`},
		"Content-Type":        {"image/jpeg"},
	})
	if err != nil {
		return Request{}, ImageRejected
	}
	n, err := io.Copy(p, f)
	if err != nil || n == 0 || w.Close() != nil {
		return Request{}, ImageRejected
	}
	return Request{Body: buf.Bytes(), ContentType: w.FormDataContentType()}, nil
}
