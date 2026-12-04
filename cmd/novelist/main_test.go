package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"novel-crew/internal/canon"
	"novel-crew/internal/canontest"
	"novel-crew/internal/config"
	"novel-crew/internal/model"
	"novel-crew/internal/service"
)

// harness is a configuration naming three books: salt-ledger (the fixture,
// read as a directory), salt-git (the fixture committed to a git repository,
// with a book store) and broken (an in-memory canon with a lint error).
type harness struct {
	env    env
	store  string
	canon  string // the salt-git canon repository
	out    *bytes.Buffer
	err    *bytes.Buffer
	writer *fakeWriter
	vars   map[string]string // environment variables besides NOVELIST_CONFIG
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "books.yml")
	store := filepath.Join(dir, "store")
	repo := canontest.GitRepo(t)
	body := "books:\n" +
		"  salt-ledger:\n    canon: " + canontest.Fixture() + "\n" +
		"  salt-git:\n    canon: " + repo + "\n    store: " + store + "\n" +
		"  broken:\n    canon: /nowhere\n    store: " + store + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	broken := canontest.Book([2]string{"s1", "changes:\n  - gives: {who: ben, item: lamp, to: ann}"})
	h := &harness{store: store, canon: repo, out: &bytes.Buffer{}, err: &bytes.Buffer{}}
	h.writer = &fakeWriter{}
	h.env = env{
		getenv: func(k string) string {
			if k == "NOVELIST_CONFIG" {
				return path
			}
			return h.vars[k]
		},
		stdout: h.out, stderr: h.err, readFile: os.ReadFile,
		deps: service.Deps{
			Canon: func(b config.Book) canon.Store {
				switch b.Name {
				case "broken":
					return canontest.AtCommit{Store: broken, Rev: "0123456789abcdef0123456789abcdef01234567"}
				case "salt-git", "fresh":
					return canon.GitStore{Dir: b.Canon}
				}
				return canon.DirStore{Dir: b.Canon}
			},
			Books: service.DirBookStore,
			Runners: func(name string) (model.Runner, error) {
				if name != "claude" && name != "codex" {
					return nil, &service.UsageError{Msg: "no runner " + name}
				}
				return model.Func(h.writer.run), nil
			},
			Clock: func() time.Time { return time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC) },
		},
	}
	return h
}

func (h *harness) run(args ...string) (int, string, string) {
	h.out.Reset()
	h.err.Reset()
	code := run(context.Background(), args, h.env)
	return code, h.out.String(), h.err.String()
}

func novelist(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	return newHarness(t).run(args...)
}

func TestLintClean(t *testing.T) {
	code, out, _ := novelist(t, "lint", "salt-ledger", "--worktree")
	if code != exitOK || !strings.Contains(out, "0 errors, 0 warnings") {
		t.Errorf("code %d, out %q", code, out)
	}
}

func TestLintFindingsAndFailOn(t *testing.T) {
	code, out, _ := novelist(t, "lint", "--worktree", "broken")
	if code != exitFindings || !strings.Contains(out, "state.item_not_carried") {
		t.Errorf("code %d, out %q", code, out)
	}
	code, _, _ = novelist(t, "lint", "broken", "--worktree", "--fail-on", "error")
	if code != exitFindings {
		t.Errorf("fail-on error: code %d", code)
	}
}

func TestLintJSON(t *testing.T) {
	code, out, _ := novelist(t, "lint", "broken", "--worktree", "--format", "json")
	if code != exitFindings {
		t.Fatalf("code %d", code)
	}
	var report struct {
		Canon    string         `json:"canon"`
		Counts   map[string]int `json:"counts"`
		Findings []struct {
			Code     string `json:"code"`
			Severity string `json:"severity"`
			Line     int    `json:"line"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if report.Canon != "0123456789abcdef0123456789abcdef01234567" || report.Counts["error"] != 1 || len(report.Findings) != 1 ||
		report.Findings[0].Severity != "error" || report.Findings[0].Line == 0 {
		t.Errorf("report = %+v", report)
	}
}

func TestState(t *testing.T) {
	code, out, errOut := novelist(t, "state", "salt-ledger", "mara", "--at", "s05", "--worktree")
	if code != exitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	for _, want := range []string{
		"mara at the start of s05, canon worktree",
		"reading order  chapter 2, scene 3",
		"timeline       7 of 7, The audit",
		"brother-drowned: Mara's brother drowned on the outer reef when the light failed., since s04",
		"carries        brass-key",
		"relationships  sela → wary of, since s01",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestStateWarnsOnLintErrors(t *testing.T) {
	code, _, errOut := novelist(t, "state", "broken", "ann", "--at", "s1", "--worktree")
	if code != exitOK || !strings.Contains(errOut, "1 lint errors") {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
}

func TestStateJSON(t *testing.T) {
	_, out, _ := novelist(t, "state", "salt-ledger", "tobin", "--at", "s05", "--worktree", "--format", "json")
	var r service.StateReport
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	if r.Place == nil || r.Place.ID != "tobin-loft" || r.Place.Since != "s02" || len(r.Carries) != 0 || r.TimelineIndex != 7 || r.Event != "s05" {
		t.Errorf("report = %+v", r)
	}
}

func TestStateAtReplayAndEvent(t *testing.T) {
	code, out, _ := novelist(t, "state", "salt-ledger", "tobin", "--at", "s06", "--worktree")
	if code != exitOK || !strings.Contains(out, "timeline       event s05, 7 of 7, The audit") {
		t.Errorf("replay: code %d\n%s", code, out)
	}
	code, out, _ = novelist(t, "state", "salt-ledger", "sela", "--at", "s03", "--worktree")
	if code != exitOK || !strings.Contains(out, "bond-store-burned: The bond store burned, with the season's tithe cloth inside., since bond-store-fire") {
		t.Errorf("offstage event: code %d\n%s", code, out)
	}
	code, out, _ = novelist(t, "state", "salt-ledger", "mara", "--at", "bond-store-fire", "--worktree")
	if code != exitOK || strings.Contains(out, "reading order") || !strings.Contains(out, "timeline       5 of 7, The audit") {
		t.Errorf("event: code %d\n%s", code, out)
	}
}

func TestUsageErrors(t *testing.T) {
	cases := [][]string{
		{"lint"},
		{"lint", "salt-ledger", "--format", "xml"},
		{"lint", "salt-ledger", "--canon", "HEAD", "--worktree"},
		{"lint", "salt-ledger", "--fail-on", "fatal"},
		{"lint", "nobody", "--worktree"},
		{"state", "salt-ledger", "mara"},
		{"state", "salt-ledger", "mara", "--at", "s99", "--worktree"},
		{"state", "salt-ledger", "quay", "--at", "s01", "--worktree"},
		{"write", "salt-ledger"},
		{"frobnicate"},
	}
	for _, args := range cases {
		if code, _, _ := novelist(t, args...); code != exitUsage {
			t.Errorf("%v: code %d, want %d", args, code, exitUsage)
		}
	}
}

func TestReadErrors(t *testing.T) {
	h := newHarness(t)
	h.env.getenv = func(k string) string {
		if k == "NOVELIST_CONFIG" {
			return filepath.Join(t.TempDir(), "absent.yml")
		}
		return ""
	}
	if code, _, _ := h.run("lint", "x"); code != exitRead {
		t.Errorf("missing config: code %d", code)
	}
	// A configured canon that is not a git repository.
	h = newHarness(t)
	h.env.deps.Canon = func(b config.Book) canon.Store { return canon.GitStore{Dir: t.TempDir()} }
	if code, _, _ := h.run("lint", "salt-ledger", "--canon", "HEAD"); code != exitRead {
		t.Errorf("unreadable canon: code %d", code)
	}
}

func TestCompile(t *testing.T) {
	h := newHarness(t)
	code, out, errOut := h.run("compile", "salt-git")
	if code != exitOK {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out, "6 packets: 6 written, 0 unchanged, 0 over budget, 0 failed") {
		t.Errorf("first compile:\n%s", out)
	}
	files, _ := filepath.Glob(filepath.Join(h.store, "packets", "*", "2", "*.md"))
	if len(files) != 6 {
		t.Errorf("packet files = %v", files)
	}
	// Compiling again finds the same bytes already cached.
	if code, out, _ = h.run("compile", "salt-git", "--scenes", "s02..s04,s06"); code != exitOK || !strings.Contains(out, "4 packets: 0 written, 4 unchanged") {
		t.Errorf("second compile: code %d\n%s", code, out)
	}
	// A cached packet that differs is refused, not replaced.
	target := filepath.Join(filepath.Dir(files[0]), "s01.md")
	if err := os.WriteFile(target, []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ = h.run("compile", "salt-git", "--scenes", "s01"); code != exitFindings || !strings.Contains(out, "without a packet format bump") {
		t.Errorf("mismatch: code %d\n%s", code, out)
	}
}

func TestCompileJSON(t *testing.T) {
	code, out, _ := novelist(t, "compile", "salt-git", "--scenes", "s05", "--format", "json")
	var r service.CompileReport
	if err := json.Unmarshal([]byte(out), &r); err != nil || code != exitOK {
		t.Fatalf("code %d, %v\n%s", code, err, out)
	}
	if len(r.Scenes) != 1 || r.Scenes[0].Status != "written" || r.Scenes[0].Tokens == 0 || r.Format != 2 || len(r.Canon) != 40 {
		t.Errorf("report = %+v", r)
	}
}

func TestCompileRefusals(t *testing.T) {
	if code, out, _ := novelist(t, "compile", "broken", "--canon", "HEAD"); code != exitFindings || !strings.Contains(out, "compile refused: the canon has 1 lint errors") {
		t.Errorf("lint errors: code %d\n%s", code, out)
	}
	for _, args := range [][]string{
		{"compile", "salt-ledger"},                         // no store
		{"compile", "salt-git", "--scenes", "s09"},         // unknown scene
		{"compile", "salt-git", "--scenes", "s04..s02"},    // backwards range
		{"compile", "salt-git", "--canon", canon.Worktree}, // compile pins a commit
		{"compile", "salt-git", "--worktree"},
		{"compile"},
	} {
		if code, _, _ := novelist(t, args...); code != exitUsage {
			t.Errorf("%v: code %d, want %d", args, code, exitUsage)
		}
	}
}

func TestHelp(t *testing.T) {
	code, out, _ := novelist(t)
	if code != exitOK || !strings.Contains(out, "usage: novelist") {
		t.Errorf("code %d, out %q", code, out)
	}
}
