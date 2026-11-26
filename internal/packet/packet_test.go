package packet_test

import (
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"novel-crew/internal/canon"
	"novel-crew/internal/canontest"
	"novel-crew/internal/lint"
	"novel-crew/internal/packet"
)

var update = flag.Bool("update", false, "rewrite the golden packets in testdata/golden")

func compile(t *testing.T, store canon.Store, scene string) (*packet.Packet, error) {
	t.Helper()
	snap, err := store.Snapshot(context.Background(), canon.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	res := lint.Run(snap)
	if len(res.Findings) > 0 {
		t.Fatalf("canon has findings: %v", res.Findings)
	}
	return packet.Compile(res.Book, res.Derivation, "salt-ledger", scene)
}

// fixture copies the fixture canon into a directory the test may edit.
func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(canontest.Fixture())); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestGolden compares every fixture packet with testdata/golden. When the
// output changes on purpose, review the diff, bump packet.Format if the
// compiler changed (not just the fixture), and run with -update.
func TestGolden(t *testing.T) {
	store := canon.DirStore{Dir: canontest.Fixture()}
	for _, scene := range []string{"s01", "s02", "s03", "s04", "s05", "s06"} {
		t.Run(scene, func(t *testing.T) {
			pk, err := compile(t, store, scene)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("testdata", "golden", scene+".md")
			if *update {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, pk.Text, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run go test ./internal/packet -update to create it)", err)
			}
			if string(want) != string(pk.Text) {
				t.Errorf("%s changed. Review it with -update and git diff; if the compiler changed, bump packet.Format.\n--- got ---\n%s", scene, pk.Text)
			}
		})
	}
}

func TestDeterministic(t *testing.T) {
	store := canon.DirStore{Dir: canontest.Fixture()}
	for i := 0; i < 5; i++ {
		a, err := compile(t, store, "s05")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := compile(t, store, "s05")
		if string(a.Text) != string(b.Text) {
			t.Fatal("two compiles of the same canon differ")
		}
	}
}

func TestInputs(t *testing.T) {
	pk, err := compile(t, canon.DirStore{Dir: canontest.Fixture()}, "s05")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pk.Events, []string{"s05"}) {
		t.Errorf("events = %v", pk.Events)
	}
	// Everyone present at s05 was touched by every earlier event.
	if want := []string{"s04", "mara-sent-to-kell", "s01", "s02", "bond-store-fire", "s03"}; !reflect.DeepEqual(pk.StateFrom, want) {
		t.Errorf("state_from = %v, want %v", pk.StateFrom, want)
	}
	ids := map[string]string{}
	for _, in := range pk.Inputs {
		ids[in.ID] = in.Blob
	}
	// The world page declares customs-tithe, which Mara knows; the fire's
	// page shaped Sela's state; reef-light appears nowhere in s05.
	for _, id := range []string{"s05", "style", "outline", "timeline", "kell-harbour", "bond-store-fire", "harbour-gate", "mara", "sela", "tobin", "s04"} {
		if ids[id] == "" {
			t.Errorf("inputs lack %s", id)
		}
	}
	if _, ok := ids["reef-light"]; ok {
		t.Error("inputs include reef-light, which s05 does not use")
	}
	if !strings.Contains(string(pk.Text), "\ncanon: worktree\n") || !strings.Contains(string(pk.Text), "{id: kell-harbour, path: wiki/world/kell-harbour.md, blob: ") {
		t.Errorf("header:\n%s", pk.Text[:600])
	}
}

func TestOnlyInputsChangeAPacket(t *testing.T) {
	dir := fixture(t)
	before, err := compile(t, canon.DirStore{Dir: dir}, "s05")
	if err != nil {
		t.Fatal(err)
	}
	edit := func(rel, old, new string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), old) {
			t.Fatalf("cannot edit %s: %v", rel, err)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(data), old, new, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Not an input of s05.
	edit("wiki/places/reef-light.md", "Spray on every", "Salt spray on every")
	after, _ := compile(t, canon.DirStore{Dir: dir}, "s05")
	if string(before.Text) != string(after.Text) {
		t.Error("editing a page s05 does not use changed its packet")
	}
	// An input: the world page declaring a fact Mara knows.
	edit("wiki/world/kell-harbour.md", "a tenth of its value", "a twelfth of its value")
	after, _ = compile(t, canon.DirStore{Dir: dir}, "s05")
	if string(before.Text) == string(after.Text) || !strings.Contains(string(after.Text), "a twelfth of its value") {
		t.Error("editing an input of s05 did not change its packet")
	}
}

func TestReplayAndRecall(t *testing.T) {
	store := canon.DirStore{Dir: canontest.Fixture()}
	s06, err := compile(t, store, "s06")
	if err != nil {
		t.Fatal(err)
	}
	text := string(s06.Text)
	for _, want := range []string{"### Events shown", "#### The gate at dusk [s05]", "- What changes in it:", "### Tobin [tobin], point of view"} {
		if !strings.Contains(text, want) {
			t.Errorf("s06 lacks %q", want)
		}
	}
	s03, _ := compile(t, store, "s03")
	if text := string(s03.Text); !strings.Contains(text, "### Recalled") || !strings.Contains(text, "#### The reef light [s04]") || !strings.Contains(text, "The lamp fails") {
		t.Errorf("s03 recall missing:\n%s", text)
	}
	s01, _ := compile(t, store, "s01")
	if !strings.Contains(string(s01.Text), "## World\n\n### Kell Harbour [kell-harbour]") {
		t.Error("s01 lacks the world page its beats link to")
	}
}

func TestBudget(t *testing.T) {
	dir := fixture(t)
	path := filepath.Join(dir, "wiki", "style.md")
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), "packet_budget_tokens: 6000", "packet_budget_tokens: 200", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	pk, err := compile(t, canon.DirStore{Dir: dir}, "s05")
	var over *packet.BudgetError
	if !errors.As(err, &over) || pk == nil || pk.Tokens <= 200 {
		t.Fatalf("err = %v", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "over the budget of 200") || !strings.Contains(msg, "largest parts: characters") {
		t.Errorf("message = %q", msg)
	}
}

func TestNotCompiled(t *testing.T) {
	m := canontest.Book([2]string{"a", ""})
	m["wiki/scenes/b.md"] = canontest.Scene("b", "")
	m["wiki/timeline.md"] = canontest.Timeline("a", "b")
	snap, _ := m.Snapshot(context.Background(), "")
	res := lint.Run(snap)
	if _, err := packet.Compile(res.Book, res.Derivation, "x", "b"); err == nil {
		t.Error("a scene not in the outline should have no packet")
	}
	if _, err := packet.Compile(res.Book, res.Derivation, "x", "quay"); err == nil {
		t.Error("a non-scene should have no packet")
	}
}

func TestTokens(t *testing.T) {
	for text, want := range map[string]int{"": 0, "a": 1, "abcd": 1, "abcde": 2, "ééééé": 2} {
		if got := packet.Tokens(text); got != want {
			t.Errorf("Tokens(%q) = %d, want %d", text, got, want)
		}
	}
}
