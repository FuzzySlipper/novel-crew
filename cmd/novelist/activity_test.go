package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"novel-crew/internal/activity"
	"novel-crew/internal/config"
	"novel-crew/internal/service"
)

func (h *harness) activity(t *testing.T) []activity.Entry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(h.store, activity.File))
	if err != nil {
		t.Fatal(err)
	}
	entries, bad, used := activity.Parse(data)
	if bad != 0 || used != len(data) {
		t.Fatalf("activity has %d bad lines, %d of %d bytes used:\n%s", bad, used, len(data), data)
	}
	return entries
}

func TestRunRecordsActivity(t *testing.T) {
	h := newHarness(t)
	h.vars = map[string]string{"NOVELIST_ACTOR": "novel-salt.planner"}
	if code, out, errOut := h.run("run", "salt-git", "--config", h.config(t, runConfig), "--scenes", "s01..s02"); code != exitOK {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	entries := h.activity(t)
	var events []string
	for _, e := range entries {
		events = append(events, e.Event)
		// write and check inside run join its operation.
		if e.Op != entries[0].Op || e.Command != "run" || e.Actor != "novel-salt.planner" {
			t.Errorf("entry %+v is not part of the run operation", e)
		}
	}
	want := []string{"started", "compiled", "run-made", "writing", "written", "writing", "written", "checking"}
	for i, w := range want {
		if i >= len(events) || events[i] != w {
			t.Fatalf("events = %v, want them to start %v", events, want)
		}
	}
	if last := entries[len(entries)-1]; last.Event != activity.Finished || last.Run != "20261126-1" {
		t.Errorf("last entry = %+v", last)
	}
	written := entries[4]
	if written.Scene != "s01" || *written.Words != 15 || *written.Inventions != 1 || *written.Cost != 0.01 {
		t.Errorf("written = %+v", written)
	}
	ops := activity.Ops(entries, nil)
	if len(ops) != 1 || ops[0].State != activity.Finished || len(ops[0].Runs) != 1 {
		t.Errorf("ops = %+v", ops)
	}

	// Without NOVELIST_ACTOR the work is the command line's, in an
	// operation of its own.
	h.vars = nil
	if code, out, errOut := h.run("report", "salt-git", "20261126-1"); code != exitOK {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	entries = h.activity(t)
	last := entries[len(entries)-1]
	if last.Actor != activity.CommandLine || last.Command != "report" || last.Op == entries[0].Op || entries[len(entries)-2].Event != activity.Reported {
		t.Errorf("report entries = %+v", entries[len(entries)-3:])
	}

	// Reading commands record nothing.
	before := len(entries)
	h.run("lint", "salt-git")
	h.run("state", "salt-git", "mara", "--at", "s02")
	if n := len(h.activity(t)); n != before {
		t.Errorf("lint and state added %d entries", n-before)
	}
}

func TestFailedWriteIsRecorded(t *testing.T) {
	h := newHarness(t)
	h.writer.bad = map[string]int{"s02": 2}
	h.run("run", "salt-git", "--config", h.config(t, runConfig), "--scenes", "s01..s03")
	entries := h.activity(t)
	var retried bool
	for _, e := range entries {
		retried = retried || (e.Event == activity.Retrying && e.Scene == "s02")
	}
	last := entries[len(entries)-1]
	if !retried || last.Event != activity.Failed || last.Run != "20261126-1" {
		t.Errorf("retried %v, last = %+v", retried, last)
	}
}

func TestStopFromAnotherProcess(t *testing.T) {
	h := newHarness(t)
	other := newHarness(t) // another process, on the same books and store
	other.env.getenv = func(k string) string {
		if k == "NOVELIST_ACTOR" {
			return "patch"
		}
		return h.env.getenv(k)
	}
	h.writer.during = func(scene string) {
		if scene == "s02" {
			if code, out, errOut := other.run("stop", "salt-git", "20261126-1"); code != exitOK || !strings.Contains(out, "asked run 20261126-1 to stop") {
				t.Errorf("stop: %d %s%s", code, out, errOut)
			}
		}
	}
	code, out, _ := h.run("run", "salt-git", "--config", h.config(t, runConfig), "--scenes", "s01..s03")
	if code == exitOK || !strings.Contains(out, "stopped before s03: patch asked it to stop") {
		t.Errorf("code %d:\n%s", code, out)
	}
	// The call in flight finished and was kept.
	h.runFile(t, "20261126-1", "prose/s02.md")
	if _, err := os.Stat(filepath.Join(h.store, "runs", "20261126-1", "prose", "s03.md")); err == nil {
		t.Error("s03 was written after the stop")
	}
	entries := h.activity(t)
	var asked bool
	for _, e := range entries {
		asked = asked || (e.Event == activity.StopAsked && e.Actor == "patch" && e.Command == "stop")
	}
	if last := entries[len(entries)-1]; !asked || last.Event != activity.Stopped || last.Command != "run" {
		t.Errorf("asked %v, last %+v", asked, last)
	}

	// Asking again says so; writing resumes and clears the stop.
	h.writer.during = nil
	if _, out, _ := h.run("stop", "salt-git", "20261126-1"); !strings.Contains(out, "already asked to stop, by patch") {
		t.Errorf("second stop: %s", out)
	}
	if code, out, errOut := h.run("write", "salt-git", "20261126-1"); code != exitOK {
		t.Fatalf("resume: %d %s%s", code, out, errOut)
	}
	h.runFile(t, "20261126-1", "prose/s03.md")
	entries = h.activity(t)
	var resumed bool
	for _, e := range entries {
		resumed = resumed || (e.Event == activity.Resumed && strings.Contains(e.Text, "which patch had stopped"))
	}
	if last := entries[len(entries)-1]; !resumed || last.Event != activity.Finished {
		t.Errorf("resumed %v, last %+v", resumed, last)
	}
}

func TestNotesCommand(t *testing.T) {
	h := newHarness(t)
	cfg, err := config.Load(h.env.getenv("NOVELIST_CONFIG"))
	if err != nil {
		t.Fatal(err)
	}
	pages := service.New(cfg, h.env.deps).WithActor("patch")
	n, err := pages.AddNote(context.Background(), "salt-git", service.Note{Kind: "more", Text: "Give the gate more weight.", On: service.NoteOn{Scene: "s05"}})
	if err != nil {
		t.Fatal(err)
	}
	h.vars = map[string]string{"NOVELIST_ACTOR": "novel-salt.planner"}
	if code, out, _ := h.run("notes", "salt-git", "--open"); code != exitOK || !strings.Contains(out, n.ID+"  open  more on s05, by patch\n    Give the gate more weight.") {
		t.Errorf("list: %d\n%s", code, out)
	}
	if code, out, _ := h.run("notes", "salt-git", "take", n.ID); code != exitOK || out != "note "+n.ID+" is taken\n" {
		t.Errorf("take: %d %s", code, out)
	}
	if code, _, errOut := h.run("notes", "salt-git", "close", n.ID); code != exitUsage || !strings.Contains(errOut, "needs --said") {
		t.Errorf("close without --said: %d %s", code, errOut)
	}
	if code, out, errOut := h.run("notes", "salt-git", "close", n.ID, "--said", "Beat 2 now lingers at the gate."); code != exitOK {
		t.Errorf("close: %d %s%s", code, out, errOut)
	}
	if _, out, _ := h.run("notes", "salt-git", "--open"); out != "no notes\n" {
		t.Errorf("open after close: %s", out)
	}
	if _, out, _ := h.run("notes", "salt-git", "--on", "s05", "--format", "json"); !strings.Contains(out, `"said": "Beat 2 now lingers at the gate."`) || !strings.Contains(out, `"by": "novel-salt.planner"`) {
		t.Errorf("json: %s", out)
	}
	var events []string
	for _, e := range h.activity(t) {
		if e.Note == n.ID {
			events = append(events, e.Event+" by "+e.Actor)
		}
	}
	if strings.Join(events, "; ") != "noted by patch; note-taken by novel-salt.planner; note-closed by novel-salt.planner" {
		t.Errorf("activity: %v", events)
	}
}

func TestLiveFileWhileWriting(t *testing.T) {
	h := newHarness(t)
	var during string
	h.writer.during = func(scene string) {
		if scene == "s02" {
			data, err := os.ReadFile(filepath.Join(h.store, "runs", "20261126-1", "live", "s02.txt"))
			if err != nil {
				t.Errorf("no live file while writing: %v", err)
			}
			during = service.LiveProse(string(data))
		}
	}
	if code, out, errOut := h.run("run", "salt-git", "--config", h.config(t, runConfig), "--scenes", "s01..s02"); code != exitOK {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	if during != "First paragraph of s02" {
		t.Errorf("live prose = %q", during)
	}
	if _, err := os.Stat(filepath.Join(h.store, "runs", "20261126-1", "live", "s02.txt")); err == nil {
		t.Error("the live file outlived the call")
	}
}
