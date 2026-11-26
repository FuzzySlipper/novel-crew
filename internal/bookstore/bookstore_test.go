package bookstore_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"novel-crew/internal/bookstore"
)

func TestPut(t *testing.T) {
	d := bookstore.Dir{Root: t.TempDir()}
	key := bookstore.Key{Commit: "abc123", Format: 1, Scene: "s01"}
	if got := d.Path(key); got != filepath.Join(d.Root, "packets", "abc123", "1", "s01.md") {
		t.Errorf("path = %s", got)
	}
	if res, err := d.Put(key, []byte("one")); err != nil || res != bookstore.Written {
		t.Fatalf("first put: %s, %v", res, err)
	}
	if res, err := d.Put(key, []byte("one")); err != nil || res != bookstore.Unchanged {
		t.Errorf("same bytes: %s, %v", res, err)
	}
	if _, err := d.Put(key, []byte("two")); !errors.Is(err, bookstore.ErrMismatch) {
		t.Errorf("different bytes: err = %v", err)
	}
	if data, _ := os.ReadFile(d.Path(key)); string(data) != "one" {
		t.Errorf("cached packet was replaced: %q", data)
	}
	entries, _ := os.ReadDir(filepath.Dir(d.Path(key)))
	if len(entries) != 1 {
		t.Errorf("leftover files: %v", entries)
	}
	if _, err := d.Put(bookstore.Key{Commit: "abc123", Scene: "s01"}, []byte("x")); err == nil {
		t.Error("a key without a format should be refused")
	}
}
