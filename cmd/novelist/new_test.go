package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hermeticGit gives git an empty global config and a test identity.
func hermeticGit(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "gitconfig")
	os.WriteFile(empty, nil, 0o644)
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "test")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "test@example.invalid")
	}
}

func TestNewBook(t *testing.T) {
	hermeticGit(t)
	h := newHarness(t)
	root := t.TempDir()
	canonDir, storeDir := filepath.Join(root, "canon"), filepath.Join(root, "store")
	code, out, errOut := h.run("new", "fresh", "--canon", canonDir, "--store", storeDir, "--title", "A Fresh Book")
	if code != exitOK {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out, "made fresh (A Fresh Book)") || !strings.Contains(out, "novelist lint fresh --worktree") || strings.Contains(out, "error") {
		t.Errorf("output:\n%s", out)
	}
	cfg, _ := os.ReadFile(h.env.getenv("NOVELIST_CONFIG"))
	if !strings.Contains(string(cfg), "fresh:\n    canon: "+canonDir) || !strings.Contains(string(cfg), "salt-git:") {
		t.Errorf("config:\n%s", cfg)
	}
	if _, err := os.Stat(filepath.Join(canonDir, ".git")); err != nil {
		t.Error("the canon is not a git repository")
	}
	// The new book is usable straight away.
	if code, out, _ := h.run("lint", "fresh"); code != exitOK || !strings.Contains(out, "0 errors, 0 warnings, 0 info") {
		t.Errorf("lint: code %d\n%s", code, out)
	}
	if code, out, _ := h.run("compile", "fresh"); code != exitOK || !strings.Contains(out, "0 packets") {
		t.Errorf("compile: code %d\n%s", code, out)
	}
	for _, args := range [][]string{
		{"new", "fresh", "--canon", filepath.Join(root, "c2"), "--store", filepath.Join(root, "s2")}, // name taken
		{"new", "other", "--canon", canonDir, "--store", filepath.Join(root, "s3")},                  // canon not empty
		{"new", "Bad_Name", "--canon", filepath.Join(root, "c4"), "--store", filepath.Join(root, "s4")},
		{"new", "other", "--canon", filepath.Join(root, "c5")},
	} {
		if code, _, _ := h.run(args...); code != exitUsage {
			t.Errorf("%v: code %d, want %d", args, code, exitUsage)
		}
	}
}

func TestNewBookWithoutConfig(t *testing.T) {
	hermeticGit(t)
	h := newHarness(t)
	path := filepath.Join(t.TempDir(), "novelist", "books.yml")
	h.env.getenv = func(k string) string {
		if k == "NOVELIST_CONFIG" {
			return path
		}
		return ""
	}
	root := t.TempDir()
	if code, out, errOut := h.run("new", "fresh", "--canon", filepath.Join(root, "c"), "--store", filepath.Join(root, "s")); code != exitOK {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.HasPrefix(string(data), "books:\n  fresh:\n") {
		t.Errorf("config = %q, %v", data, err)
	}
}
