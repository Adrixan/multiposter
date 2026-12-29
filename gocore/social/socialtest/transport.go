// Package socialtest serves client requests in memory, without a listening socket.
package socialtest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type Handler func(http.ResponseWriter, *http.Request)

func (h Handler) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	w := httptest.NewRecorder()
	h(w, req)
	return w.Result(), nil
}

type Transport func(*http.Request) (*http.Response, error)

func (f Transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func Body(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var v map[string]any
	if json.NewDecoder(r.Body).Decode(&v) != nil {
		t.Fatal("invalid JSON request")
	}
	return v
}

func File(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "private.jpg")
	if os.WriteFile(path, data, 0600) != nil {
		t.Fatal("write test fixture")
	}
	return path
}

func CheckFile(t *testing.T, r *http.Request, field string) {
	t.Helper()
	file, h, err := r.FormFile(field)
	if err != nil {
		t.Fatal("missing multipart file")
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil || string(data) != "jpeg" || h.Filename != "photo.jpg" || h.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatal("incorrect multipart file")
	}
}
