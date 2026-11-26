package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"novel-crew/internal/canon"
	"novel-crew/internal/canontest"
	"novel-crew/internal/config"
	"novel-crew/internal/service"
)

// setup writes a configuration naming two books: salt-ledger (the fixture,
// read as a directory) and broken (an in-memory canon with a lint error).
func setup(t *testing.T) (func(string) string, service.StoreOpener) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "books.yml")
	body := "books:\n  salt-ledger:\n    canon: " + canontest.Fixture() + "\n  broken:\n    canon: /nowhere\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	getenv := func(k string) string {
		if k == "NOVELIST_CONFIG" {
			return path
		}
		return ""
	}
	broken := canontest.Book([2]string{"s1", "changes:\n  - gives: {who: ben, item: lamp, to: ann}"})
	open := func(b config.Book) canon.Store {
		if b.Name == "broken" {
			return broken
		}
		return canon.DirStore{Dir: b.Canon}
	}
	return getenv, open
}

func novelist(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	getenv, open := setup(t)
	var out, errOut bytes.Buffer
	code := run(context.Background(), args, getenv, &out, &errOut, open)
	return code, out.String(), errOut.String()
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
	if report.Canon != canon.Worktree || report.Counts["error"] != 1 || len(report.Findings) != 1 ||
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
		"timeline       6 of 6, The audit",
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
	if r.Place == nil || r.Place.ID != "tobin-loft" || r.Place.Since != "s02" || len(r.Carries) != 0 || r.TimelineIndex != 6 || r.Event != "s05" {
		t.Errorf("report = %+v", r)
	}
}

func TestStateAtReplayAndEvent(t *testing.T) {
	code, out, _ := novelist(t, "state", "salt-ledger", "tobin", "--at", "s06", "--worktree")
	if code != exitOK || !strings.Contains(out, "timeline       event s05, 6 of 6, The audit") {
		t.Errorf("replay: code %d\n%s", code, out)
	}
	code, out, _ = novelist(t, "state", "salt-ledger", "sela", "--at", "s03", "--worktree")
	if code != exitOK || !strings.Contains(out, "bond-store-burned: The bond store burned, with the season's tithe cloth inside., since bond-store-fire") {
		t.Errorf("offstage event: code %d\n%s", code, out)
	}
	code, out, _ = novelist(t, "state", "salt-ledger", "mara", "--at", "bond-store-fire", "--worktree")
	if code != exitOK || strings.Contains(out, "reading order") || !strings.Contains(out, "timeline       4 of 6, The audit") {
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
		{"compile", "salt-ledger"},
		{"frobnicate"},
	}
	for _, args := range cases {
		if code, _, _ := novelist(t, args...); code != exitUsage {
			t.Errorf("%v: code %d, want %d", args, code, exitUsage)
		}
	}
}

func TestReadErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	missing := func(k string) string {
		if k == "NOVELIST_CONFIG" {
			return filepath.Join(t.TempDir(), "absent.yml")
		}
		return ""
	}
	if code := run(context.Background(), []string{"lint", "x"}, missing, &out, &errOut, service.GitStores); code != exitRead {
		t.Errorf("missing config: code %d", code)
	}
	// A configured canon that is not a git repository.
	getenv, _ := setup(t)
	if code := run(context.Background(), []string{"lint", "salt-ledger", "--canon", "HEAD"}, getenv, &out, &errOut, func(b config.Book) canon.Store {
		return canon.GitStore{Dir: t.TempDir()}
	}); code != exitRead {
		t.Errorf("unreadable canon: code %d", code)
	}
}

func TestHelp(t *testing.T) {
	code, out, _ := novelist(t)
	if code != exitOK || !strings.Contains(out, "usage: novelist") {
		t.Errorf("code %d, out %q", code, out)
	}
}
