// Package packet compiles one scene's packet: everything a writer needs for
// that scene, taken from canon at one revision. Compiling is deterministic:
// the same canon and the same Format give byte-identical packets.
package packet

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"novel-crew/internal/canon"
	"novel-crew/internal/state"
)

// Format is the packet format version, the "compiler version" in the spec.
// Raise it whenever Compile's output could change for the same canon: the
// packet cache refuses to replace a cached packet with different bytes, so a
// change without a bump fails the first time an old commit is recompiled.
const Format = 2

// Tokens estimates a text's tokens by a fixed rule (a token per four
// characters, rounded up), so budget checks are deterministic.
func Tokens(text string) int {
	return (utf8.RuneCountInString(text) + 3) / 4
}

// Input is one canon page a packet drew from.
type Input struct {
	ID   string
	Path string
	Blob string
}

// Part is one top-level section of a packet body, with its size.
type Part struct {
	Name   string
	Tokens int
}

// Packet is one compiled scene.
type Packet struct {
	Book  string
	Scene string
	// Canon is the canon revision compiled from.
	Canon string
	// Text is the whole packet: a YAML header for tools, then the body the
	// writer reads.
	Text []byte
	// Tokens is the body's estimated size; Budget the style page's limit (0
	// for none).
	Tokens int
	Budget int
	Parts  []Part
	// Events are the events the scene shows, in story order; StateFrom the
	// earlier events the characters' state was derived from.
	Events    []string
	StateFrom []string
	Inputs    []Input
}

// BudgetError is a packet over its token budget.
type BudgetError struct {
	Packet *Packet
}

func (e *BudgetError) Error() string {
	parts := append([]Part(nil), e.Packet.Parts...)
	sort.SliceStable(parts, func(i, j int) bool { return parts[i].Tokens > parts[j].Tokens })
	var largest []string
	for i, p := range parts {
		if i == 3 {
			break
		}
		largest = append(largest, fmt.Sprintf("%s %d", p.Name, p.Tokens))
	}
	return fmt.Sprintf("%s is %d tokens, over the budget of %d (largest parts: %s)",
		e.Packet.Scene, e.Packet.Tokens, e.Packet.Budget, strings.Join(largest, ", "))
}

// compiler holds one scene's compilation.
type compiler struct {
	b      *canon.Book
	d      *state.Derivation
	scene  *canon.Scene
	inputs map[string]*canon.Page
}

// Compile builds a scene's packet from a linted canon and its derivation.
// The canon must have no lint errors; Compile checks only what it needs.
func Compile(b *canon.Book, d *state.Derivation, book, sceneID string) (*Packet, error) {
	s, ok := b.Scenes[sceneID]
	if !ok {
		return nil, fmt.Errorf("%s is not a scene in canon", sceneID)
	}
	if _, listed := b.Position[sceneID]; !listed {
		return nil, fmt.Errorf("scene %s is not in the outline, so it has no packet", sceneID)
	}
	if b.Style == nil {
		return nil, fmt.Errorf("there is no style page")
	}
	start, err := d.Resolve(sceneID)
	if err != nil {
		return nil, err
	}
	c := &compiler{b: b, d: d, scene: s, inputs: map[string]*canon.Page{}}
	events := c.events()
	present := c.present(events)
	startIdx, _ := d.Index(start)

	c.page(s.Page)
	c.page(b.Style.Page)
	c.page(b.Outline.Page)
	c.page(b.Timeline.Page)

	var body strings.Builder
	parts := []struct {
		name string
		text string
	}{
		{"scene", c.sceneSection(events, present)},
		{"characters", c.characters(present, start)},
		{"places", c.places(events)},
		{"world", c.world()},
		{"style", c.style()},
	}
	fmt.Fprintf(&body, "# %s: %s\n", s.ID, s.Title)
	var partSizes []Part
	for _, p := range parts {
		if p.text == "" {
			continue
		}
		body.WriteString("\n" + p.text)
		partSizes = append(partSizes, Part{Name: p.name, Tokens: Tokens(p.text)})
	}

	stateFrom := d.Influences(present, startIdx)
	for _, ev := range stateFrom {
		c.event(ev)
	}
	pk := &Packet{
		Book: book, Scene: sceneID, Canon: b.Rev, Tokens: Tokens(body.String()), Budget: b.Style.BudgetTokens,
		Parts: partSizes, Events: events, StateFrom: stateFrom, Inputs: c.inputList(),
	}
	pk.Text = []byte(pk.header() + body.String())
	if pk.Budget > 0 && pk.Tokens > pk.Budget {
		return pk, &BudgetError{Packet: pk}
	}
	return pk, nil
}

// Body returns a packet's body: what the writer reads, without the header.
func Body(text []byte) string {
	s := string(text)
	if strings.HasPrefix(s, "---\n") {
		if i := strings.Index(s[4:], "\n---\n"); i >= 0 {
			return strings.TrimLeft(s[4+i+5:], "\n")
		}
	}
	return s
}

func (p *Packet) header() string {
	var h strings.Builder
	h.WriteString("---\n")
	fmt.Fprintf(&h, "packet: %d\n", Format)
	fmt.Fprintf(&h, "book: %s\n", p.Book)
	fmt.Fprintf(&h, "scene: %s\n", p.Scene)
	fmt.Fprintf(&h, "canon: %s\n", p.Canon)
	fmt.Fprintf(&h, "events: [%s]\n", strings.Join(p.Events, ", "))
	fmt.Fprintf(&h, "state_from: [%s]\n", strings.Join(p.StateFrom, ", "))
	fmt.Fprintf(&h, "tokens: %d\n", p.Tokens)
	fmt.Fprintf(&h, "budget: %d\n", p.Budget)
	h.WriteString("inputs:\n")
	for _, in := range p.Inputs {
		fmt.Fprintf(&h, "  - {id: %s, path: %s, blob: %s}\n", in.ID, in.Path, in.Blob)
	}
	h.WriteString("---\n\n")
	return h.String()
}

// events returns the events the scene shows that are on the timeline, in
// story order.
func (c *compiler) events() []string {
	var out []string
	for _, id := range c.scene.EventIDs() {
		if _, on := c.d.Index(id); on {
			out = append(out, id)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, _ := c.d.Index(out[i])
		b, _ := c.d.Index(out[j])
		return a < b
	})
	return out
}

// present lists everyone present at the scene's events, in the order they
// are first listed.
func (c *compiler) present(events []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range events {
		for _, r := range c.b.Events[id].Present {
			if !seen[r.ID] {
				seen[r.ID] = true
				out = append(out, r.ID)
			}
		}
	}
	return out
}

// page records a page as an input.
func (c *compiler) page(p *canon.Page) {
	if p != nil {
		c.inputs[p.Path] = p
	}
}

// declared records the page that declares an ID (a fact, item, injury, event
// or page) as an input.
func (c *compiler) declared(id string) {
	if e, ok := c.b.IDs[id]; ok {
		c.page(c.b.PageByPath[e.Path])
	}
}

// event records an event's page as an input.
func (c *compiler) event(id string) {
	if e, ok := c.b.Events[id]; ok {
		c.page(c.b.PageByPath[e.Path])
	}
}

func (c *compiler) inputList() []Input {
	paths := make([]string, 0, len(c.inputs))
	for p := range c.inputs {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	out := make([]Input, 0, len(paths))
	for _, p := range paths {
		pg := c.inputs[p]
		out = append(out, Input{ID: pg.ID, Path: pg.Path, Blob: pg.Blob})
	}
	return out
}

// name is a character's, place's or page's title, recording its page as an
// input.
func (c *compiler) name(id string) string {
	c.declared(id)
	if e, ok := c.b.IDs[id]; ok {
		if p := c.b.PageByPath[e.Path]; p != nil && p.ID == id && p.Title != "" {
			return p.Title
		}
	}
	return id
}

func (c *compiler) names(ids []string) string {
	var out []string
	for _, id := range ids {
		out = append(out, c.name(id))
	}
	switch len(out) {
	case 0:
		return ""
	case 1:
		return out[0]
	}
	return strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1]
}

func (c *compiler) fact(id string) string {
	c.declared(id)
	if f, ok := c.b.Facts[id]; ok {
		return fmt.Sprintf("%s [%s]", f.Says, id)
	}
	return id
}

func (c *compiler) item(id string) string {
	c.declared(id)
	if it, ok := c.b.Items[id]; ok {
		return fmt.Sprintf("%s [%s]", it.Says, id)
	}
	return id
}

// Describe renders one change as a sentence, as packets do.
func Describe(b *canon.Book, ch canon.Change) string {
	c := &compiler{b: b, inputs: map[string]*canon.Page{}}
	return c.change(ch)
}

// change renders one change as a sentence the writer must make happen.
func (c *compiler) change(ch canon.Change) string {
	who := c.names(ch.Who)
	switch ch.Op {
	case canon.OpLearns:
		return fmt.Sprintf("%s learns: %s", who, c.fact(ch.Fact))
	case canon.OpBelieves:
		line := fmt.Sprintf("%s comes to believe: %s", who, c.fact(ch.Fact))
		if f, ok := c.b.Facts[ch.Fact]; ok && f.False {
			line += " (It is not true.)"
		}
		return line
	case canon.OpDoubts:
		return fmt.Sprintf("%s stops believing: %s", who, c.fact(ch.Fact))
	case canon.OpGains:
		return fmt.Sprintf("%s comes to have: %s", who, c.item(ch.Item))
	case canon.OpLoses:
		return fmt.Sprintf("%s no longer has: %s", who, c.item(ch.Item))
	case canon.OpGives:
		return fmt.Sprintf("%s gives %s: %s", who, c.name(ch.To), c.item(ch.Item))
	case canon.OpMoves:
		return fmt.Sprintf("%s ends up at %s", who, c.name(ch.To))
	case canon.OpInjured:
		c.declared(ch.Injury)
		return fmt.Sprintf("%s is hurt: %s", who, ch.Says)
	case canon.OpHeals:
		says := ch.Injury
		if inj, ok := c.b.Injuries[ch.Injury]; ok {
			says = inj.Says
			c.declared(ch.Injury)
		}
		return fmt.Sprintf("%s's injury heals: %s", who, says)
	case canon.OpRelationship:
		return fmt.Sprintf("%s, towards %s: %s", who, c.name(ch.With), ch.To)
	case canon.OpWants:
		return fmt.Sprintf("%s now wants: %s", who, ch.Says)
	case canon.OpFeels:
		return fmt.Sprintf("%s now feels: %s", who, ch.Says)
	case canon.OpDies:
		return fmt.Sprintf("%s dies", who)
	}
	return string(ch.Op)
}

// demote renders a page body for inclusion: its title line dropped, its
// level-2 sections as level-4 headings.
func demote(body string) string {
	intro, sections := canon.Sections(body)
	var out []string
	if intro != "" {
		out = append(out, intro)
	}
	for _, s := range sections {
		out = append(out, "#### "+s.Title)
		if s.Body != "" {
			out = append(out, s.Body)
		}
	}
	return strings.Join(out, "\n\n")
}

func (c *compiler) eventFacts(e *canon.Event, out *strings.Builder) {
	fmt.Fprintf(out, "- Place: %s [%s]\n", c.name(e.Place.ID), e.Place.ID)
	when := c.b.Period[e.ID]
	if e.Time != "" && !strings.EqualFold(e.Time, when) {
		if when != "" {
			when += ", "
		}
		when += e.Time
	}
	if when != "" {
		fmt.Fprintf(out, "- Story time: %s\n", when)
	}
	var present []string
	for _, r := range e.Present {
		present = append(present, r.ID)
	}
	fmt.Fprintf(out, "- Present: %s\n", c.names(present))
}

func (c *compiler) eventChanges(e *canon.Event, label string, out *strings.Builder) {
	if len(e.Changes) == 0 {
		out.WriteString("- Nothing changes for anyone.\n")
		return
	}
	fmt.Fprintf(out, "- %s:\n", label)
	for _, ch := range e.Changes {
		fmt.Fprintf(out, "  - %s\n", c.change(ch))
	}
}

// eventBody is what an event's own page says happens: an event page's body,
// or the body of the scene that defines it.
func (c *compiler) eventBody(e *canon.Event) string {
	if p := c.b.PageByPath[e.Path]; p != nil {
		return demote(p.Body)
	}
	return ""
}

func (c *compiler) sceneSection(events, present []string) string {
	s := c.scene
	var out strings.Builder
	out.WriteString("## Scene\n\n")
	pos := c.b.Position[s.ID]
	fmt.Fprintf(&out, "- Reading order: chapter %d, scene %d\n", pos.Chapter, pos.Seq)
	fmt.Fprintf(&out, "- Point of view: %s [%s]\n", c.name(s.POV.ID), s.POV.ID)
	fmt.Fprintf(&out, "- Register: %s\n", s.Register)
	if s.Length != nil {
		fmt.Fprintf(&out, "- Length: %d words, give or take %d\n", s.Length.Words, s.Length.Tolerance)
	}
	if len(s.Latitude) > 0 {
		fmt.Fprintf(&out, "- You may vary freely: %s. Everything else is fixed.\n", strings.Join(s.Latitude, "; "))
	} else {
		out.WriteString("- Everything is fixed: there is no latitude in this scene.\n")
	}

	if s.Own != nil {
		out.WriteString("\n### What happens\n\n")
		c.eventFacts(s.Own, &out)
		c.eventChanges(s.Own, "These changes must happen on the page", &out)
	} else {
		out.WriteString("\n### Events shown\n\nThis scene shows events that happen elsewhere in the book. Their changes are already part of the story; show them from this point of view.\n")
		for _, id := range events {
			e := c.b.Events[id]
			c.event(id)
			fmt.Fprintf(&out, "\n#### %s\n\n", c.eventTitle(e))
			c.eventFacts(e, &out)
			c.eventChanges(e, "What changes in it", &out)
			if body := c.eventBody(e); body != "" {
				out.WriteString("\nWhat happens in it, as its own page tells it:\n\n" + body + "\n")
			}
		}
	}

	out.WriteString("\n### Beats\n\n")
	if beats := demote(s.Body); beats != "" {
		out.WriteString(beats + "\n")
	} else {
		out.WriteString("(none written)\n")
	}

	if len(s.Recalls) > 0 {
		out.WriteString("\n### Recalled\n\nThe point-of-view character remembers these earlier events during the scene.\n")
		for _, r := range s.Recalls {
			e, ok := c.b.Events[r.ID]
			if !ok {
				continue
			}
			c.event(r.ID)
			fmt.Fprintf(&out, "\n#### %s\n\n", c.eventTitle(e))
			c.eventFacts(e, &out)
			if body := c.eventBody(e); body != "" {
				out.WriteString("\n" + body + "\n")
			}
		}
	}
	return out.String()
}

func (c *compiler) eventTitle(e *canon.Event) string {
	if p := c.b.PageByPath[e.Path]; p != nil && p.Title != "" {
		return fmt.Sprintf("%s [%s]", p.Title, e.ID)
	}
	return e.ID
}

// chronological orders IDs by the event that set them, then by ID.
func (c *compiler) chronological(m map[string]string) []string {
	rank := func(since string) int {
		if since == state.Start {
			return -1
		}
		i, _ := c.d.Index(since)
		return i
	}
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		ri, rj := rank(m[ids[i]]), rank(m[ids[j]])
		if ri != rj {
			return ri < rj
		}
		return ids[i] < ids[j]
	})
	return ids
}

func sinces[V any](m map[string]V, since func(V) string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = since(v)
	}
	return out
}

func (c *compiler) characters(present []string, start string) string {
	var out strings.Builder
	out.WriteString("## Characters at the start of the scene\n")
	here := map[string]bool{}
	for _, id := range present {
		here[id] = true
	}
	for _, id := range present {
		ch, ok := c.b.Characters[id]
		if !ok {
			continue
		}
		c.page(ch.Page)
		st, err := c.d.At(id, start)
		if err != nil {
			continue
		}
		role := ""
		if id == c.scene.POV.ID {
			role = ", point of view"
		}
		fmt.Fprintf(&out, "\n### %s [%s]%s\n\n", c.name(id), id, role)
		intro, sections := canon.Sections(ch.Body)
		if intro != "" {
			out.WriteString(intro + "\n\n")
		}
		if st.At.Value != "" {
			fmt.Fprintf(&out, "- Was last at: %s [%s]\n", c.name(st.At.Value), st.At.Value)
		}
		list := func(label string, ids []string, render func(string) string) {
			if len(ids) == 0 {
				fmt.Fprintf(&out, "- %s: nothing\n", label)
				return
			}
			fmt.Fprintf(&out, "- %s:\n", label)
			for _, x := range ids {
				fmt.Fprintf(&out, "  - %s\n", render(x))
			}
		}
		list("Knows", c.chronological(st.Knows), c.fact)
		list("Believes (true or not)", c.chronological(st.Believes), func(f string) string {
			line := c.fact(f)
			if fact, ok := c.b.Facts[f]; ok && fact.False {
				line += " (It is not true.)"
			}
			return line
		})
		list("Carries (the items the plan tracks; ordinary belongings are not listed)", c.chronological(st.Carries), c.item)
		injuries := c.chronological(sinces(st.Injuries, func(s state.Sourced) string { return s.Since }))
		list("Injuries", injuries, func(i string) string {
			c.declared(i)
			return st.Injuries[i].Value
		})
		var towards []string
		for _, other := range c.chronological(sinces(st.Relationships, func(s state.Sourced) string { return s.Since })) {
			if here[other] {
				towards = append(towards, other)
			}
		}
		if len(towards) > 0 {
			out.WriteString("- Towards the others here:\n")
			for _, other := range towards {
				fmt.Fprintf(&out, "  - %s: %s\n", c.name(other), st.Relationships[other].Value)
			}
		}
		if st.Wants.Value != "" {
			fmt.Fprintf(&out, "- Wants: %s\n", st.Wants.Value)
		}
		if st.Feels.Value != "" {
			fmt.Fprintf(&out, "- Feels: %s\n", st.Feels.Value)
		}
		if voice, ok := canon.Find(sections, "voice"); ok && voice.Body != "" {
			fmt.Fprintf(&out, "\n#### Voice\n\n%s\n", voice.Body)
		}
	}
	return out.String()
}

// places renders the place of each event the scene shows.
func (c *compiler) places(events []string) string {
	var ids []string
	seen := map[string]bool{}
	for _, ev := range events {
		id := c.b.Events[ev].Place.ID
		if _, ok := c.b.Places[id]; ok && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("## Places\n")
	for _, id := range ids {
		p := c.b.Places[id]
		c.page(p)
		fmt.Fprintf(&out, "\n### %s [%s]\n\n%s\n", p.Title, id, demote(p.Body))
	}
	return out.String()
}

// world renders the world pages the scene's body links to.
func (c *compiler) world() string {
	var pages []*canon.Page
	for _, target := range canon.Links(c.scene.Page) {
		if p := c.b.PageByPath[target]; p != nil && p.Type == canon.KindWorld {
			pages = append(pages, p)
		}
	}
	if len(pages) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("## World\n")
	for _, p := range pages {
		c.page(p)
		fmt.Fprintf(&out, "\n### %s [%s]\n\n%s\n", p.Title, p.ID, demote(p.Body))
	}
	return out.String()
}

// style renders the style page's opening and the section for the scene's
// register.
func (c *compiler) style() string {
	intro, sections := canon.Sections(c.b.Style.Body)
	var out strings.Builder
	out.WriteString("## Style\n\n")
	if intro != "" {
		out.WriteString(intro + "\n")
	}
	if sec, ok := canon.Find(sections, c.scene.Register); ok {
		fmt.Fprintf(&out, "\n### Register: %s\n\n%s\n", sec.Title, sec.Body)
	}
	return out.String()
}
