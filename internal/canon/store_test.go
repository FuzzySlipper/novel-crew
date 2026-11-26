package canon_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"novel-crew/internal/canon"
	"novel-crew/internal/canontest"
)

func gitRepo(t *testing.T) string { return canontest.GitRepo(t) }

func TestGitStoreMatchesDirStore(t *testing.T) {
	dir := gitRepo(t)
	ctx := context.Background()
	fromGit, err := canon.GitStore{Dir: dir}.Snapshot(ctx, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	fromDir, err := canon.DirStore{Dir: dir}.Snapshot(ctx, canon.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(fromGit.Rev) != 40 {
		t.Errorf("git rev = %q, want a full commit hash", fromGit.Rev)
	}
	if len(fromGit.Files) != len(fromDir.Files) || len(fromGit.Files) == 0 {
		t.Fatalf("git has %d files, dir has %d", len(fromGit.Files), len(fromDir.Files))
	}
	for i := range fromGit.Files {
		g, d := fromGit.Files[i], fromDir.Files[i]
		if g.Path != d.Path || g.Blob != d.Blob || string(g.Data) != string(d.Data) {
			t.Errorf("file %d differs: git %s %s, dir %s %s", i, g.Path, g.Blob, d.Path, d.Blob)
		}
	}
}

func TestGitStoreReadsCommitsNotWorktree(t *testing.T) {
	dir := gitRepo(t)
	ctx := context.Background()
	page := filepath.Join(dir, "wiki", "places", "reef-light.md")
	if err := os.WriteFile(page, []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := canon.GitStore{Dir: dir}
	committed, err := store.Snapshot(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	worktree, err := store.Snapshot(ctx, canon.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	find := func(s canon.Snapshot) string {
		for _, f := range s.Files {
			if f.Path == "wiki/places/reef-light.md" {
				return string(f.Data)
			}
		}
		return ""
	}
	if find(committed) == "changed\n" {
		t.Error("HEAD snapshot saw an uncommitted edit")
	}
	if find(worktree) != "changed\n" || worktree.Rev != canon.Worktree {
		t.Error("worktree snapshot did not see the edit")
	}
}

func TestGitStoreBadRevision(t *testing.T) {
	dir := gitRepo(t)
	_, err := canon.GitStore{Dir: dir}.Snapshot(context.Background(), "no-such-branch")
	if !canon.IsReadError(err) {
		t.Fatalf("err = %v, want a ReadError", err)
	}
	_, err = canon.GitStore{Dir: t.TempDir()}.Snapshot(context.Background(), "HEAD")
	if !canon.IsReadError(err) {
		t.Fatalf("not a repository: err = %v, want a ReadError", err)
	}
}
