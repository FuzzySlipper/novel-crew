package web

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"novel-crew/internal/triage"
)

func commitCanon(t *testing.T, repo, rel, add, message string) string {
	t.Helper()
	page := filepath.Join(repo, rel)
	data, _ := os.ReadFile(page)
	if err := os.WriteFile(page, append(data, []byte(add)...), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"-c", "user.name=planner", "-c", "user.email=p@example.invalid", "commit", "-q", "-m", message}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	out, _ := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	return strings.TrimSpace(string(out))
}

func TestSceneHistory(t *testing.T) {
	f := setupWith(t, fake)
	ctx := context.Background()
	// The gull invented in run 1 is fixed in canon; run 3, written from the
	// fixed plan, invents it again.
	fix := commitCanon(t, f.repo, "wiki/characters/mara.md", "\nA gull named Wim follows the customs boat.\n", "Name the gull (trail:gull)")
	if _, err := f.svc.SaveTriage(ctx, "salt", "20261126-1", "s01", triage.File{"inv-1": {Verdict: "canon_fix", Commit: fix, By: "patch"}}); err != nil {
		t.Fatal(err)
	}
	runCfg := "roles:\n  writer: {runner: claude, model: haiku, prompt: writer/v1}\n"
	if r, err := f.svc.Run(ctx, "salt", []byte(runCfg), "s01"); err != nil || r.Failed() {
		t.Fatalf("run: %v %+v", err, r)
	}
	v, err := f.svc.SceneView(ctx, "salt", "s01")
	if err != nil {
		t.Fatal(err)
	}
	if v.Spec.POV != "Mara" || v.Number != 1 || v.Row == nil || len(v.Inputs) == 0 {
		t.Errorf("view = %+v", v)
	}
	var runs []string
	var sawFix bool
	for _, e := range v.History {
		if e.Run != nil {
			runs = append(runs, e.Run.Run)
		}
		if e.Commit != nil && e.Commit.Hash == fix {
			sawFix = len(e.Fixes) == 1 && strings.Contains(e.Fixes[0], "inv-1 in run 20261126-1")
		}
	}
	if strings.Join(runs, " ") != "20261126-3 20261126-2 20261126-1" || !sawFix {
		t.Errorf("runs %v, fix shown %v", runs, sawFix)
	}
	for _, e := range v.History {
		if e.Run == nil {
			continue
		}
		returned := e.Run.Inventions[0].Returned
		if (e.Run.Run == "20261126-3") != (returned == "20261126-1 inv-1") {
			t.Errorf("run %s: returned %q", e.Run.Run, returned)
		}
	}
	get(t, f.ts, "/b/salt/scene/s01", 200, "Mara lands at Kell", "came back after its fix (20261126-1 inv-1)", "fixed in the plan · patch", "This was the canon fix for", "Seen through</dt><dd>Mara")
	get(t, f.ts, "/b/salt/scene/s99", 404)
}
