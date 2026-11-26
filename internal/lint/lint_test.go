package lint_test

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"novel-crew/internal/canon"
	"novel-crew/internal/canontest"
	"novel-crew/internal/diag"
	"novel-crew/internal/lint"
)

func run(t *testing.T, store canon.Store) lint.Result {
	t.Helper()
	snap, err := store.Snapshot(context.Background(), canon.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	return lint.Run(snap)
}

func codes(findings []diag.Finding) []string {
	var out []string
	for _, f := range findings {
		out = append(out, f.Code)
	}
	sort.Strings(out)
	return out
}

func TestFixtureIsClean(t *testing.T) {
	res := run(t, canon.DirStore{Dir: canontest.Fixture()})
	if len(res.Findings) != 0 {
		t.Fatalf("fixture findings: %v", res.Findings)
	}
}

func TestReferences(t *testing.T) {
	scene := func(extra string) canon.MemStore { return canontest.Book([2]string{"s1", extra}) }
	page := func(m canon.MemStore, path, body string) canon.MemStore {
		m[path] = body
		return m
	}
	// showing adds a scene s2, read after s1, that shows other events.
	showing := func(extra string) canon.MemStore {
		m := scene("pov: ben\npresent: [ben]")
		m["wiki/scenes/s2.md"] = canontest.Page("scene", "s2", "register: breather\nlength: {words: 1, tolerance: 1}\n"+extra)
		m["wiki/outline.md"] = canontest.Outline("s1", "s2")
		return m
	}
	tests := []struct {
		name  string
		store canon.MemStore
		want  []string
	}{
		{"pov is a place", scene("pov: quay"), []string{"ref.wrong_kind", "scene.pov_absent"}},
		{"unknown place", scene("place: nowhere"), []string{"ref.unknown"}},
		{"unknown character present", scene("present: [ann, zed]"), []string{"ref.unknown"}},
		{"pov not present", scene("present: [ben]"), []string{"scene.pov_absent"}},
		{"shows an event", showing("pov: ben\nshows: [s1]"), nil},
		{"pov not at the shown event", showing("pov: ann\nshows: [s1]"), []string{"scene.pov_absent"}},
		{"shows a place", showing("pov: ben\nshows: [quay]"), []string{"ref.wrong_kind"}},
		{"shows nothing known", showing("pov: ben\nshows: [nope]"), []string{"ref.unknown"}},
		{"recalls a place", scene("recalls: [quay]"), []string{"ref.wrong_kind"}},
		{"event page without a place",
			page(page(scene(""), "wiki/fire.md", canontest.Page("event", "fire", "present: [ann]")), "wiki/timeline.md", canontest.Timeline("fire", "s1")),
			[]string{"event.field_missing"}},
		{"present twice", scene("present: [ann, ann]"), []string{"scene.present_twice"}},
		{"required fields missing",
			page(scene(""), "wiki/scenes/s1.md", canontest.Page("scene", "s1", "register: workhorse\nlength: {words: 1, tolerance: 1}")),
			[]string{"scene.field_missing", "scene.field_missing", "scene.field_missing"}},
		{"register and length missing",
			page(scene(""), "wiki/scenes/s1.md", canontest.Page("scene", "s1", "pov: ann\nplace: quay\npresent: [ann]")),
			[]string{"scene.field_missing", "scene.field_missing"}},
		{"bad register", scene("register: epic"), []string{"scene.register"}},
		{"learns an item", scene("changes:\n  - learns: {who: ann, fact: lamp}"), []string{"ref.wrong_kind"}},
		{"gives to a place", scene("changes:\n  - gives: {who: ann, item: lamp, to: quay}"), []string{"ref.wrong_kind"}},
		{"moves to a character", scene("changes:\n  - moves: {who: ann, to: ben}"), []string{"ref.wrong_kind"}},
		{"relationship with nobody", scene("changes:\n  - relationship: {who: ann, with: zed, to: misses}"), []string{"ref.unknown"}},
		{"heals an unknown injury", scene("changes:\n  - heals: {who: ann, injury: bruise}"), []string{"ref.unknown"}},
		{"unknown who", scene("changes:\n  - learns: {who: [ann, zed], fact: secret}"), []string{"ref.unknown"}},
		{"starting state references",
			page(scene(""), "wiki/cal.md", canontest.Page("character", "cal", "start:\n  at: ann\n  knows: [lamp]\n  carries: [secret]\n  relationships: {quay: loves}")),
			[]string{"ref.wrong_kind", "ref.wrong_kind", "ref.wrong_kind", "ref.wrong_kind"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := run(t, tt.store)
			if got := codes(res.Findings); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("codes = %v, want %v\n%v", got, tt.want, res.Findings)
			}
		})
	}
}

func TestRunCollectsAndSorts(t *testing.T) {
	m := canontest.Book(
		[2]string{"a", "changes:\n  - gives: {who: ben, item: lamp, to: ann}"},
		[2]string{"b", "place: nowhere"},
	)
	m["wiki/aaa.md"] = "# no frontmatter\n"
	res := run(t, m)
	var paths []string
	for _, f := range res.Findings {
		paths = append(paths, f.Path)
	}
	want := []string{"wiki/aaa.md", "wiki/scenes/a.md", "wiki/scenes/b.md"}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("paths = %v, want %v\n%v", paths, want, res.Findings)
	}
	if got := codes(res.Findings); !reflect.DeepEqual(got, []string{"frontmatter.missing", "ref.unknown", "state.item_not_carried"}) {
		t.Errorf("codes = %v", got)
	}
}

func TestPages(t *testing.T) {
	base := func() canon.MemStore { return canontest.Book([2]string{"s1", "register: set_piece"}) }
	tests := []struct {
		name  string
		edit  func(canon.MemStore)
		codes []string
	}{
		{"clean", func(canon.MemStore) {}, nil},
		{"no voice", func(m canon.MemStore) {
			m["wiki/ann.md"] = canontest.PageBody("character", "ann", "start:\n  at: quay", "Ann.\n")
		}, []string{"character.no_voice"}},
		{"no style page", func(m canon.MemStore) { delete(m, "wiki/style.md") }, []string{"style.missing"}},
		{"register without a section", func(m canon.MemStore) {
			m["wiki/style.md"] = canontest.PageBody("style", "style", "", "## Workhorse\n\nPlain.\n")
		}, []string{"style.no_register"}},
		{"second style page", func(m canon.MemStore) {
			m["wiki/style2.md"] = canontest.PageBody("style", "style-two", "", "x\n")
		}, []string{"style.duplicate"}},
		{"broken link", func(m canon.MemStore) {
			m["wiki/tower.md"] = canontest.PageBody("place", "tower", "", "Near [the quay](quay.md) and [the mill](mill.md).\n")
		}, []string{"link.broken"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := base()
			tt.edit(m)
			if got := codes(run(t, m).Findings); !reflect.DeepEqual(got, tt.codes) {
				t.Errorf("codes = %v, want %v", got, tt.codes)
			}
		})
	}
}
