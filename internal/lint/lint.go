// Package lint checks a canon: what canon.Load reports about shapes, IDs, the
// outline and the timeline; references between pages; scene and event
// fields; and the state contradictions and impossible recalls state.Derive
// finds. A canon with any error is refused by
// compile.
package lint

import (
	"fmt"
	"sort"
	"strings"

	"novel-crew/internal/canon"
	"novel-crew/internal/diag"
	"novel-crew/internal/state"
)

// Result is a linted canon.
type Result struct {
	Book       *canon.Book
	Derivation *state.Derivation
	Findings   []diag.Finding
}

// Run loads a snapshot and runs every check.
func Run(snap canon.Snapshot) Result {
	book, findings := canon.Load(snap)
	findings = append(findings, References(book)...)
	d := state.Derive(book)
	findings = append(findings, d.Findings...)
	diag.Sort(findings)
	return Result{Book: book, Derivation: d, Findings: findings}
}

type checker struct {
	b        *canon.Book
	findings diag.List
}

// expect reports a reference that is unknown or names the wrong kind. Empty
// references are for the caller to require.
func (c *checker) expect(id string, want canon.Kind, path string, line int, owner, field string) {
	if id == "" {
		return
	}
	got, ok := c.b.KindOf(id)
	switch {
	case !ok:
		c.findings.Add(diag.Error, "ref.unknown", path, line, owner, "%s names %s, which is not declared in canon", field, id)
	case got != want:
		c.findings.Add(diag.Error, "ref.wrong_kind", path, line, owner, "%s names %s, which is a %s, not a %s", field, id, got, want)
	}
}

// References checks every reference in character starting state, events and
// scenes, and the fields later stages need.
func References(b *canon.Book) []diag.Finding {
	c := &checker{b: b}
	for _, id := range sorted(b.Characters) {
		c.character(b.Characters[id])
	}
	for _, id := range sorted(b.Events) {
		c.event(b.Events[id])
	}
	for _, id := range sorted(b.Scenes) {
		c.scene(b.Scenes[id])
	}
	return c.findings
}

// expectEvent reports a reference that is not an event: unknown, another
// kind, or a scene that shows other events.
func (c *checker) expectEvent(r canon.Ref, path, owner, field string) {
	if r.ID == "" {
		return
	}
	why := c.b.NotEvent(r.ID)
	switch {
	case why == "":
	case !c.known(r.ID):
		c.findings.Add(diag.Error, "ref.unknown", path, r.Line, owner, "%s names %s, %s", field, r.ID, why)
	default:
		c.findings.Add(diag.Error, "ref.wrong_kind", path, r.Line, owner, "%s names %s, %s", field, r.ID, why)
	}
}

func (c *checker) known(id string) bool {
	_, ok := c.b.KindOf(id)
	return ok
}

func (c *checker) character(ch *canon.Character) {
	st := ch.Start
	c.expect(st.At.ID, canon.KindPlace, ch.Path, st.At.Line, ch.ID, "start.at")
	for _, r := range st.Knows {
		c.expect(r.ID, canon.KindFact, ch.Path, r.Line, ch.ID, "start.knows")
	}
	for _, r := range st.Believes {
		c.expect(r.ID, canon.KindFact, ch.Path, r.Line, ch.ID, "start.believes")
	}
	for _, r := range st.Carries {
		c.expect(r.ID, canon.KindItem, ch.Path, r.Line, ch.ID, "start.carries")
	}
	for _, p := range st.Relationships {
		c.expect(p.Key, canon.KindCharacter, ch.Path, p.Line, ch.ID, "start.relationships")
	}
}

func (c *checker) event(e *canon.Event) {
	// A scene's own event reports missing fields as the scene's.
	code := "event.field_missing"
	if e.Scene != "" {
		code = "scene.field_missing"
	}
	if e.Place.ID == "" {
		c.findings.Add(diag.Error, code, e.Path, 1, e.ID, "%s has no place", e.ID)
	}
	if len(e.Present) == 0 {
		c.findings.Add(diag.Error, code, e.Path, 1, e.ID, "%s has no present", e.ID)
	}
	c.expect(e.Place.ID, canon.KindPlace, e.Path, e.Place.Line, e.ID, "place")
	present := map[string]bool{}
	for _, r := range e.Present {
		c.expect(r.ID, canon.KindCharacter, e.Path, r.Line, e.ID, "present")
		if present[r.ID] {
			c.findings.Add(diag.Warning, "scene.present_twice", e.Path, r.Line, e.ID, "%s is listed in present twice", r.ID)
		}
		present[r.ID] = true
	}
	for i, ch := range e.Changes {
		field := fmt.Sprintf("changes[%d].%s", i, ch.Op)
		for _, who := range ch.Who {
			c.expect(who, canon.KindCharacter, e.Path, ch.Line, e.ID, field+".who")
		}
		switch ch.Op {
		case canon.OpLearns, canon.OpBelieves, canon.OpDoubts:
			c.expect(ch.Fact, canon.KindFact, e.Path, ch.Line, e.ID, field+".fact")
		case canon.OpGains, canon.OpLoses:
			c.expect(ch.Item, canon.KindItem, e.Path, ch.Line, e.ID, field+".item")
		case canon.OpGives:
			c.expect(ch.Item, canon.KindItem, e.Path, ch.Line, e.ID, field+".item")
			c.expect(ch.To, canon.KindCharacter, e.Path, ch.Line, e.ID, field+".to")
		case canon.OpMoves:
			c.expect(ch.To, canon.KindPlace, e.Path, ch.Line, e.ID, field+".to")
		case canon.OpHeals:
			c.expect(ch.Injury, canon.KindInjury, e.Path, ch.Line, e.ID, field+".injury")
		case canon.OpRelationship:
			c.expect(ch.With, canon.KindCharacter, e.Path, ch.Line, e.ID, field+".with")
		}
	}
}

func (c *checker) scene(s *canon.Scene) {
	missing := func(sev diag.Severity, field string) {
		c.findings.Add(sev, "scene.field_missing", s.Path, 1, s.ID, "scene %s has no %s", s.ID, field)
	}
	if s.POV.ID == "" {
		missing(diag.Error, "pov")
	}
	if s.Register == "" {
		missing(diag.Warning, "register")
	} else if !canon.Registers[s.Register] {
		line := s.Lines["register"]
		c.findings.Add(diag.Error, "scene.register", s.Path, line, s.ID, "register %q is not workhorse, set_piece or breather", s.Register)
	}
	if s.Length == nil {
		missing(diag.Warning, "length")
	}
	c.expect(s.POV.ID, canon.KindCharacter, s.Path, s.POV.Line, s.ID, "pov")
	for _, r := range s.Shows {
		c.expectEvent(r, s.Path, s.ID, "shows")
	}
	for _, r := range s.Recalls {
		c.expectEvent(r, s.Path, s.ID, "recalls")
	}

	// The pov must be present at the scene's event, or at one it shows.
	if s.POV.ID == "" {
		return
	}
	checked := false
	for _, id := range s.EventIDs() {
		e, ok := c.b.Events[id]
		if !ok || len(e.Present) == 0 {
			continue
		}
		checked = true
		for _, r := range e.Present {
			if r.ID == s.POV.ID {
				return
			}
		}
	}
	if checked {
		c.findings.Add(diag.Error, "scene.pov_absent", s.Path, s.POV.Line, s.ID, "pov %s is not present at %s", s.POV.ID, strings.Join(s.EventIDs(), ", "))
	}
}

func sorted[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
