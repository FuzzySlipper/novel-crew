package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"novel-crew/internal/bookstore"
	"novel-crew/internal/config"
	"novel-crew/internal/model"
)

func TestCouncilTwoRoundsAndShepherd(t *testing.T) {
	store := bookstore.Dir{Root: t.TempDir()}
	if _, err := store.CreateRun("20261213", func(id string) []byte {
		return []byte("id: " + id + "\nbook: b\ncanon: {commit: abc}\ncompiler: 2\nscenes: [s01]\nroles:\n  writer: {runner: claude, model: sonnet, prompt: writer/v3}\n")
	}); err != nil {
		t.Fatal(err)
	}
	_ = store.WriteRun("20261213-1", "packets/s01.md", []byte("# s01 packet\nBeat 1: wake up."))
	_ = store.WriteRun("20261213-1", "prose/s01.md", []byte("Draft one prose."))
	if _, err := store.CreateRun("20261213", func(id string) []byte {
		return []byte("id: " + id + "\nbook: b\ncanon: {commit: abc}\ncompiler: 2\nscenes: [s01]\nroles:\n  writer: {runner: dsh, model: deepseek-flash, prompt: writer/v4}\n")
	}); err != nil {
		t.Fatal(err)
	}
	_ = store.WriteRun("20261213-2", "prose/s01.md", []byte("Draft two prose."))

	var mu sync.Mutex
	var promptsSeen []string
	cost := 0.01
	fakeRunner := model.Func(func(_ context.Context, req model.Request) (model.Response, error) {
		mu.Lock()
		promptsSeen = append(promptsSeen, req.Prompt)
		mu.Unlock()
		return model.Response{
			Text:  "Take from " + req.Model,
			Usage: model.Usage{InputTokens: 100, OutputTokens: 50, CostUSD: &cost},
		}, nil
	})

	svc := New(config.Config{Books: map[string]config.Book{"b": {Store: store.Root}}}, Deps{
		Books:   func(config.Book) bookstore.Store { return store },
		Runners: func(string) (model.Runner, error) { return fakeRunner, nil },
		Clock:   func() time.Time { return time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC) },
	})

	cfg, err := ParseCouncilConfig([]byte(`
rounds: 2
scene: s01
runs: [20261213-1, 20261213-2]
topic: Pick the better draft.
members:
  - {name: sonnet, runner: claude, model: sonnet}
  - {name: terra, runner: codex, model: gpt-6.1-terra}
shepherd: {name: lead, runner: claude, model: sonnet}
`))
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Council(context.Background(), "b", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Turns) != 4 {
		t.Fatalf("turns = %d, want 4", len(res.Turns))
	}
	if len(res.Drafts) != 2 || res.Drafts[0].Label != "Draft A" || res.Drafts[1].Label != "Draft B" {
		t.Fatalf("drafts = %+v", res.Drafts)
	}
	// Round 1 prompts (first 2 calls) must be blind (no Earlier Council Rounds).
	for i := 0; i < 2; i++ {
		if strings.Contains(promptsSeen[i], "Earlier Council Rounds") {
			t.Errorf("round 1 prompt %d was not blind", i)
		}
		if strings.Contains(promptsSeen[i], "deepseek-flash") || strings.Contains(promptsSeen[i], "20261213-1") {
			t.Errorf("round 1 prompt %d leaked real run/model identity", i)
		}
	}
	// Round 2 prompts must include Round 1 takes.
	for i := 2; i < 4; i++ {
		if !strings.Contains(promptsSeen[i], "Earlier Council Rounds") || !strings.Contains(promptsSeen[i], "Take from sonnet") {
			t.Errorf("round 2 prompt %d missing round 1 context", i)
		}
	}
	if res.CostUSD == nil || *res.CostUSD < 0.049 || *res.CostUSD > 0.051 {
		t.Errorf("cost = %v, want ~0.05", res.CostUSD)
	}
	for _, want := range []string{"# Editorial Council 20261213-1 — b", "## Round 1 (Blind)", "## Round 2 (Cross-Critique)", "## Shepherd Decision", "**Draft A:** run `20261213-1`"} {
		if !strings.Contains(res.Transcript, want) {
			t.Errorf("transcript lacks %q", want)
		}
	}

	// Test --files input + Councils/CouncilView listing.
	docPath := filepath.Join(t.TempDir(), "art-direction.md")
	if err := os.WriteFile(docPath, []byte("# Art Direction\nWarm timber and rain."), 0o644); err != nil {
		t.Fatal(err)
	}
	fileCfg, err := ParseCouncilConfig([]byte(`
rounds: 1
files: [` + docPath + `]
topic: Critique the art direction.
members:
  - {name: sonnet, runner: claude, model: sonnet}
shepherd: {name: lead, runner: claude, model: sonnet}
`))
	if err != nil {
		t.Fatal(err)
	}
	res2, err := svc.Council(context.Background(), "b", fileCfg)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := svc.Councils("b"); err != nil || len(list) != 2 || list[0].ID != res2.ID {
		t.Fatalf("Councils = %+v, err=%v", list, err)
	}
	if detail, err := svc.CouncilView("b", res2.ID); err != nil || !strings.Contains(detail.Brief, "Warm timber and rain.") {
		t.Fatalf("CouncilView = %+v, err=%v", detail, err)
	}
}
