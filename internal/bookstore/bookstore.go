// Package bookstore keeps a book's built artefacts outside this repository:
// the packet cache, the runs, and the book's own files (its activity log,
// notes and lint results).
package bookstore

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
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
	// Get reads a cached packet.
	Get(key Key) ([]byte, error)
	// Path is where a packet is, or would be, stored.
	Path(key Key) string
}

// Runs holds runs: one directory per run, named by its ID.
type Runs interface {
	// CreateRun makes a new run directory with an ID of the form
	// <date>-<n>, the lowest n not yet used, and writes run.yml from what
	// runYML returns for that ID.
	CreateRun(date string, runYML func(id string) []byte) (string, error)
	// ReadRun reads a file of a run; a missing file's error satisfies
	// errors.Is(err, os.ErrNotExist).
	ReadRun(id, rel string) ([]byte, error)
	// WriteRun replaces a file of a run atomically.
	WriteRun(id, rel string, data []byte) error
	// AppendRun appends to a file of a run.
	AppendRun(id, rel string, data []byte) error
	// RemoveRun removes a run file; a missing one is not an error.
	RemoveRun(id, rel string) error
	// RunPath is a run file's location, for people.
	RunPath(id, rel string) string
	// ListRuns returns the run IDs, oldest first.
	ListRuns() ([]string, error)
}

// Files holds a book's own files, outside the packet cache and runs: the
// activity log, notes for agents, lint results per canon commit.
type Files interface {
	// ReadFile reads a book file; a missing file's error satisfies
	// errors.Is(err, os.ErrNotExist).
	ReadFile(rel string) ([]byte, error)
	// WriteFile replaces a book file atomically.
	WriteFile(rel string, data []byte) error
	// AppendFile appends to a book file under an exclusive lock, so writers
	// in different processes never interleave.
	AppendFile(rel string, data []byte) error
	// ListFiles returns the names of the files in a book directory, sorted;
	// none when it does not exist.
	ListFiles(dir string) ([]string, error)
	// FilePath is a book file's location, for people.
	FilePath(rel string) string
}

// Store is a book's whole store.
type Store interface {
	Packets
	Runs
	Files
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

// Get reads a cached packet.
func (d Dir) Get(key Key) ([]byte, error) { return os.ReadFile(d.Path(key)) }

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
	if err := writeAtomic(path, data); err != nil {
		return "", err
	}
	return Written, nil
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

var runID = regexp.MustCompile(`^[0-9]{8}-[1-9][0-9]*$`)

func (d Dir) runFile(id, rel string) (string, error) {
	if !runID.MatchString(id) {
		return "", fmt.Errorf("%q is not a run ID (date-n, such as 20261126-1)", id)
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if rel == "" || filepath.IsAbs(clean) || clean == "." || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("bad run file path %q", rel)
	}
	return filepath.Join(d.Root, "runs", id, clean), nil
}

// RunPath is a run file's location.
func (d Dir) RunPath(id, rel string) string {
	p, err := d.runFile(id, rel)
	if err != nil {
		return filepath.Join(d.Root, "runs", id)
	}
	return p
}

// CreateRun makes a run directory with the next free ID for the date.
func (d Dir) CreateRun(date string, runYML func(id string) []byte) (string, error) {
	runs := filepath.Join(d.Root, "runs")
	if err := os.MkdirAll(runs, 0o755); err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		id := fmt.Sprintf("%s-%d", date, n)
		if !runID.MatchString(id) {
			return "", fmt.Errorf("%q is not a date of the form YYYYMMDD", date)
		}
		err := os.Mkdir(filepath.Join(runs, id), 0o755)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return id, d.WriteRun(id, "run.yml", runYML(id))
	}
}

// ListRuns returns the run IDs, oldest first: by date, then number.
func (d Dir) ListRuns() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(d.Root, "runs"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && runID.MatchString(e.Name()) {
			ids = append(ids, e.Name())
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		di, ni, _ := strings.Cut(ids[i], "-")
		dj, nj, _ := strings.Cut(ids[j], "-")
		if di != dj {
			return di < dj
		}
		a, _ := strconv.Atoi(ni)
		b, _ := strconv.Atoi(nj)
		return a < b
	})
	return ids, nil
}

// ReadRun reads a run file.
func (d Dir) ReadRun(id, rel string) ([]byte, error) {
	p, err := d.runFile(id, rel)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

// WriteRun replaces a run file atomically. The run must exist.
func (d Dir) WriteRun(id, rel string, data []byte) error {
	p, err := d.runFile(id, rel)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(d.Root, "runs", id)); err != nil {
		return fmt.Errorf("run %s: %w", id, err)
	}
	return writeAtomic(p, data)
}

// RemoveRun removes a run file, if it is there.
func (d Dir) RemoveRun(id, rel string) error {
	p, err := d.runFile(id, rel)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// AppendRun appends to a run file, creating it if need be.
func (d Dir) AppendRun(id, rel string, data []byte) error {
	p, err := d.runFile(id, rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func (d Dir) bookFile(rel string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(rel))
	if rel == "" || filepath.IsAbs(clean) || clean == "." || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("bad book file path %q", rel)
	}
	first := strings.Split(filepath.ToSlash(clean), "/")[0]
	if first == "runs" || first == "packets" {
		return "", fmt.Errorf("%s is not a book file: runs and packets have their own methods", rel)
	}
	return filepath.Join(d.Root, clean), nil
}

// FilePath is a book file's location.
func (d Dir) FilePath(rel string) string {
	p, err := d.bookFile(rel)
	if err != nil {
		return d.Root
	}
	return p
}

// ReadFile reads a book file.
func (d Dir) ReadFile(rel string) ([]byte, error) {
	p, err := d.bookFile(rel)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

// WriteFile replaces a book file atomically.
func (d Dir) WriteFile(rel string, data []byte) error {
	p, err := d.bookFile(rel)
	if err != nil {
		return err
	}
	return writeAtomic(p, data)
}

// AppendFile appends to a book file under an exclusive lock.
func (d Dir) AppendFile(rel string, data []byte) error {
	p, err := d.bookFile(rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if err := lock(f); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ListFiles returns the file names in a book directory.
func (d Dir) ListFiles(dir string) ([]string, error) {
	p, err := d.bookFile(dir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}
