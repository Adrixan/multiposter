package social

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Adrixan/multiposter/gocore/social/socialtest"
)

func TestFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	path := filepath.Join(dir, "account")
	file, err := NewFile(path)
	if err != nil {
		t.Fatal(err)
	}
	load := func() (string, error) { return Load(file, Credential) }
	if _, err := load(); err != SignedOut {
		t.Fatal("missing store")
	}
	for _, s := range []string{"a", "b"} {
		if file.Save(s) != nil {
			t.Fatal("save")
		}
		if got, err := load(); err != nil || got != s {
			t.Fatal("round trip")
		}
	}
	for p, mode := range map[string]os.FileMode{dir: 0700, path: 0600} {
		if info, err := os.Stat(p); err != nil || info.Mode().Perm() != mode {
			t.Fatal("permissions")
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal("temporary file left behind")
	}
	for _, data := range []string{"", "null", "{}", "broken", `""`, `"a" garbage`, strings.Repeat("a", storeLimit+1)} {
		if os.WriteFile(path, []byte(data), 0600) != nil {
			t.Fatal("fixture")
		}
		if _, err := load(); err != Store {
			t.Fatal("corrupt store")
		}
	}
	if file.Save("valid") != nil || os.Chmod(path, 0) != nil {
		t.Fatal("fixture")
	}
	if _, err := load(); err != Store {
		t.Fatal("unreadable store")
	}
	if file.Remove() != nil || os.Mkdir(path, 0700) != nil {
		t.Fatal("fixture")
	}
	if _, err := load(); err != Store {
		t.Fatal("non-file store")
	}
}

func TestSafety(t *testing.T) {
	for _, s := range []string{"http://example.test", "https://user@example.test", "https:///nohost", "%"} {
		c := HTTP{Transport: socialtest.Handler(func(http.ResponseWriter, *http.Request) { t.Fatal("unsafe request sent") })}
		if _, err := c.Do(t.Context(), Request{URL: s}); err != BadInput {
			t.Fatal("invalid URL accepted")
		}
	}
	for _, status := range []int{301, 302, 303, 307, 308} {
		calls := 0
		c := HTTP{Transport: socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.Host != "example.test" || r.Header.Get("Authorization") != "Bearer private" || r.GetBody != nil {
				t.Fatal("unsafe replay")
			}
			w.Header().Set("Location", "https://other.test/")
			w.WriteHeader(status)
		})}
		_, err := c.Do(t.Context(), Request{URL: "https://example.test/private", Bearer: "private", Key: "key", JSON: "hidden"})
		if err != Rejected || calls != 1 {
			t.Fatal("redirect followed")
		}
	}
}

func TestTransportErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want Failure
	}{{errors.New("private https://example.test/secret"), Network}, {context.DeadlineExceeded, Timeout}} {
		n := 0
		c := HTTP{Transport: socialtest.Transport(func(r *http.Request) (*http.Response, error) { n++; r.Body.Close(); return nil, tc.err })}
		_, err := c.Do(t.Context(), Request{URL: "https://example.test/secret", JSON: "private"})
		if n != 1 || err != tc.want || strings.ContainsAny(err.Error(), "/ ") {
			t.Fatal("unsafe failure or replay")
		}
	}
	c := HTTP{Transport: socialtest.Handler(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, strings.Repeat("A", maxResponse+1)) })}
	if _, err := c.Do(t.Context(), Request{URL: "https://example.test"}); err != Network {
		t.Fatal("response not bounded")
	}
}

func TestRateLimit(t *testing.T) {
	for _, tc := range []struct {
		header, body string
		calls        int
		ok           bool
	}{
		{"0", "", 2, true}, {"", `{"retry_after":0}`, 2, true}, {"0", "", 2, false}, {"11", "", 1, false}, {"", "", 1, false}, {"NaN", "", 1, false}, {"-1", "", 1, false},
	} {
		n := 0
		c := HTTP{Transport: socialtest.Handler(func(w http.ResponseWriter, r *http.Request) {
			n++
			if r.Header.Get("Idempotency-Key") != "same" || r.GetBody != nil {
				t.Fatal("uncontrolled replay")
			}
			if n == 2 && tc.ok {
				return
			}
			w.Header().Set("Retry-After", tc.header)
			w.WriteHeader(429)
			io.WriteString(w, tc.body)
		})}
		_, err := c.Do(t.Context(), Request{URL: "https://example.test", JSON: "private", Key: "same"})
		if n != tc.calls || tc.ok && err != nil || !tc.ok && err != RateLimited {
			t.Fatal("incorrect retry policy")
		}
	}
	if d, ok := retryDelay(http.Header{"Retry-After": {"10"}}, nil); !ok || d != 10*time.Second {
		t.Fatal("10 second limit")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if Pause(ctx, time.Hour) != Timeout {
		t.Fatal("cancellation")
	}
}

func TestUncertainDeadline(t *testing.T) {
	calls := 0
	c := HTTP{Transport: socialtest.Transport(func(r *http.Request) (*http.Response, error) {
		calls++
		r.Body.Close()
		return nil, context.DeadlineExceeded
	})}
	_, err := c.Do(t.Context(), Request{URL: "https://post.test", JSON: "text", FinalPost: true})
	if err != Network || calls != 1 {
		t.Fatal("delivery uncertain after deadline")
	}
}

func TestStorePaths(t *testing.T) {
	for _, path := range []string{"", " ", "/", "/file", "./file", "dir/file/", "dir/../file", "dir/\x00"} {
		if _, err := NewFile(path); err != BadInput {
			t.Fatal("unsafe store path")
		}
	}
	dir := filepath.Join(t.TempDir(), "shared")
	if os.Mkdir(dir, 0700) != nil || os.Chmod(dir, 0755) != nil {
		t.Fatal("fixture")
	}
	file, err := NewFile(filepath.Join(dir, "account"))
	if err != nil || file.Save("private") != Store {
		t.Fatal("shared directory accepted")
	}
}
