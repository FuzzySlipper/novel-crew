// Package bookstore keeps a book's built artefacts outside this repository:
// the packet cache now, and runs later.
package bookstore

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// Key names one cached packet.
type Key struct {
	Commit string
	Format int
	Scene  string
}

// Put results.
const (
	Written   = "written"
	Unchanged = "unchanged"
)

// ErrMismatch means a cached packet exists for the same canon commit and
// format with different bytes. Compiling is deterministic, so either the
// compiler's output changed without a format bump or the cache was edited.
var ErrMismatch = errors.New("a different packet is already cached for this commit and format: compile output changed without a packet format bump, or the cache was edited")

// Packets is the packet cache.
type Packets interface {
	// Put stores a packet, returning Written or Unchanged. It never replaces
	// a cached packet with different bytes.
	Put(key Key, data []byte) (string, error)
	// Path is where a packet is, or would be, stored.
	Path(key Key) string
}

// Dir is a book store on disk:
//
//	<root>/packets/<canon-commit>/<format>/<scene>.md
type Dir struct {
	Root string
}

// Path returns a packet's file.
func (d Dir) Path(key Key) string {
	return filepath.Join(d.Root, "packets", key.Commit, strconv.Itoa(key.Format), key.Scene+".md")
}

// Put writes a packet atomically, unless the same bytes are already there.
func (d Dir) Put(key Key, data []byte) (string, error) {
	if key.Commit == "" || key.Scene == "" || key.Format <= 0 {
		return "", fmt.Errorf("incomplete packet key %+v", key)
	}
	path := d.Path(key)
	existing, err := os.ReadFile(path)
	switch {
	case err == nil && bytes.Equal(existing, data):
		return Unchanged, nil
	case err == nil:
		return "", fmt.Errorf("%s: %w", path, ErrMismatch)
	case !errors.Is(err, os.ErrNotExist):
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+key.Scene+"-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return Written, nil
}
