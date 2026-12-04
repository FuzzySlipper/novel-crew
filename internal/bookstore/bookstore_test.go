package bookstore_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

func TestRuns(t *testing.T) {
	d := bookstore.Dir{Root: t.TempDir()}
	id, err := d.CreateRun("20261126", func(id string) []byte { return []byte("id: " + id + "\n") })
	if err != nil || id != "20261126-1" {
		t.Fatalf("first run: %s, %v", id, err)
	}
	if id2, _ := d.CreateRun("20261126", func(string) []byte { return nil }); id2 != "20261126-2" {
		t.Errorf("second run = %s", id2)
	}
	if data, err := d.ReadRun(id, "run.yml"); err != nil || string(data) != "id: 20261126-1\n" {
		t.Errorf("run.yml = %q, %v", data, err)
	}
	if err := d.WriteRun(id, "prose/s01.md", []byte("text")); err != nil {
		t.Fatal(err)
	}
	d.AppendRun(id, "usage.jsonl", []byte("a\n"))
	d.AppendRun(id, "usage.jsonl", []byte("b\n"))
	if data, _ := d.ReadRun(id, "usage.jsonl"); string(data) != "a\nb\n" {
		t.Errorf("usage = %q", data)
	}
	if _, err := d.ReadRun(id, "prose/s02.md"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: err = %v", err)
	}
	for _, bad := range [][2]string{{"../x", "run.yml"}, {id, "../../escape"}, {id, "/etc/passwd"}, {id, ""}} {
		if _, err := d.ReadRun(bad[0], bad[1]); err == nil || errors.Is(err, os.ErrNotExist) {
			t.Errorf("ReadRun(%q, %q) should be refused, got %v", bad[0], bad[1], err)
		}
	}
	if err := d.WriteRun("20261126-9", "x", nil); err == nil {
		t.Error("writing into a run that does not exist should fail")
	}
	if _, err := d.CreateRun("Nov26", func(string) []byte { return nil }); err == nil {
		t.Error("a bad date should fail")
	}
}

func TestAppendFileFromManyWriters(t *testing.T) {
	d := bookstore.Dir{Root: t.TempDir()}
	line := strings.Repeat("x", 9000) + "\n" // longer than a pipe buffer
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := d.AppendFile("activity.jsonl", []byte(line)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	data, err := d.ReadFile("activity.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != strings.Repeat(line, 20) {
		t.Error("appends interleaved")
	}
	if _, err := d.ReadFile("runs/20261126-1/run.yml"); err == nil {
		t.Error("book files must not reach into runs")
	}
	if names, err := d.ListFiles("notes"); err != nil || names != nil {
		t.Errorf("missing dir: %v %v", names, err)
	}
}
