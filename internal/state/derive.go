// Package state derives every character's state at every event on the
// timeline, reporting changes that contradict it and recalls a scene's
// point-of-view character could not make.
package state

import (
	"fmt"
	"sort"

	"novel-crew/internal/canon"
	"novel-crew/internal/diag"
)

// Since values name the scene that set a value, or Start for the character
// page's starting state.
const Start = "start"

// Sourced is a value with the scene that set it.
type Sourced struct {
	Value string `json:"value"`
	Since string `json:"since"`
}

// Character is one character's derived state.
type Character struct {
	ID string
	At Sourced
	// Knows, Believes and Carries map a fact or item to the scene it was
	// gained in.
	Knows    map[string]string
	Believes map[string]string
	Carries  map[string]string
	// Injuries maps an injury to its description; Relationships maps another
	// character to how this one stands towards them.
	Injuries      map[string]Sourced
	Relationships map[string]Sourced
	Wants         Sourced
	Feels         Sourced
	Dead          bool
	DiedIn        string
}

func newCharacter(id string) *Character {
	return &Character{
		ID: id, Knows: map[string]string{}, Believes: map[string]string{}, Carries: map[string]string{},
		Injuries: map[string]Sourced{}, Relationships: map[string]Sourced{},
	}
}

func (c *Character) clone() *Character {
	out := *c
	out.Knows = cloneMap(c.Knows)
	out.Believes = cloneMap(c.Believes)
	out.Carries = cloneMap(c.Carries)
	out.Injuries = cloneMap(c.Injuries)
	out.Relationships = cloneMap(c.Relationships)
	return &out
}

func cloneMap[V any](m map[string]V) map[string]V {
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Derivation is every character's state before and after every event on the
// timeline.
type Derivation struct {
	Book *canon.Book
	// Order is story order: the events on the timeline.
	Order    []string
	Findings diag.List

	index   map[string]int
	before  map[string]map[string]*Character
	after   map[string]map[string]*Character
	current map[string]*Character
	holder  map[string]string
	// touched lists, per character, the events whose presence or changes
	// involved them, in story order.
	touched map[string][]string
}

// Derive applies starting state, then each event's presence and changes in
// timeline order, recording contradictions as findings, and then checks each
// scene's recalls. A change that names something of the wrong kind is
// skipped here; the lint reference check reports it.
func Derive(b *canon.Book) *Derivation {
	d := &Derivation{
		Book: b, Order: b.StoryOrder, index: map[string]int{},
		before: map[string]map[string]*Character{}, after: map[string]map[string]*Character{},
		current: map[string]*Character{}, holder: map[string]string{}, touched: map[string][]string{},
	}
	for i, id := range d.Order {
		d.index[id] = i
	}
	d.starting()
	for _, id := range d.Order {
		d.before[id] = d.snapshot()
		d.event(b.Events[id])
		d.after[id] = d.snapshot()
	}
	d.recalls()
	return d
}

func (d *Derivation) snapshot() map[string]*Character {
	snap := make(map[string]*Character, len(d.current))
	for id, c := range d.current {
		snap[id] = c.clone()
	}
	return snap
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (d *Derivation) starting() {
	b := d.Book
	for _, id := range sortedKeys(b.Characters) {
		ch := b.Characters[id]
		c := newCharacter(id)
		st := ch.Start
		if b.Is(st.At.ID, canon.KindPlace) {
			c.At = Sourced{Value: st.At.ID, Since: Start}
		}
		for _, r := range st.Knows {
			if f, ok := b.Facts[r.ID]; ok {
				if f.False {
					d.Findings.Add(diag.Error, "state.false_fact_known", ch.Path, r.Line, id, "%s starts knowing %s, which is marked true: false; use believes", id, r.ID)
					continue
				}
				c.Knows[r.ID] = Start
			}
		}
		for _, r := range st.Believes {
			if b.Is(r.ID, canon.KindFact) {
				c.Believes[r.ID] = Start
			}
		}
		for _, r := range st.Carries {
			if !b.Is(r.ID, canon.KindItem) {
				continue
			}
			if other, held := d.holder[r.ID]; held {
				d.Findings.Add(diag.Error, "state.item_held", ch.Path, r.Line, id, "%s starts carrying %s, but %s starts carrying it too", id, r.ID, other)
				continue
			}
			d.holder[r.ID] = id
			c.Carries[r.ID] = Start
		}
		for _, p := range st.Injuries {
			c.Injuries[p.Key] = Sourced{Value: p.Value, Since: Start}
		}
		for _, p := range st.Relationships {
			if b.Is(p.Key, canon.KindCharacter) {
				c.Relationships[p.Key] = Sourced{Value: p.Value, Since: Start}
			}
		}
		if st.Wants != "" {
			c.Wants = Sourced{Value: st.Wants, Since: Start}
		}
		if st.Feels != "" {
			c.Feels = Sourced{Value: st.Feels, Since: Start}
		}
		d.current[id] = c
	}
}

func (d *Derivation) touch(character, event string) {
	list := d.touched[character]
	if len(list) == 0 || list[len(list)-1] != event {
		d.touched[character] = append(list, event)
	}
}

func (d *Derivation) event(s *canon.Event) {
	b := d.Book
	for _, r := range s.Present {
		d.touch(r.ID, s.ID)
	}
	for _, ch := range s.Changes {
		for _, who := range ch.Who {
			d.touch(who, s.ID)
		}
		if ch.Op == canon.OpGives {
			d.touch(ch.To, s.ID)
		}
	}
	for _, r := range s.Present {
		c, ok := d.current[r.ID]
		if !ok {
			continue
		}
		if c.Dead {
			d.Findings.Add(diag.Error, "state.after_death", s.Path, r.Line, s.ID, "%s is present at %s but died in %s", r.ID, s.ID, c.DiedIn)
			continue
		}
		if b.Is(s.Place.ID, canon.KindPlace) {
			c.At = Sourced{Value: s.Place.ID, Since: s.ID}
		}
	}
	for _, ch := range s.Changes {
		for _, who := range ch.Who {
			c, ok := d.current[who]
			if !ok {
				continue
			}
			if c.Dead {
				d.Findings.Add(diag.Error, "state.after_death", s.Path, ch.Line, s.ID, "%s %s %s, but died in %s", who, ch.Op, describe(ch), c.DiedIn)
				continue
			}
			d.apply(s, ch, c)
		}
	}
}

func describe(ch canon.Change) string {
	switch {
	case ch.Fact != "":
		return ch.Fact
	case ch.Item != "":
		return ch.Item
	case ch.Injury != "":
		return ch.Injury
	case ch.With != "":
		return ch.With
	case ch.To != "":
		return ch.To
	}
	return ""
}

func (d *Derivation) apply(s *canon.Event, ch canon.Change, c *Character) {
	b := d.Book
	errorf := func(code, format string, args ...any) {
		d.Findings.Add(diag.Error, code, s.Path, ch.Line, s.ID, format, args...)
	}
	who := c.ID
	switch ch.Op {
	case canon.OpLearns:
		f, ok := b.Facts[ch.Fact]
		if !ok {
			return
		}
		if f.False {
			errorf("state.false_fact_learned", "%s learns %s, which is marked true: false; use believes", who, ch.Fact)
			return
		}
		if since, known := c.Knows[ch.Fact]; known {
			d.Findings.Add(diag.Warning, "state.knows_already", s.Path, ch.Line, s.ID, "%s learns %s, which they have known since %s", who, ch.Fact, since)
			return
		}
		c.Knows[ch.Fact] = s.ID
	case canon.OpBelieves:
		if b.Is(ch.Fact, canon.KindFact) {
			if _, held := c.Believes[ch.Fact]; !held {
				c.Believes[ch.Fact] = s.ID
			}
		}
	case canon.OpDoubts:
		if !b.Is(ch.Fact, canon.KindFact) {
			return
		}
		if _, held := c.Believes[ch.Fact]; !held {
			errorf("state.not_believed", "%s doubts %s, which they do not believe", who, ch.Fact)
			return
		}
		delete(c.Believes, ch.Fact)
	case canon.OpGains:
		if !b.Is(ch.Item, canon.KindItem) {
			return
		}
		if holder, held := d.holder[ch.Item]; held {
			if holder == who {
				errorf("state.item_held", "%s gains %s, which they already carry", who, ch.Item)
			} else {
				errorf("state.item_held", "%s gains %s, which %s carries; use gives", who, ch.Item, holder)
			}
			return
		}
		d.holder[ch.Item] = who
		c.Carries[ch.Item] = s.ID
	case canon.OpLoses:
		if !b.Is(ch.Item, canon.KindItem) {
			return
		}
		if d.holder[ch.Item] != who {
			errorf("state.item_not_carried", "%s loses %s, which they do not carry%s", who, ch.Item, carriedBy(d.holder, ch.Item))
			return
		}
		delete(d.holder, ch.Item)
		delete(c.Carries, ch.Item)
	case canon.OpGives:
		if !b.Is(ch.Item, canon.KindItem) {
			return
		}
		to, ok := d.current[ch.To]
		if !ok {
			return
		}
		if d.holder[ch.Item] != who {
			errorf("state.item_not_carried", "%s gives %s, which they do not carry%s", who, ch.Item, carriedBy(d.holder, ch.Item))
			return
		}
		if to.Dead {
			errorf("state.after_death", "%s gives %s to %s, who died in %s", who, ch.Item, to.ID, to.DiedIn)
			return
		}
		delete(c.Carries, ch.Item)
		d.holder[ch.Item] = to.ID
		to.Carries[ch.Item] = s.ID
	case canon.OpMoves:
		if b.Is(ch.To, canon.KindPlace) {
			c.At = Sourced{Value: ch.To, Since: s.ID}
		}
	case canon.OpInjured:
		c.Injuries[ch.Injury] = Sourced{Value: ch.Says, Since: s.ID}
	case canon.OpHeals:
		if !b.Is(ch.Injury, canon.KindInjury) {
			return
		}
		if _, hurt := c.Injuries[ch.Injury]; !hurt {
			errorf("state.injury_absent", "%s heals %s, which they do not have", who, ch.Injury)
			return
		}
		delete(c.Injuries, ch.Injury)
	case canon.OpRelationship:
		if b.Is(ch.With, canon.KindCharacter) {
			c.Relationships[ch.With] = Sourced{Value: ch.To, Since: s.ID}
		}
	case canon.OpWants:
		c.Wants = Sourced{Value: ch.Says, Since: s.ID}
	case canon.OpFeels:
		c.Feels = Sourced{Value: ch.Says, Since: s.ID}
	case canon.OpDies:
		c.Dead = true
		c.DiedIn = s.ID
	}
}

func carriedBy(holder map[string]string, item string) string {
	if h, ok := holder[item]; ok {
		return " (" + h + " does)"
	}
	return " (nobody does)"
}

// recalls checks each scene's recalled events: each must come before the
// scene on the timeline, and the point-of-view character must have been
// present at it or, by the end of the scene's events, know a fact its changes
// taught someone.
func (d *Derivation) recalls() {
	b := d.Book
	for _, id := range sortedKeys(b.Scenes) {
		s := b.Scenes[id]
		if len(s.Recalls) == 0 {
			continue
		}
		first, last, ok := d.span(s)
		if !ok {
			continue // none of its events happen; the timeline check reports why
		}
		pov := s.POV.ID
		for _, r := range s.Recalls {
			at, onTimeline := d.index[r.ID]
			if !onTimeline {
				continue
			}
			if at >= first {
				d.Findings.Add(diag.Error, "recall.not_earlier", s.Path, r.Line, id, "%s recalls %s, which is not before it on the timeline", id, r.ID)
				continue
			}
			if d.witnessed(pov, r.ID) || d.heardOf(pov, r.ID, d.Order[last]) {
				continue
			}
			d.Findings.Add(diag.Error, "recall.unknown_to_pov", s.Path, r.Line, id,
				"%s recalls %s, but %s was not there and by then knows no fact it taught; add a learns", id, r.ID, pov)
		}
	}
}

// span gives the timeline positions of the earliest and latest events a
// scene shows.
func (d *Derivation) span(s *canon.Scene) (first, last int, ok bool) {
	for _, id := range s.EventIDs() {
		i, on := d.index[id]
		if !on {
			continue
		}
		if !ok || i < first {
			first = i
		}
		if !ok || i > last {
			last = i
		}
		ok = true
	}
	return first, last, ok
}

func (d *Derivation) witnessed(character, event string) bool {
	for _, r := range d.Book.Events[event].Present {
		if r.ID == character {
			return true
		}
	}
	return false
}

// heardOf reports whether, after the given event, a character knows any fact
// that the recalled event's changes taught.
func (d *Derivation) heardOf(character, recalled, by string) bool {
	c, ok := d.after[by][character]
	if !ok {
		return false
	}
	for _, ch := range d.Book.Events[recalled].Changes {
		if ch.Op != canon.OpLearns {
			continue
		}
		if _, knows := c.Knows[ch.Fact]; knows {
			return true
		}
	}
	return false
}

// Influences returns the events before the given timeline position that
// were present for, or changed, any of the given characters: the events
// their derived state there was built from. They are in story order.
func (d *Derivation) Influences(characters []string, before int) []string {
	seen := map[string]bool{}
	for _, c := range characters {
		for _, ev := range d.touched[c] {
			if d.index[ev] < before {
				seen[ev] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for _, ev := range d.Order {
		if seen[ev] {
			out = append(out, ev)
		}
	}
	return out
}

// Index returns an event's position on the timeline, from 0.
func (d *Derivation) Index(event string) (int, bool) {
	i, ok := d.index[event]
	return i, ok
}

// Resolve gives the event whose start a scene or event's state is taken at:
// the event itself, or the earliest event a scene shows.
func (d *Derivation) Resolve(id string) (string, error) {
	b := d.Book
	if s, ok := b.Scenes[id]; ok {
		first, _, ok := d.span(s)
		if !ok {
			return "", fmt.Errorf("none of the events scene %s shows is on the timeline", id)
		}
		return d.Order[first], nil
	}
	if _, ok := b.Events[id]; ok {
		if _, on := d.index[id]; !on {
			return "", fmt.Errorf("event %s is not on the timeline", id)
		}
		return id, nil
	}
	return "", fmt.Errorf("%s is not a scene or an event in canon", id)
}

// At returns a character's state at the start of a scene or event: before
// its presence or changes apply.
func (d *Derivation) At(character, id string) (*Character, error) {
	if _, ok := d.Book.Characters[character]; !ok {
		return nil, fmt.Errorf("%s is not a character in canon", character)
	}
	event, err := d.Resolve(id)
	if err != nil {
		return nil, err
	}
	return d.before[event][character].clone(), nil
}
