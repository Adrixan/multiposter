package social

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// File names one JSON file in a dedicated app-private directory.
type File string

func NewFile(path string) (File, error) {
	if strings.TrimSpace(path) == "" || filepath.Clean(path) != path || filepath.Dir(path) == "." || filepath.Dir(path) == "/" || strings.ContainsRune(path, 0) {
		return "", BadInput
	}
	return File(path), nil
}

const storeLimit = 1 << 20

// Load distinguishes an absent session from a damaged or inaccessible one.
func Load[T any](file File, valid func(T) bool) (T, error) {
	var zero, v T
	info, err := os.Lstat(string(file))
	if errors.Is(err, os.ErrNotExist) {
		return zero, SignedOut
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || !privateDir(filepath.Dir(string(file))) {
		return zero, Store
	}
	f, err := os.Open(string(file))
	if err != nil {
		return zero, Store
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, storeLimit+1))
	if err != nil || len(b) > storeLimit || !utf8.Valid(b) || json.Unmarshal(b, &v) != nil || !valid(v) {
		return zero, Store
	}
	return v, nil
}

func privateDir(dir string) bool {
	info, err := os.Lstat(dir)
	return err == nil && info.IsDir() && info.Mode().Perm() == 0700
}

func (file File) Save(v any) error {
	data, err := json.Marshal(v)
	if err != nil || len(data) > storeLimit {
		return Store
	}
	path := string(file)
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return Store
	}
	// Do not change permissions on a caller-supplied shared directory.
	if !privateDir(dir) {
		return Store
	}
	f, err := os.CreateTemp(dir, ".session-*")
	if err != nil {
		return Store
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil || os.Rename(f.Name(), path) != nil {
		return Store
	}
	return nil
}

func (file File) Remove() error {
	info, err := os.Lstat(string(file))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || os.Remove(string(file)) != nil {
		return Store
	}
	return nil
}

// Unlink clears the local copy even if revocation failed. Local failures take precedence.
func (file File) Unlink(remote error) error {
	if file.Remove() != nil || remote == Store {
		return Store
	}
	if remote != nil {
		return RemoteLogoutFailed
	}
	return nil
}
