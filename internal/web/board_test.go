package web

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"novel-crew/internal/service"
	"novel-crew/internal/triage"
)

func cellsOf(t *testing.T, v service.PipelineView, scene string) (service.PipelineRow, map[string]service.Cell) {
	t.Helper()
	for _, r := range v.Rows {
		if r.Scene.ID == scene {
			cells := map[string]service.Cell{}
			for _, c := range r.Cells {
				cells[c.Stage] = c
			}
			return r, cells
		}
	}
	t.Fatalf("no row for %s", scene)
	return service.PipelineRow{}, nil
}

func TestPipeline(t *testing.T) {
	f := setupWith(t, fake)
	ctx := context.Background()
	v, err := f.svc.Pipeline(ctx, "salt")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Rows) != 6 || v.Rows[0].Scene.Title != "Mara lands at Kell" || v.Rows[0].POV != "Mara" {
		t.Fatalf("rows = %+v", v.Rows)
	}
	// s01 is written in the latest run, checked by every checker that run
	// has (length, polish and spec), and waits for a verdict on its
	// invention.
	row, c := cellsOf(t, v, "s01")
	if row.Run != "20261126-2" || c["plan"].State != "done" || c["packet"].Says != "Written from the current plan" ||
		c["written"].Says != "15 words in run 20261126-2" || c["checked"].State != "done" ||
		c["triaged"].State != "open" || c["settled"].State != "waiting" || row.Status != "Waiting for verdicts" {
		t.Errorf("s01 = %s, %+v", row.Status, c)
	}
	// s03 is in no run.
	if row, c := cellsOf(t, v, "s03"); c["packet"].Says != "Ready, not written yet" || c["written"].State != "waiting" || row.Status != "Ready to write" {
		t.Errorf("s03 = %s, %+v", row.Status, c)
	}
	if len(v.Outside) != 2 || v.Outside[1].Untriaged != 2 {
		t.Errorf("outside = %+v", v.Outside)
	}

	// A verdict settles the triage; the spec checker's error stays open.
	if _, err := f.svc.SaveTriage(ctx, "salt", "20261126-2", "s01", triage.File{"inv-1": {Verdict: "latitude", Latitude: "the weather", By: "patch"}}); err != nil {
		t.Fatal(err)
	}
	v, _ = f.svc.Pipeline(ctx, "salt")
	if row, c := cellsOf(t, v, "s01"); c["triaged"].State != "done" || c["settled"].State != "open" || !strings.Contains(strings.Join(c["settled"].Details, "\n"), "spec-1: Beat 1") || !strings.HasPrefix(row.Status, "Needs a fix") {
		t.Errorf("after triage: %s, %+v", row.Status, c)
	}

	// Changing Mara's page in canon puts both written scenes out of date,
	// naming the page; s03 is only ready to write.
	page := filepath.Join(f.repo, "wiki", "characters", "mara.md")
	data, _ := os.ReadFile(page)
	if err := os.WriteFile(page, append(data, []byte("\nShe hates the smell of tar.\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"-c", "user.name=planner", "-c", "user.email=p@example.invalid", "commit", "-q", "-m", "Mara hates tar (trail:tar)"}} {
		if out, err := exec.Command("git", append([]string{"-C", f.repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	v, _ = f.svc.Pipeline(ctx, "salt")
	row, c = cellsOf(t, v, "s01")
	if !row.Stale || c["packet"].State != "stale" || strings.Join(c["packet"].Details, ";") != "Mara changed" || c["written"].State != "stale" || row.Status != "Needs rewriting: the plan changed" {
		t.Errorf("after the canon change: %s, %+v", row.Status, c)
	}
	get(t, f.ts, "/b/salt", 200, "Needs rewriting: the plan changed", "Mara changed", `class="cell c-stale"`, "planner", "changed the plan: Mara hates tar")
	get(t, f.ts, "/b/salt?order=story", 200, `class="on">as it happened`)
}
