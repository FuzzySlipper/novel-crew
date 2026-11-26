package state_test

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"novel-crew/internal/canon"
	"novel-crew/internal/canontest"
	"novel-crew/internal/diag"
	"novel-crew/internal/state"
)

func book(t *testing.T, store canon.Store) *canon.Book {
	t.Helper()
	snap, err := store.Snapshot(context.Background(), canon.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	b, findings := canon.Load(snap)
	if len(findings) != 0 {
		t.Fatalf("load findings: %v", findings)
	}
	return b
}

func codes(findings []diag.Finding) []string {
	var out []string
	for _, f := range findings {
		out = append(out, f.Code)
	}
	sort.Strings(out)
	return out
}

func at(t *testing.T, d *state.Derivation, character, id string) *state.Character {
	t.Helper()
	c, err := d.At(character, id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStoryOrderIsTheTimeline(t *testing.T) {
	m := canontest.Book(
		[2]string{"a", ""},
		[2]string{"b", ""},
		[2]string{"c", "changes:\n  - learns: {who: ann, fact: secret}"},
	)
	m["wiki/timeline.md"] = canontest.Timeline("c", "a", "b")
	d := state.Derive(book(t, m))
	if !reflect.DeepEqual(d.Order, []string{"c", "a", "b"}) {
		t.Fatalf("order = %v", d.Order)
	}
	// c is read last but happens first, so ann already knows at a.
	if got := at(t, d, "ann", "a").Knows["secret"]; got != "c" {
		t.Errorf("ann knows secret since %q, want c", got)
	}
}

func TestReorderingTheOutlineChangesNothing(t *testing.T) {
	scenes := [][2]string{
		{"a", "changes:\n  - gives: {who: ann, item: lamp, to: ben}"},
		{"b", "changes:\n  - learns: {who: ben, fact: secret}\n  - moves: {who: ann, to: tower}"},
		{"c", "changes:\n  - relationship: {who: ben, with: ann, to: owes}"},
	}
	derive := func(outline ...string) *state.Derivation {
		m := canontest.Book(scenes...)
		m["wiki/outline.md"] = canontest.Outline(outline...)
		return state.Derive(book(t, m))
	}
	one, two := derive("a", "b", "c"), derive("c", "a", "b")
	for _, id := range []string{"a", "b", "c"} {
		for _, who := range []string{"ann", "ben"} {
			if !reflect.DeepEqual(at(t, one, who, id), at(t, two, who, id)) {
				t.Errorf("%s at %s differs between reading orders", who, id)
			}
		}
	}
}

func TestOffstageEvent(t *testing.T) {
	m := canontest.Book([2]string{"a", ""}, [2]string{"b", ""})
	m["wiki/fire.md"] = canontest.Event("fire", "present: [ann]\nchanges:\n  - gives: {who: ann, item: lamp, to: ben}")
	m["wiki/timeline.md"] = canontest.Timeline("a", "fire", "b")
	d := state.Derive(book(t, m))
	if len(d.Findings) != 0 {
		t.Fatalf("findings: %v", d.Findings)
	}
	if got := at(t, d, "ben", "b").Carries["lamp"]; got != "fire" {
		t.Errorf("ben carries the lamp since %q, want fire", got)
	}
	if _, ok := at(t, d, "ben", "fire").Carries["lamp"]; ok {
		t.Error("state at fire already includes the fire's changes")
	}
}

func TestReplayedEventAppliesOnce(t *testing.T) {
	m := canontest.Book([2]string{"a", "changes:\n  - gives: {who: ann, item: lamp, to: ben}"})
	m["wiki/scenes/b.md"] = canontest.Page("scene", "b", "pov: ben\nshows: [a]\nregister: breather\nlength: {words: 900, tolerance: 100}")
	m["wiki/outline.md"] = canontest.Outline("a", "b")
	d := state.Derive(book(t, m))
	// Applying a's gives twice would fail: ann no longer carries the lamp.
	if len(d.Findings) != 0 {
		t.Fatalf("findings: %v", d.Findings)
	}
	if ev, err := d.Resolve("b"); err != nil || ev != "a" {
		t.Errorf("Resolve(b) = %q, %v; want a", ev, err)
	}
	if !reflect.DeepEqual(at(t, d, "ben", "b"), at(t, d, "ben", "a")) {
		t.Error("the replay scene's state is not the state at the event it shows")
	}
}

func TestMontageStartsAtItsEarliestEvent(t *testing.T) {
	m := canontest.Book([2]string{"a", ""}, [2]string{"b", "changes:\n  - learns: {who: ann, fact: secret}"}, [2]string{"c", ""})
	m["wiki/scenes/m.md"] = canontest.Page("scene", "m", "pov: ann\nshows: [c, b]")
	m["wiki/outline.md"] = canontest.Outline("a", "b", "c", "m")
	d := state.Derive(book(t, m))
	if ev, _ := d.Resolve("m"); ev != "b" {
		t.Errorf("montage starts at %q, want b", ev)
	}
}

func TestRecalls(t *testing.T) {
	fire := canontest.Event("fire", "present: [ben]\nfacts:\n  burned: \"The tower burned.\"\nchanges:\n  - learns: {who: ben, fact: burned}")
	tests := []struct {
		name     string
		scenes   [][2]string
		timeline []string
		codes    []string
	}{
		{"witnessed", [][2]string{{"a", ""}, {"b", "recalls: [a]"}}, []string{"a", "b"}, nil},
		{"recalled before it happens", [][2]string{{"a", "recalls: [b]"}, {"b", ""}}, []string{"a", "b"}, []string{"recall.not_earlier"}},
		{"recalling itself", [][2]string{{"a", "recalls: [a]"}}, []string{"a"}, []string{"recall.not_earlier"}},
		{"neither saw nor heard", [][2]string{{"b", "recalls: [fire]"}}, []string{"fire", "b"}, []string{"recall.unknown_to_pov"}},
		{"heard before the scene", [][2]string{{"a", "changes:\n  - learns: {who: ann, fact: burned}"}, {"b", "recalls: [fire]"}}, []string{"fire", "a", "b"}, nil},
		{"heard during the scene", [][2]string{{"b", "recalls: [fire]\nchanges:\n  - learns: {who: ann, fact: burned}"}}, []string{"fire", "b"}, nil},
		{"heard only later", [][2]string{{"b", "recalls: [fire]"}, {"c", "changes:\n  - learns: {who: ann, fact: burned}"}}, []string{"fire", "b", "c"}, []string{"recall.unknown_to_pov"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := canontest.Book(tt.scenes...)
			for _, id := range tt.timeline {
				if id == "fire" {
					m["wiki/fire.md"] = fire
				}
			}
			m["wiki/timeline.md"] = canontest.Timeline(tt.timeline...)
			d := state.Derive(book(t, m))
			if got := codes(d.Findings); !reflect.DeepEqual(got, tt.codes) {
				t.Errorf("codes = %v, want %v\n%v", got, tt.codes, d.Findings)
			}
		})
	}
}

func TestFixtureState(t *testing.T) {
	d := state.Derive(book(t, canon.DirStore{Dir: canontest.Fixture()}))
	if len(d.Findings) != 0 {
		t.Fatalf("findings: %v", d.Findings)
	}
	if want := []string{"s04", "mara-sent-to-kell", "s01", "s02", "bond-store-fire", "s03", "s05"}; !reflect.DeepEqual(d.Order, want) {
		t.Fatalf("order = %v, want %v", d.Order, want)
	}

	// The flashback happens first on the timeline, so it is known in s01
	// although it is read fourth.
	// Starting state is the start of the timeline, nine years before the
	// audit; an offstage event carries Mara into the main story.
	young := at(t, d, "mara", "s04")
	if young.Wants.Value != "For her brother's boat to come home." || len(young.Knows) != 0 {
		t.Errorf("mara at s04: %+v", young)
	}
	mara := at(t, d, "mara", "s01")
	if mara.Knows["brother-drowned"] != "s04" || mara.Knows["customs-tithe"] != "mara-sent-to-kell" || mara.Wants.Since != "mara-sent-to-kell" {
		t.Errorf("mara at s01 knows %v", mara.Knows)
	}
	if len(mara.Carries) != 0 {
		t.Errorf("mara at s01 carries %v", mara.Carries)
	}

	mara = at(t, d, "mara", "s05")
	if mara.Knows["ledger-forged"] != "s03" {
		t.Errorf("mara at s05 knows %v", mara.Knows)
	}
	if _, ok := mara.Knows["bond-store-burned"]; ok {
		t.Error("mara knows of the fire before Sela tells her in s05")
	}
	if mara.Carries["brass-key"] != "s02" {
		t.Errorf("mara at s05 carries %v", mara.Carries)
	}
	if got := mara.Injuries["cut-palm"].Since; got != "s03" {
		t.Errorf("cut-palm since %q", got)
	}
	if mara.At != (state.Sourced{Value: "customs-house", Since: "s03"}) {
		t.Errorf("mara at s05 is at %+v", mara.At)
	}

	// The offstage fire.
	sela := at(t, d, "sela", "s05")
	if sela.Knows["bond-store-burned"] != "bond-store-fire" || sela.Feels.Since != "bond-store-fire" {
		t.Errorf("sela at s05: %+v", sela)
	}

	// s06 shows s05 again, from Tobin's side.
	if !reflect.DeepEqual(at(t, d, "tobin", "s06"), at(t, d, "tobin", "s05")) {
		t.Error("tobin at s06 differs from tobin at s05")
	}
	tobin := at(t, d, "tobin", "s05")
	if len(tobin.Carries) != 0 || tobin.Relationships["mara"].Value != "fond of" {
		t.Errorf("tobin at s05: %+v", tobin)
	}
	if _, ok := tobin.Believes["mara-informer"]; ok {
		t.Error("tobin believes mara-informer before s05 happens")
	}

	for _, bad := range [][2]string{{"mara", "s99"}, {"quay", "s01"}, {"mara", "harbour-gate"}} {
		if _, err := d.At(bad[0], bad[1]); err == nil {
			t.Errorf("At(%s, %s) should fail", bad[0], bad[1])
		}
	}
}

func TestAtReturnsACopy(t *testing.T) {
	d := state.Derive(book(t, canon.DirStore{Dir: canontest.Fixture()}))
	c, _ := d.At("mara", "s05")
	c.Knows["invented"] = "s01"
	again, _ := d.At("mara", "s05")
	if _, ok := again.Knows["invented"]; ok {
		t.Error("At shares state between calls")
	}
}

func TestContradictions(t *testing.T) {
	tests := []struct {
		name   string
		scenes [][2]string
		codes  []string
	}{
		{"clean", [][2]string{{"a", "changes:\n  - learns: {who: ann, fact: secret}\n  - gives: {who: ann, item: lamp, to: ben}"}}, nil},
		{"learning a false fact", [][2]string{{"a", "changes:\n  - learns: {who: ben, fact: rumour}"}}, []string{"state.false_fact_learned"}},
		{"believing a false fact is fine", [][2]string{{"a", "changes:\n  - believes: {who: ann, fact: rumour}"}}, nil},
		{"learning twice warns", [][2]string{{"a", "changes:\n  - learns: {who: ann, fact: secret}"}, {"b", "changes:\n  - learns: {who: ann, fact: secret}"}}, []string{"state.knows_already"}},
		{"doubting what is not believed", [][2]string{{"a", "changes:\n  - doubts: {who: ann, fact: rumour}"}}, []string{"state.not_believed"}},
		{"believe then doubt", [][2]string{{"a", "changes:\n  - believes: {who: ann, fact: rumour}"}, {"b", "changes:\n  - doubts: {who: ann, fact: rumour}"}}, nil},
		{"giving what is not carried", [][2]string{{"a", "changes:\n  - gives: {who: ben, item: lamp, to: ann}"}}, []string{"state.item_not_carried"}},
		{"losing what is not carried", [][2]string{{"a", "changes:\n  - loses: {who: ben, item: rope}"}}, []string{"state.item_not_carried"}},
		{"gaining what someone carries", [][2]string{{"a", "changes:\n  - gains: {who: ben, item: lamp}"}}, []string{"state.item_held"}},
		{"gaining what you carry", [][2]string{{"a", "changes:\n  - gains: {who: ann, item: lamp}"}}, []string{"state.item_held"}},
		{"lose then gain", [][2]string{{"a", "changes:\n  - loses: {who: ann, item: lamp}\n  - gains: {who: ben, item: lamp}"}}, nil},
		{"healing an injury not had", [][2]string{{"a", "changes:\n  - injured: {who: ann, injury: cut, says: a cut}\n  - heals: {who: ben, injury: cut}"}}, []string{"state.injury_absent"}},
		{"healing twice", [][2]string{{"a", "changes:\n  - injured: {who: ann, injury: cut, says: a cut}\n  - heals: {who: ann, injury: cut}\n  - heals: {who: ann, injury: cut}"}}, []string{"state.injury_absent"}},
		{"present after death", [][2]string{{"a", "changes:\n  - dies: {who: ben}"}, {"b", ""}}, []string{"state.after_death"}},
		{"changed after death", [][2]string{{"a", "present: [ann]\nchanges:\n  - dies: {who: ben}"}, {"b", "present: [ann]\nchanges:\n  - learns: {who: ben, fact: secret}"}}, []string{"state.after_death"}},
		{"given to the dead", [][2]string{{"a", "present: [ann]\nchanges:\n  - dies: {who: ben}"}, {"b", "present: [ann]\nchanges:\n  - gives: {who: ann, item: lamp, to: ben}"}}, []string{"state.after_death"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := state.Derive(book(t, canontest.Book(tt.scenes...)))
			if got := codes(d.Findings); !reflect.DeepEqual(got, tt.codes) {
				t.Errorf("codes = %v, want %v\n%v", got, tt.codes, d.Findings)
			}
		})
	}
}

func TestFlashbackBeforeADeath(t *testing.T) {
	// Read after the death, but it happens before it.
	m := canontest.Book([2]string{"a", "present: [ann]\nchanges:\n  - dies: {who: ben}"}, [2]string{"b", ""})
	m["wiki/timeline.md"] = canontest.Timeline("b", "a")
	if d := state.Derive(book(t, m)); len(d.Findings) != 0 {
		t.Errorf("findings: %v", d.Findings)
	}
}

func TestStartingStateContradictions(t *testing.T) {
	m := canontest.Book([2]string{"a", ""})
	m["wiki/ben.md"] = canontest.Page("character", "ben", "start:\n  at: tower\n  knows: [rumour]\n  carries: [lamp]")
	d := state.Derive(book(t, m))
	if got, want := codes(d.Findings), []string{"state.false_fact_known", "state.item_held"}; !reflect.DeepEqual(got, want) {
		t.Errorf("codes = %v, want %v\n%v", got, want, d.Findings)
	}
}

func TestPresenceAndMoves(t *testing.T) {
	d := state.Derive(book(t, canontest.Book(
		[2]string{"a", "changes:\n  - moves: {who: ben, to: tower}"},
		[2]string{"b", "present: [ann]"},
	)))
	if got := at(t, d, "ben", "b").At; got != (state.Sourced{Value: "tower", Since: "a"}) {
		t.Errorf("ben at %+v, want the tower since a", got)
	}
	if got := at(t, d, "ann", "b").At; got != (state.Sourced{Value: "quay", Since: "a"}) {
		t.Errorf("ann at %+v, want the quay since a", got)
	}
}
