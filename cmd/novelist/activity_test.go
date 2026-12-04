package main

import (
	"os"
	"path/filepath"
	"testing"

	"novel-crew/internal/activity"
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
