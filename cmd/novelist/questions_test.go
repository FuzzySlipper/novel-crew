package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"novel-crew/internal/service"
)

func TestNewBookWithInterview(t *testing.T) {
	hermeticGit(t)
	h := newHarness(t)
	h.vars = map[string]string{"NOVELIST_ACTOR": "novel-fresh.planner"}
	root := t.TempDir()
	code, out, errOut := h.run("new", "fresh", "--canon", filepath.Join(root, "canon"), "--store", filepath.Join(root, "store"), "--interview")
	if code != exitOK || !strings.Contains(out, "asked   the interview, round r1: novelist questions fresh wait r1") {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	code, out, _ = h.run("questions", "fresh", "--waiting")
	if code != exitOK || !strings.Contains(out, "r1  waiting  Getting started, asked by novel-fresh.planner") || !strings.Contains(out, "r1-1  What is the story?") || !strings.Contains(out, "  The idea\n") {
		t.Errorf("questions: code %d\n%s", code, out)
	}
	if code, _, errOut := h.run("questions", "fresh", "interview"); code != exitUsage || !strings.Contains(errOut, "already interviewed") {
		t.Errorf("a second interview: code %d %s", code, errOut)
	}
}

func TestQuestionsCommand(t *testing.T) {
	h := newHarness(t)
	h.vars = map[string]string{"NOVELIST_ACTOR": "novel-salt.planner"}
	code, out, errOut := h.run("questions", "salt-git", "ask", "--text", "Should Mara keep the gull?", "--choices", "Yes,No,You decide", "--on", "s01", "--format", "json")
	if code != exitOK {
		t.Fatalf("ask: code %d\n%s%s", code, out, errOut)
	}
	var r service.Round
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	q := r.Questions[0]
	if r.ID != "r1" || r.Title != "Should Mara keep the gull?" || q.Kind != "choice" || q.On.Scene != "s01" || q.On.Page != "" || len(q.Options) != 3 || r.By != "novel-salt.planner" {
		t.Errorf("round = %+v", r)
	}
	// Not answered: wait times out with its own status.
	if code, out, _ := h.run("questions", "salt-git", "wait", "r1", "--timeout", "50ms"); code != exitWaiting || !strings.Contains(out, "still waiting: 1 of 1") {
		t.Errorf("wait: code %d %s", code, out)
	}
	if code, _, errOut := h.run("questions", "salt-git", "use", "r1-1", "--said", "kept"); code != exitUsage || !strings.Contains(errOut, "no answer yet") {
		t.Errorf("use before an answer: code %d %s", code, errOut)
	}

	// A round from a file; unknown fields are refused.
	dir := t.TempDir()
	good := filepath.Join(dir, "round.yml")
	os.WriteFile(good, []byte("title: The reef\nwhy: s03 needs it.\nquestions:\n  - text: How far out is the reef light?\n  - text: Which boats go there?\n    kind: choices\n    options: [skiffs, ketches]\n"), 0o644)
	bad := filepath.Join(dir, "bad.yml")
	os.WriteFile(bad, []byte("title: x\nquestions:\n  - text: y\n    colour: red\n"), 0o644)
	if code, out, errOut := h.run("questions", "salt-git", "ask", "--file", good); code != exitOK || !strings.Contains(out, "r2  waiting  The reef") || !strings.Contains(out, "r2-2  Which boats go there? [skiffs | ketches]") {
		t.Errorf("ask --file: code %d\n%s%s", code, out, errOut)
	}
	for _, args := range [][]string{
		{"questions", "salt-git", "ask", "--file", bad},
		{"questions", "salt-git", "ask"},
		{"questions", "salt-git", "ask", "--text", "x", "--choices", "only"},
		{"questions", "salt-git", "wait", "nope"},
		{"questions", "salt-git", "frobnicate"},
	} {
		if code, _, _ := h.run(args...); code != exitUsage {
			t.Errorf("%v: code %d, want %d", args, code, exitUsage)
		}
	}
	if code, out, _ := h.run("questions", "salt-git"); code != exitOK || strings.Index(out, "r2 ") > strings.Index(out, "r1 ") {
		t.Errorf("list, newest first: code %d\n%s", code, out)
	}
	events := ""
	for _, e := range h.activity(t) {
		events += e.Event + " "
	}
	if !strings.Contains(events, "asked") {
		t.Errorf("events: %s", events)
	}
}

func TestInvolvementCommand(t *testing.T) {
	h := newHarness(t)
	h.vars = map[string]string{"NOVELIST_ACTOR": "patch"}
	if code, out, _ := h.run("questions", "salt-git"); code != exitOK || !strings.Contains(out, "involvement  milestones: Check in at milestones (the default; nobody has set it)\n  for agents: Decide details yourself.") {
		t.Errorf("list: code %d\n%s", code, out)
	}
	if code, out, _ := h.run("questions", "salt-git", "involvement", "hands-off"); code != exitOK || !strings.Contains(out, "hands-off: Set it and let it go (set by patch)") {
		t.Errorf("set: code %d\n%s", code, out)
	}
	if code, _, _ := h.run("questions", "salt-git", "involvement", "lots"); code != exitUsage {
		t.Errorf("an unknown level: code %d", code)
	}
}

func TestGuide(t *testing.T) {
	h := newHarness(t)
	if code, out, _ := h.run("guide", "planner"); code != exitOK || !strings.HasPrefix(out, "# Planning a book with novelist (planner v1)") || !strings.Contains(out, "novelist questions <book>") {
		t.Errorf("guide: code %d\n%.200s", code, out)
	}
	if code, _, _ := h.run("guide", "gardener"); code != exitUsage {
		t.Errorf("an unknown role: code %d", code)
	}
}
