package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const checkerRoles = `  checkers:
    spec: {runner: codex, model: terra, prompt: check/spec/v1}
    continuity: {runner: codex, model: terra, prompt: check/continuity/v1}
    polish: {runner: claude, model: haiku, prompt: check/polish/v1}
`

func TestRunChecksAndReports(t *testing.T) {
	h := newHarness(t)
	code, out, errOut := h.run("run", "salt-git", "--config", h.config(t, runConfig+checkerRoles), "--scenes", "s01..s02")
	if code != exitOK {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	for _, want := range []string{"checked with length, polish, spec, continuity", "s01      spec        1 errors, 0 warnings, 0 notes, 1 dropped", "s02      length      0 errors, 1 warnings"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if len(h.writer.checks) != 6 {
		t.Errorf("checker calls = %v", h.writer.checks)
	}
	findings := h.runFile(t, "20261126-1", "findings/s01.yml")
	for _, want := range []string{"id: length-1", "id: spec-1", "id: spec-2", "dropped: true", "prompt: check/spec/v1"} {
		if !strings.Contains(findings, want) {
			t.Errorf("findings lack %q:\n%s", want, findings)
		}
	}
	if polish := h.runFile(t, "20261126-1", "polish/s01.yml"); !strings.Contains(polish, "figure: 1") || !strings.Contains(polish, "model_marks: true") {
		t.Errorf("polish:\n%s", polish)
	}
	if usage := h.runFile(t, "20261126-1", "usage.jsonl"); !strings.Contains(usage, `"role":"check/spec","scene":"s01","attempt":1,"runner":"codex"`) {
		t.Errorf("usage:\n%s", usage)
	}

	// Triage s01: one good latitude verdict, one canon fix in a later
	// canon commit, one canon fix naming a commit that does not exist.
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", h.canon, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		data, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(data))
	}
	git("commit", "-q", "--allow-empty", "-m", "fold in the gull")
	later := git("rev-parse", "HEAD")
	triage := "inv-1: {verdict: latitude, latitude: the weather, by: patch}\n"
	os.MkdirAll(filepath.Join(h.store, "runs", "20261126-1", "triage"), 0o755)
	os.WriteFile(filepath.Join(h.store, "runs", "20261126-1", "triage", "s01.yml"), []byte(triage), 0o644)
	os.WriteFile(filepath.Join(h.store, "runs", "20261126-1", "triage", "s02.yml"), []byte("inv-1: {verdict: canon_fix, commit: "+later+", by: planner}\ninv-2: {verdict: canon_fix, commit: deadbeef, by: planner}\n"), 0o644)

	code, out, errOut = h.run("report", "salt-git", "20261126-1")
	if code != exitOK {
		t.Fatalf("report: code %d\n%s", code, errOut)
	}
	for _, want := range []string{
		"# Run 20261126-1 of salt-git",
		"- Writer: claude haiku (writer/v1)",
		"| s01 | 15 | 1800±300 | 1 | 0 | 0 | 0 | 0 | 0 | 1w | 1w | 1e (1 dropped) | – |",
		"| s01 | workhorse | 66.67 ! | 0 | 0 | 0 | 0 | 0 |",
		"| s02 | 15 | 2200±400 | 1 | 0 | 0 | 1 | 0 | 1 | 1w | 1w | 1e (1 dropped) | – |",
		"- s02 inv-2: deadbeef is not a commit in the canon",
		"| writer | 2 | 2000 | 1000 | $0.0200 |",
		"| check/spec | 2 |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(errOut, "report.md") || h.runFile(t, "20261126-1", "report.md") != out {
		t.Error("report.md is not what was printed")
	}
}

func TestCheckAddsRolesAndCompares(t *testing.T) {
	h := newHarness(t)
	if code, _, _ := h.run("run", "salt-git", "--config", h.config(t, runConfig), "--scenes", "s01"); code != exitOK {
		t.Fatal("first run failed")
	}
	if len(h.writer.checks) != 0 {
		t.Errorf("a run without checker roles called checkers: %v", h.writer.checks)
	}
	if code, _, errOut := h.run("check", "salt-git", "20261126-1", "--checkers", "spec"); code != exitUsage || !strings.Contains(errOut, "add its role with --roles") {
		t.Errorf("no role: code %d, %s", code, errOut)
	}
	roles := h.config(t, "checkers:\n    spec: {runner: codex, model: terra, prompt: check/spec/v1}\n")
	code, out, _ := h.run("check", "salt-git", "20261126-1", "--checkers", "spec", "--roles", roles)
	if code != exitOK || !strings.Contains(out, "checked with spec") || !strings.Contains(h.runFile(t, "20261126-1", "run.yml"), "prompt: check/spec/v1") {
		t.Errorf("roles added: code %d\n%s", code, out)
	}
	// The same role again is fine; a different one is refused.
	if code, _, _ := h.run("check", "salt-git", "20261126-1", "--checkers", "length", "--roles", roles); code != exitOK {
		t.Errorf("same roles again: code %d", code)
	}
	other := h.config(t, "checkers:\n    spec: {runner: codex, model: other, prompt: check/spec/v1}\n")
	if code, _, errOut := h.run("check", "salt-git", "20261126-1", "--roles", other); code != exitUsage || !strings.Contains(errOut, "roles never change") {
		t.Errorf("changed role: code %d, %s", code, errOut)
	}
	// Re-running length keeps spec's findings.
	if f := h.runFile(t, "20261126-1", "findings/s01.yml"); !strings.Contains(f, "id: spec-1") || !strings.Contains(f, "id: length-1") {
		t.Errorf("findings after rerun:\n%s", f)
	}

	if code, _, _ := h.run("run", "salt-git", "--config", h.config(t, runConfig), "--scenes", "s01"); code != exitOK {
		t.Fatal("second run failed")
	}
	code, out, _ = h.run("report", "salt-git", "20261126-2", "--against", "20261126-1")
	if code != exitOK || !strings.Contains(out, "## Compared with run 20261126-1") || !strings.Contains(out, "| s01 | 15 | 1 | 1 | 0 | 0 | 0 | 1 → 0 | 1 |") {
		t.Errorf("comparison: code %d\n%s", code, out)
	}
	if code, _, _ := h.run("run", "salt-git", "--config", h.config(t, runConfig), "--scenes", "s01"); code != exitOK {
		t.Fatal("third run failed")
	}
	code, out, _ = h.run("report", "salt-git", "20261126-3", "--against", "20261126-1", "--against", "20261126-2")
	if code != exitOK || !strings.Contains(out, "## Compared across runs") || !strings.Contains(out, "| Scene | Target | 20261126-3 | 20261126-1 | 20261126-2 |") {
		t.Errorf("multi comparison: code %d\n%s", code, out)
	}
	for _, args := range [][]string{
		{"check", "salt-git", "20261126-1", "--checkers", "vibes"},
		{"check", "salt-git", "20261126-1", "--roles", h.config(t, "checkers:\n  vibes: {runner: codex, prompt: check/spec/v1}\n")},
		{"report", "salt-git", "20261126-1", "--against", "20261126-9"},
		{"report", "salt-git"},
		{"check", "salt-git"},
	} {
		if code, _, _ := h.run(args...); code != exitUsage {
			t.Errorf("%v: code %d, want %d", args, code, exitUsage)
		}
	}
}
