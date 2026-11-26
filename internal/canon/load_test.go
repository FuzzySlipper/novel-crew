package canon_test

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"novel-crew/internal/canon"
	"novel-crew/internal/canontest"
	"novel-crew/internal/diag"
)

func load(t *testing.T, store canon.Store) (*canon.Book, []diag.Finding) {
	t.Helper()
	snap, err := store.Snapshot(context.Background(), canon.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	b, findings := canon.Load(snap)
	return b, findings
}

func codes(findings []diag.Finding) []string {
	var out []string
	for _, f := range findings {
		out = append(out, f.Code)
	}
	sort.Strings(out)
	return out
}

func TestFixtureLoads(t *testing.T) {
	b, findings := load(t, canon.DirStore{Dir: canontest.Fixture()})
	if len(findings) != 0 {
		t.Fatalf("fixture has findings: %v", findings)
	}
	if got, want := b.ReadingOrder, []string{"s01", "s02", "s03", "s04", "s05", "s06"}; !reflect.DeepEqual(got, want) {
		t.Errorf("reading order = %v, want %v", got, want)
	}
	if got, want := b.StoryOrder, []string{"s04", "mara-sent-to-kell", "s01", "s02", "bond-store-fire", "s03", "s05"}; !reflect.DeepEqual(got, want) {
		t.Errorf("story order = %v, want %v", got, want)
	}
	if b.Period["s04"] != "Nine years before" || b.Period["bond-store-fire"] != "The audit" {
		t.Errorf("periods = %v", b.Period)
	}
	if got := b.Position["s04"]; got != (canon.Position{Chapter: 2, Seq: 2}) {
		t.Errorf("s04 position = %v", got)
	}
	if len(b.Characters) != 3 || len(b.Places) != 6 || len(b.Scenes) != 6 || len(b.Events) != 7 {
		t.Errorf("characters %d, places %d, scenes %d, events %d", len(b.Characters), len(b.Places), len(b.Scenes), len(b.Events))
	}
	// s06 shows s05 rather than defining an event of its own.
	if s06 := b.Scenes["s06"]; s06.Own != nil || !reflect.DeepEqual(s06.EventIDs(), []string{"s05"}) {
		t.Errorf("s06 = %+v", s06)
	}
	if fire := b.Events["bond-store-fire"]; fire.Scene != "" || fire.Place.ID != "bond-store" || len(fire.Changes) != 2 {
		t.Errorf("bond-store-fire = %+v", fire)
	}
	if got := b.Scenes["s03"].Recalls; len(got) != 1 || got[0].ID != "s04" {
		t.Errorf("s03 recalls %v", got)
	}
	if f := b.Facts["mara-informer"]; f == nil || !f.False {
		t.Errorf("mara-informer should be a false fact: %+v", f)
	}
	if inj := b.Injuries["cut-palm"]; inj == nil || inj.Character != "mara" || inj.Event != "s03" {
		t.Errorf("cut-palm = %+v", inj)
	}
	s05 := b.Scenes["s05"]
	if ch := s05.Own.Changes; len(ch) != 6 || ch[4].Op != canon.OpGives || ch[4].To != "sela" {
		t.Errorf("s05 changes = %+v", ch)
	}
	if s05.Length == nil || s05.Length.Words != 2800 || s05.Length.Tolerance != 400 {
		t.Errorf("s05 length = %+v", s05.Length)
	}
	if got := b.Scenes["s01"].Latitude; !reflect.DeepEqual(got, []string{"dialogue wording", "the weather"}) {
		t.Errorf("s01 latitude = %v", got)
	}
}

func TestLoadFindings(t *testing.T) {
	scene := func(extra string) canon.MemStore { return canontest.Book([2]string{"s1", extra}) }
	with := func(m canon.MemStore, path, body string) canon.MemStore {
		m[path] = body
		return m
	}
	tests := []struct {
		name  string
		store canon.MemStore
		want  []string
	}{
		{"no frontmatter", with(scene(""), "wiki/notes.md", "# Notes\n"), []string{"frontmatter.missing"}},
		{"generated index skipped", with(scene(""), "wiki/index.md", "# Index\n"), nil},
		{"unclosed frontmatter", with(scene(""), "wiki/x.md", "---\ntype: place\n"), []string{"frontmatter.invalid"}},
		{"frontmatter not yaml", with(scene(""), "wiki/x.md", "---\ntype: [\n---\n"), []string{"frontmatter.invalid"}},
		{"not a canon type", with(scene(""), "wiki/x.md", canontest.Page("hub", "", "")), nil},
		{"no id", with(scene(""), "wiki/x.md", "---\ntype: place\ntitle: X\n---\n"), []string{"page.no_id"}},
		{"duplicate page id", with(scene(""), "wiki/x.md", canontest.Page("place", "quay", "")), []string{"id.duplicate"}},
		{"fact id clashes with page", with(scene(""), "wiki/x.md", canontest.Page("place", "dock", "facts:\n  tower: \"x\"")), []string{"id.duplicate"}},
		{"invalid id", with(scene(""), "wiki/x.md", canontest.Page("place", "Dock_2", "")), []string{"id.invalid"}},
		{"reserved id", with(scene(""), "wiki/x.md", canontest.Page("place", "start", "")), []string{"id.reserved"}},
		{"unknown op", scene("changes:\n  - teleports: {who: ann}"), []string{"change.unknown_op"}},
		{"missing field", scene("changes:\n  - learns: {who: ann}"), []string{"change.shape"}},
		{"extra field", scene("changes:\n  - dies: {who: ann, how: badly}"), []string{"change.shape"}},
		{"list who on single op", scene("changes:\n  - gains: {who: [ann, ben], item: rope}"), []string{"change.shape"}},
		{"two ops in one entry", scene("changes:\n  - {dies: {who: ann}, moves: {who: ben, to: quay}}"), []string{"change.shape"}},
		{"injury declared twice", scene("changes:\n  - injured: {who: ann, injury: cut, says: a cut}\n  - injured: {who: ben, injury: cut, says: a cut}"), []string{"id.duplicate"}},
		{"field wrong shape", scene("time: {day: 1}"), []string{"page.schema"}},
		{"duplicate key", with(scene(""), "wiki/x.md", canontest.Page("place", "dock", "title: Again")), []string{"frontmatter.duplicate_key"}},
		{"duplicate field in a change", scene("changes:\n  - learns: {who: ann, fact: secret, fact: rumour}"), []string{"frontmatter.duplicate_key", "outline.unknown_scene", "timeline.not_event"}}, // the page is rejected whole
		{"facts on an arc page", with(scene(""), "wiki/x.md", canontest.Page("arc", "flight", "facts:\n  gone: \"x\"")), []string{"decl.misplaced"}},
		{"character without start", with(scene(""), "wiki/x.md", canontest.Page("character", "cal", "")), []string{"character.no_start"}},
		{"outline names unknown and non-scene ids", with(scene(""), "wiki/outline.md", canontest.Page("outline", "outline", "chapters:\n  - scenes: [s1, s9, quay]")), []string{"outline.unknown_scene", "outline.unknown_scene"}},
		{"outline lists a scene twice", with(scene(""), "wiki/outline.md", canontest.Page("outline", "outline", "chapters:\n  - scenes: [s1, s1]")), []string{"outline.scene_twice"}},
		{"scene not in outline", with(scene(""), "wiki/scenes/s2.md", canontest.Scene("s2", "")), []string{"outline.scene_unlisted", "timeline.event_unlisted"}},
		{"scene position disagrees", scene("chapter: 3\nseq: 1"), []string{"scene.position"}},
		{"second outline", with(scene(""), "wiki/outline2.md", canontest.Page("outline", "outline-two", "chapters:\n  - scenes: [s1]")), []string{"outline.duplicate"}},
		{"event page on the timeline", with(with(scene(""), "wiki/fire.md", canontest.Event("fire", "")), "wiki/timeline.md", canontest.Timeline("fire", "s1")), nil},
		{"event not on the timeline", with(scene(""), "wiki/fire.md", canontest.Event("fire", "")), []string{"timeline.event_unlisted"}},
		{"scene not on the timeline", with(scene(""), "wiki/timeline.md", canontest.Timeline()), []string{"timeline.event_unlisted"}},
		{"timeline lists a non-event", with(scene(""), "wiki/timeline.md", canontest.Timeline("s1", "quay", "nowhere")), []string{"timeline.not_event", "timeline.not_event"}},
		{"timeline lists an event twice", with(scene(""), "wiki/timeline.md", canontest.Timeline("s1", "s1")), []string{"timeline.event_twice"}},
		{"second timeline", with(scene(""), "wiki/timeline2.md", canontest.Page("timeline", "timeline-two", "events: [s1]")), []string{"timeline.duplicate"}},
		{"shows and defines", scene("shows: [s1]"), []string{"scene.shows_and_defines", "scene.shows_and_defines", "timeline.not_event"}}, // its place and present
		{"timeline lists a scene that shows", with(with(scene(""), "wiki/scenes/s2.md", canontest.Page("scene", "s2", "pov: ann\nshows: [s1]")), "wiki/timeline.md", canontest.Timeline("s1", "s2")), []string{"outline.scene_unlisted", "timeline.not_event"}},
		{"periods", with(scene(""), "wiki/timeline.md", canontest.Page("timeline", "timeline", "periods:\n  - title: Then\n    events: [s1]")), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, findings := load(t, tt.store)
			if got := codes(findings); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("codes = %v, want %v\n%v", got, tt.want, findings)
			}
		})
	}
}

func TestOutlineAndTimelineMissing(t *testing.T) {
	m := canontest.Book([2]string{"s1", ""})
	delete(m, "wiki/outline.md")
	delete(m, "wiki/timeline.md")
	_, findings := load(t, m)
	if got := codes(findings); !reflect.DeepEqual(got, []string{"outline.missing", "timeline.missing"}) {
		t.Errorf("codes = %v", got)
	}
}

func TestFindingLines(t *testing.T) {
	m := canontest.Book([2]string{"s1", "changes:\n  - learns: {who: ann, fact: secret}\n  - teleports: {who: ann}"})
	_, findings := load(t, m)
	if len(findings) != 1 {
		t.Fatalf("findings = %v", findings)
	}
	// Frontmatter: --- on 1, type..updated on 2-7, pov..length on 8-12,
	// changes on 13, first change 14, second 15.
	if f := findings[0]; f.Path != "wiki/scenes/s1.md" || f.Line != 15 || f.ID != "s1" {
		t.Errorf("finding = %+v", f)
	}
}
