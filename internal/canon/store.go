package canon

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Worktree is the revision name for a canon read from the working tree rather
// than a commit. Lint and state accept it; compile does not.
const Worktree = "worktree"

// File is one canon file at a revision.
type File struct {
	// Path is repository-relative, with forward slashes.
	Path string
	// Blob is the file's git blob hash, the same whether read from a commit or
	// the working tree.
	Blob string
	Data []byte
}

// Snapshot is the canon's wiki/ Markdown files at one revision.
type Snapshot struct {
	// Rev is the full commit hash, or Worktree.
	Rev   string
	Files []File
}

// Store reads canon snapshots.
type Store interface {
	Snapshot(ctx context.Context, rev string) (Snapshot, error)
}

// ReadError means the canon could not be read at all (missing repository, bad
// revision), as distinct from canon that reads but has findings.
type ReadError struct{ Err error }

func (e *ReadError) Error() string { return e.Err.Error() }
func (e *ReadError) Unwrap() error { return e.Err }

// IsReadError reports whether err is a ReadError.
func IsReadError(err error) bool {
	var re *ReadError
	return errors.As(err, &re)
}

// wanted reports whether a repository path is a wiki Markdown file novelist
// reads: under wiki/, ending .md, outside any dot-folder or .assets folder.
func wanted(p string) bool {
	if !strings.HasPrefix(p, "wiki/") || !strings.HasSuffix(p, ".md") {
		return false
	}
	for _, part := range strings.Split(path.Dir(p), "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".assets") {
			return false
		}
	}
	return true
}

// BlobHash computes git's blob hash for data.
func BlobHash(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// GitStore reads canon from commits of a git repository, without a checkout.
// With rev Worktree it reads the working tree instead.
type GitStore struct {
	Dir string
}

// Snapshot reads the canon at rev.
func (g GitStore) Snapshot(ctx context.Context, rev string) (Snapshot, error) {
	if rev == Worktree {
		return DirStore{Dir: g.Dir}.Snapshot(ctx, rev)
	}
	if rev == "" {
		rev = "HEAD"
	}
	commit, err := g.git(ctx, nil, "rev-parse", "--verify", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return Snapshot{}, &ReadError{fmt.Errorf("canon revision %q in %s: %w", rev, g.Dir, err)}
	}
	sha := strings.TrimSpace(string(commit))
	tree, err := g.git(ctx, nil, "ls-tree", "-r", "-z", "--full-tree", sha, "--", "wiki")
	if err != nil {
		return Snapshot{}, &ReadError{fmt.Errorf("listing canon at %s: %w", sha, err)}
	}
	var files []File
	for _, entry := range bytes.Split(tree, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		meta, p, ok := strings.Cut(string(entry), "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 || fields[1] != "blob" || !wanted(p) {
			continue
		}
		files = append(files, File{Path: p, Blob: fields[2]})
	}
	if err := g.readBlobs(ctx, files); err != nil {
		return Snapshot{}, &ReadError{err}
	}
	return Snapshot{Rev: sha, Files: files}, nil
}

func (g GitStore) readBlobs(ctx context.Context, files []File) error {
	if len(files) == 0 {
		return nil
	}
	var in bytes.Buffer
	for _, f := range files {
		in.WriteString(f.Blob + "\n")
	}
	out, err := g.git(ctx, &in, "cat-file", "--batch")
	if err != nil {
		return fmt.Errorf("reading canon blobs: %w", err)
	}
	r := bufio.NewReader(bytes.NewReader(out))
	for i := range files {
		header, err := r.ReadString('\n')
		if err != nil {
			return fmt.Errorf("reading blob %s: %w", files[i].Blob, err)
		}
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[0] != files[i].Blob {
			return fmt.Errorf("unexpected cat-file header %q", strings.TrimSpace(header))
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil {
			return fmt.Errorf("bad blob size in %q", strings.TrimSpace(header))
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(r, data); err != nil {
			return fmt.Errorf("reading blob %s: %w", files[i].Blob, err)
		}
		if _, err := r.ReadByte(); err != nil { // the newline after each blob
			return fmt.Errorf("reading blob %s: %w", files[i].Blob, err)
		}
		files[i].Data = data
	}
	return nil
}

func (g GitStore) git(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", g.Dir}, args...)...)
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, err
	}
	return out, nil
}

// DirStore reads canon from a directory on disk. Its only revision is
// Worktree.
type DirStore struct {
	Dir string
}

// Snapshot reads the directory's wiki/ files.
func (d DirStore) Snapshot(_ context.Context, rev string) (Snapshot, error) {
	if rev != Worktree && rev != "" {
		return Snapshot{}, &ReadError{fmt.Errorf("a directory canon has only the %q revision, not %q", Worktree, rev)}
	}
	root := filepath.Join(d.Dir, "wiki")
	if _, err := os.Stat(root); err != nil {
		return Snapshot{}, &ReadError{fmt.Errorf("canon at %s: %w", d.Dir, err)}
	}
	var files []File
	err := filepath.WalkDir(root, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(d.Dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			name := entry.Name()
			if p != root && (strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".assets")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !wanted(rel) {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files = append(files, File{Path: rel, Blob: BlobHash(data), Data: data})
		return nil
	})
	if err != nil {
		return Snapshot{}, &ReadError{fmt.Errorf("reading canon at %s: %w", d.Dir, err)}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return Snapshot{Rev: Worktree, Files: files}, nil
}

// MemStore is an in-memory canon for tests: repository paths to contents.
type MemStore map[string]string

// Snapshot returns the files, as revision Worktree.
func (m MemStore) Snapshot(_ context.Context, _ string) (Snapshot, error) {
	var files []File
	for p, body := range m {
		if wanted(p) {
			files = append(files, File{Path: p, Blob: BlobHash([]byte(body)), Data: []byte(body)})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return Snapshot{Rev: Worktree, Files: files}, nil
}

// History answers questions about the canon's commits, for checks such as
// "this canon fix came after the run". Stores that keep no history do not
// implement it.
type History interface {
	// Descends reports whether commit exists and has ancestor in its
	// history (a commit descends from itself).
	Descends(ctx context.Context, commit, ancestor string) (bool, error)
}

// Descends reports whether commit exists and descends from ancestor.
func (g GitStore) Descends(ctx context.Context, commit, ancestor string) (bool, error) {
	if _, err := g.git(ctx, nil, "rev-parse", "--verify", "--end-of-options", commit+"^{commit}"); err != nil {
		return false, fmt.Errorf("%s is not a commit in the canon", commit)
	}
	cmd := exec.CommandContext(ctx, "git", "-C", g.Dir, "merge-base", "--is-ancestor", ancestor, commit)
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return false, nil
	}
	return false, fmt.Errorf("checking %s against %s: %w", commit, ancestor, err)
}

// InitRepo makes dir a git repository on branch main, commits everything in
// it with the given message (as the user's own git identity), and returns
// the commit.
func InitRepo(ctx context.Context, dir, message string) (string, error) {
	g := GitStore{Dir: dir}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", message}} {
		if _, err := g.git(ctx, nil, args...); err != nil {
			return "", fmt.Errorf("git %s in %s: %w", args[0], dir, err)
		}
	}
	out, err := g.git(ctx, nil, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Commit is one commit of the canon repository.
type Commit struct {
	Hash    string    `json:"hash"`
	Parent  string    `json:"parent,omitempty"` // the first parent; none for the first commit
	Author  string    `json:"author"`
	Time    time.Time `json:"time"`
	Subject string    `json:"subject"`
	// Trail is the den-wiki trail the subject names, as (trail:NAME).
	Trail string   `json:"trail,omitempty"`
	Files []string `json:"files"`
}

// Log reads the canon's history, for showing who changed what. Stores that
// keep no history do not implement it.
type Log interface {
	// Log returns up to n commits reachable from HEAD, newest first.
	Log(ctx context.Context, n int) ([]Commit, error)
	// Head returns the commit HEAD points at.
	Head(ctx context.Context) (string, error)
}

var trailRef = regexp.MustCompile(`\(trail:([^)\s]+)\)`)

// Head returns HEAD's commit.
func (g GitStore) Head(ctx context.Context) (string, error) {
	out, err := g.git(ctx, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", &ReadError{fmt.Errorf("canon HEAD in %s: %w", g.Dir, err)}
	}
	return strings.TrimSpace(string(out)), nil
}

// Log returns the newest n commits with the files each changed.
func (g GitStore) Log(ctx context.Context, n int) ([]Commit, error) {
	out, err := g.git(ctx, nil, "log", "-n", strconv.Itoa(n), "--no-renames", "--name-only",
		"--format=%x1e%H%x1f%P%x1f%an%x1f%aI%x1f%s", "HEAD")
	if err != nil {
		return nil, &ReadError{fmt.Errorf("canon history in %s: %w", g.Dir, err)}
	}
	var commits []Commit
	for _, rec := range strings.Split(string(out), "\x1e") {
		if strings.TrimSpace(rec) == "" {
			continue
		}
		header, files, _ := strings.Cut(rec, "\n")
		f := strings.Split(header, "\x1f")
		if len(f) != 5 {
			return nil, fmt.Errorf("unexpected git log record %q", header)
		}
		t, _ := time.Parse(time.RFC3339, f[3])
		c := Commit{Hash: f[0], Author: f[2], Time: t, Subject: f[4], Files: []string{}}
		if parents := strings.Fields(f[1]); len(parents) > 0 {
			c.Parent = parents[0]
		}
		if m := trailRef.FindStringSubmatch(c.Subject); m != nil {
			c.Trail = m[1]
		}
		for _, line := range strings.Split(files, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				c.Files = append(c.Files, line)
			}
		}
		commits = append(commits, c)
	}
	return commits, nil
}
