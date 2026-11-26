package canon

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/diag"
)

var slug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// declaringKinds are the page types that may declare facts and items.
var declaringKinds = map[Kind]bool{KindWorld: true, KindPlace: true, KindCharacter: true, KindEvent: true, KindScene: true}

type loader struct {
	book      *Book
	findings  diag.List
	outlines  []*Outline
	timelines []*Timeline
}

// Load parses a snapshot into a Book. It returns every page it could read,
// and findings for what it could not: frontmatter, field shapes, IDs, the
// outline and the timeline. References, recalls and state are checked by the
// lint and state packages.
func Load(snap Snapshot) (*Book, []diag.Finding) {
	l := &loader{book: &Book{
		Rev:        snap.Rev,
		PageByPath: map[string]*Page{},
		Files:      map[string]bool{},
		IDs:        map[string]Entity{},
		Characters: map[string]*Character{},
		Places:     map[string]*Page{},
		Scenes:     map[string]*Scene{},
		Events:     map[string]*Event{},
		Facts:      map[string]*Fact{},
		Items:      map[string]*Item{},
		Injuries:   map[string]*Injury{},
		Position:   map[string]Position{},
		Period:     map[string]string{},
	}}
	files := append([]File(nil), snap.Files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	for _, f := range files {
		l.book.Files[f.Path] = true
		l.file(f)
	}
	l.order()
	l.timeline()
	return l.book, l.findings
}

// fm parses one page's frontmatter nodes, translating YAML lines to file
// lines (the frontmatter starts on file line 2).
type fm struct {
	l    *loader
	path string
}

func (p fm) line(n *yaml.Node) int {
	if n == nil {
		return 0
	}
	return n.Line + 1
}

func (p fm) schema(n *yaml.Node, format string, args ...any) {
	p.l.findings.Add(diag.Error, "page.schema", p.path, p.line(n), "", format, args...)
}

func (l *loader) file(f File) {
	text := string(f.Data)
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], "\r") != "---" {
		if path.Base(f.Path) != "index.md" {
			l.findings.Add(diag.Warning, "frontmatter.missing", f.Path, 1, "", "no frontmatter, so not read as canon")
		}
		return
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], "\r") == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		l.findings.Add(diag.Error, "frontmatter.invalid", f.Path, 1, "", "frontmatter is not closed by a --- line")
		return
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:end], "\n")), &doc); err != nil {
		l.findings.Add(diag.Error, "frontmatter.invalid", f.Path, 1, "", "frontmatter is not YAML: %v", err)
		return
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		l.findings.Add(diag.Error, "frontmatter.invalid", f.Path, 1, "", "frontmatter is not a mapping")
		return
	}
	root := doc.Content[0]
	p := fm{l: l, path: f.Path}
	// YAML parsed to nodes keeps duplicate keys, and every reader here takes
	// the first, so a repeated key would silently lose its later value.
	if p.duplicateKeys(root) {
		return
	}
	typ, _ := p.text(get(root, "type"), "type")
	kind := Kind(typ)
	if !PageKinds[kind] {
		return // not a canon page; den-wiki lint covers it
	}
	page := &Page{Path: f.Path, Blob: f.Blob, Type: kind, BodyLine: end + 2}
	page.Body = strings.Join(lines[end+1:], "\n")
	page.Title, _ = p.text(get(root, "title"), "title")
	idNode := get(root, "id")
	id, _ := p.text(idNode, "id")
	if id == "" {
		l.findings.Add(diag.Error, "page.no_id", f.Path, 1, "", "%s page has no id", kind)
		return
	}
	if !l.register(id, kind, f.Path, p.line(idNode)) {
		return
	}
	page.ID = id
	l.book.Pages = append(l.book.Pages, page)
	l.book.PageByPath[page.Path] = page

	if facts := get(root, "facts"); facts != nil {
		if !declaringKinds[kind] {
			l.findings.Add(diag.Warning, "decl.misplaced", f.Path, p.line(facts), id, "facts belong on world, place, character, event or scene pages, not %s pages", kind)
		}
		p.facts(facts)
	}
	if items := get(root, "items"); items != nil {
		if !declaringKinds[kind] {
			l.findings.Add(diag.Warning, "decl.misplaced", f.Path, p.line(items), id, "items belong on world, place, character, event or scene pages, not %s pages", kind)
		}
		p.items(items)
	}

	switch kind {
	case KindPlace:
		l.book.Places[id] = page
	case KindCharacter:
		c := &Character{Page: page}
		if start := get(root, "start"); start != nil {
			c.Start = p.start(start, id)
		} else {
			l.findings.Add(diag.Warning, "character.no_start", f.Path, 1, id, "character %s has no start: block, so starts knowing and carrying nothing", id)
		}
		l.book.Characters[id] = c
	case KindEvent:
		l.book.Events[id] = p.event(root, id, "")
	case KindScene:
		l.book.Scenes[id] = p.scene(root, page)
	case KindTimeline:
		l.timelines = append(l.timelines, p.timeline(root, page))
	case KindStyle:
		if l.book.Style != nil {
			l.findings.Add(diag.Error, "style.duplicate", f.Path, 1, id, "a book has one style page; %s is already it", l.book.Style.Path)
			return
		}
		l.book.Style = &Style{Page: page, BudgetTokens: p.number(get(root, "packet_budget_tokens"), "packet_budget_tokens"), Budgets: p.budgets(get(root, "budgets"))}
	case KindOutline:
		l.outlines = append(l.outlines, p.outline(root, page))
	}
}

// register records an ID, reporting invalid, reserved and duplicate IDs.
func (l *loader) register(id string, kind Kind, p string, line int) bool {
	switch {
	case !slug.MatchString(id):
		l.findings.Add(diag.Error, "id.invalid", p, line, id, "%s ID %q is not a lowercase slug", kind, id)
		return false
	case id == StartID:
		l.findings.Add(diag.Error, "id.reserved", p, line, id, "%q is reserved (state says \"since start\" for starting state) and cannot be an ID", id)
		return false
	}
	if prev, ok := l.book.IDs[id]; ok {
		l.findings.Add(diag.Error, "id.duplicate", p, line, id, "%s ID %q is already declared as a %s at %s:%d", kind, id, prev.Kind, prev.Path, prev.Line)
		return false
	}
	l.book.IDs[id] = Entity{Kind: kind, Path: p, Line: line}
	return true
}

// duplicateKeys reports every mapping key repeated anywhere in the
// frontmatter, and whether there were any.
func (p fm) duplicateKeys(n *yaml.Node) bool {
	found := false
	if n.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := n.Content[i].Value
			if seen[key] {
				p.l.findings.Add(diag.Error, "frontmatter.duplicate_key", p.path, p.line(n.Content[i]), "", "key %q appears twice in the same mapping", key)
				found = true
			}
			seen[key] = true
		}
	}
	for _, child := range n.Content {
		if p.duplicateKeys(child) {
			found = true
		}
	}
	return found
}

func get(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func isNull(n *yaml.Node) bool {
	return n == nil || (n.Kind == yaml.ScalarNode && n.Tag == "!!null")
}

// text reads a scalar. Null or absent is "".
func (p fm) text(n *yaml.Node, field string) (string, bool) {
	if isNull(n) {
		return "", true
	}
	if n.Kind != yaml.ScalarNode {
		p.schema(n, "%s must be a single value", field)
		return "", false
	}
	return strings.TrimSpace(n.Value), true
}

func (p fm) ref(n *yaml.Node, field string) Ref {
	s, _ := p.text(n, field)
	return Ref{ID: s, Line: p.line(n)}
}

// refs reads one ID or a list of them.
func (p fm) refs(n *yaml.Node, field string) []Ref {
	if isNull(n) {
		return nil
	}
	if n.Kind == yaml.ScalarNode {
		return []Ref{{ID: strings.TrimSpace(n.Value), Line: p.line(n)}}
	}
	if n.Kind != yaml.SequenceNode {
		p.schema(n, "%s must be an ID or a list of IDs", field)
		return nil
	}
	var out []Ref
	for _, item := range n.Content {
		if item.Kind != yaml.ScalarNode {
			p.schema(item, "%s must be an ID or a list of IDs", field)
			continue
		}
		out = append(out, Ref{ID: strings.TrimSpace(item.Value), Line: p.line(item)})
	}
	return out
}

// texts reads one string or a list of them.
func (p fm) texts(n *yaml.Node, field string) []string {
	var out []string
	for _, r := range p.refs(n, field) {
		out = append(out, r.ID)
	}
	return out
}

func (p fm) number(n *yaml.Node, field string) int {
	if isNull(n) {
		return 0
	}
	v, err := strconv.Atoi(strings.TrimSpace(n.Value))
	if n.Kind != yaml.ScalarNode || err != nil || v < 0 {
		p.schema(n, "%s must be a whole number", field)
		return 0
	}
	return v
}

// pairs reads a mapping of scalars to scalars, in order.
func (p fm) pairs(n *yaml.Node, field string) []Pair {
	if isNull(n) {
		return nil
	}
	if n.Kind != yaml.MappingNode {
		p.schema(n, "%s must be a mapping", field)
		return nil
	}
	var out []Pair
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if v.Kind != yaml.ScalarNode {
			p.schema(v, "%s.%s must be a single value", field, k.Value)
			continue
		}
		out = append(out, Pair{Key: strings.TrimSpace(k.Value), Value: strings.TrimSpace(v.Value), Line: p.line(k)})
	}
	return out
}

func (p fm) facts(n *yaml.Node) {
	if n.Kind != yaml.MappingNode {
		p.schema(n, "facts must be a mapping of fact IDs")
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		fact := &Fact{ID: strings.TrimSpace(k.Value), Path: p.path, Line: p.line(k)}
		switch v.Kind {
		case yaml.ScalarNode:
			fact.Says = strings.TrimSpace(v.Value)
		case yaml.MappingNode:
			for j := 0; j+1 < len(v.Content); j += 2 {
				fk, fv := v.Content[j], v.Content[j+1]
				switch fk.Value {
				case "says":
					fact.Says, _ = p.text(fv, "says")
				case "true":
					var b bool
					if fv.Kind != yaml.ScalarNode || fv.Decode(&b) != nil {
						p.schema(fv, "fact %s: true must be true or false", fact.ID)
						continue
					}
					fact.False = !b
				default:
					p.schema(fk, "fact %s: unknown field %q (want says, true)", fact.ID, fk.Value)
				}
			}
		default:
			p.schema(v, "fact %s must be a statement or {says, true}", fact.ID)
			continue
		}
		if fact.Says == "" {
			p.schema(v, "fact %s says nothing", fact.ID)
		}
		if p.l.register(fact.ID, KindFact, p.path, fact.Line) {
			p.l.book.Facts[fact.ID] = fact
		}
	}
}

func (p fm) items(n *yaml.Node) {
	for _, pair := range p.pairs(n, "items") {
		item := &Item{ID: pair.Key, Says: pair.Value, Path: p.path, Line: pair.Line}
		if p.l.register(item.ID, KindItem, p.path, item.Line) {
			p.l.book.Items[item.ID] = item
		}
	}
}

var startFields = map[string]bool{"at": true, "knows": true, "believes": true, "carries": true, "injuries": true, "relationships": true, "wants": true, "feels": true}

func (p fm) start(n *yaml.Node, character string) Start {
	s := Start{Line: p.line(n)}
	if n.Kind != yaml.MappingNode {
		p.schema(n, "start must be a mapping")
		return s
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if !startFields[n.Content[i].Value] {
			p.schema(n.Content[i], "start: unknown field %q", n.Content[i].Value)
		}
	}
	s.At = p.ref(get(n, "at"), "start.at")
	s.Knows = p.refs(get(n, "knows"), "start.knows")
	s.Believes = p.refs(get(n, "believes"), "start.believes")
	s.Carries = p.refs(get(n, "carries"), "start.carries")
	s.Injuries = p.pairs(get(n, "injuries"), "start.injuries")
	s.Relationships = p.pairs(get(n, "relationships"), "start.relationships")
	s.Wants, _ = p.text(get(n, "wants"), "start.wants")
	s.Feels, _ = p.text(get(n, "feels"), "start.feels")
	for _, inj := range s.Injuries {
		if p.l.register(inj.Key, KindInjury, p.path, inj.Line) {
			p.l.book.Injuries[inj.Key] = &Injury{ID: inj.Key, Says: inj.Value, Character: character, Path: p.path, Line: inj.Line}
		}
	}
	return s
}

// eventFields are the fields that make up an event, on an event page or as a
// scene's own event.
var eventFields = []string{"place", "present", "time", "changes"}

func (p fm) scene(root *yaml.Node, page *Page) *Scene {
	s := &Scene{Page: page, Lines: lines(p, root)}
	s.Chapter = p.number(get(root, "chapter"), "chapter")
	s.Seq = p.number(get(root, "seq"), "seq")
	s.POV = p.ref(get(root, "pov"), "pov")
	s.Recalls = p.refs(get(root, "recalls"), "recalls")
	s.Register, _ = p.text(get(root, "register"), "register")
	s.Latitude = p.texts(get(root, "latitude"), "latitude")
	if n := get(root, "length"); !isNull(n) {
		if n.Kind != yaml.MappingNode {
			p.schema(n, "length must be {words, tolerance}")
		} else {
			s.Length = &Length{Words: p.number(get(n, "words"), "length.words"), Tolerance: p.number(get(n, "tolerance"), "length.tolerance")}
			if s.Length.Words == 0 {
				p.schema(n, "length.words must be a positive number")
			}
		}
	}
	if shows := get(root, "shows"); !isNull(shows) {
		s.Shows = p.refs(shows, "shows")
		for _, field := range eventFields {
			if n := get(root, field); n != nil {
				p.l.findings.Add(diag.Error, "scene.shows_and_defines", p.path, p.line(n), page.ID,
					"scene %s shows other events, so it has no %s of its own; put it on the event", page.ID, field)
			}
		}
		return s
	}
	s.Own = p.event(root, page.ID, page.ID)
	p.l.book.Events[page.ID] = s.Own
	return s
}

func lines(p fm, root *yaml.Node) map[string]int {
	out := map[string]int{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		out[root.Content[i].Value] = p.line(root.Content[i])
	}
	return out
}

// event reads an event's fields from an event page, or from a scene that
// defines its own event (scene is then the scene's ID).
func (p fm) event(root *yaml.Node, id, scene string) *Event {
	e := &Event{ID: id, Path: p.path, Scene: scene, Lines: lines(p, root)}
	e.Place = p.ref(get(root, "place"), "place")
	e.Time, _ = p.text(get(root, "time"), "time")
	e.Present = p.refs(get(root, "present"), "present")
	if n := get(root, "changes"); !isNull(n) {
		if n.Kind != yaml.SequenceNode {
			p.schema(n, "changes must be a list")
		} else {
			for _, item := range n.Content {
				if c, ok := p.change(item, id); ok {
					e.Changes = append(e.Changes, c)
				}
			}
		}
	}
	return e
}

func (p fm) shape(n *yaml.Node, event, format string, args ...any) {
	p.l.findings.Add(diag.Error, "change.shape", p.path, p.line(n), event, format, args...)
}

func (p fm) change(n *yaml.Node, event string) (Change, bool) {
	if n.Kind != yaml.MappingNode || len(n.Content) != 2 {
		p.shape(n, event, "each change is one operation, written {op: {fields}}")
		return Change{}, false
	}
	op := Op(n.Content[0].Value)
	spec, ok := opSpecs[op]
	if !ok {
		p.l.findings.Add(diag.Error, "change.unknown_op", p.path, p.line(n.Content[0]), event, "unknown change operation %q", op)
		return Change{}, false
	}
	body := n.Content[1]
	c := Change{Op: op, Line: p.line(n.Content[0])}
	if body.Kind != yaml.MappingNode {
		p.shape(body, event, "%s takes {%s}", op, strings.Join(spec.fields, ", "))
		return Change{}, false
	}
	allowed := map[string]bool{}
	for _, f := range spec.fields {
		allowed[f] = true
	}
	good := true
	seen := map[string]bool{}
	for i := 0; i+1 < len(body.Content); i += 2 {
		key, val := body.Content[i].Value, body.Content[i+1]
		if !allowed[key] {
			p.shape(body.Content[i], event, "%s does not take %q (it takes %s)", op, key, strings.Join(spec.fields, ", "))
			good = false
			continue
		}
		seen[key] = true
		if key == "who" {
			for _, r := range p.refs(val, op.String()+".who") {
				c.Who = append(c.Who, r.ID)
			}
			continue
		}
		v, ok := p.text(val, string(op)+"."+key)
		if !ok {
			good = false
			continue
		}
		switch key {
		case "fact":
			c.Fact = v
		case "item":
			c.Item = v
		case "to":
			c.To = v
		case "with":
			c.With = v
		case "injury":
			c.Injury = v
		case "says":
			c.Says = v
		}
		if v == "" {
			seen[key] = false
		}
	}
	for _, f := range spec.fields {
		if !seen[f] {
			p.shape(body, event, "%s needs %s", op, f)
			good = false
		}
	}
	if len(c.Who) == 0 && seen["who"] {
		p.shape(body, event, "%s needs who", op)
		good = false
	}
	if len(c.Who) > 1 && !spec.multiWho {
		p.shape(body, event, "%s takes one character in who, not a list", op)
		good = false
	}
	if good && op == OpInjured {
		if p.l.register(c.Injury, KindInjury, p.path, c.Line) {
			p.l.book.Injuries[c.Injury] = &Injury{ID: c.Injury, Says: c.Says, Character: c.Who[0], Event: event, Path: p.path, Line: c.Line}
		} else {
			good = false
		}
	}
	return c, good
}

func (o Op) String() string { return string(o) }

func (p fm) outline(root *yaml.Node, page *Page) *Outline {
	o := &Outline{Page: page}
	parts := get(root, "parts")
	chapters := get(root, "chapters")
	switch {
	case !isNull(parts) && !isNull(chapters):
		p.schema(chapters, "an outline has parts or chapters at the top, not both")
	case !isNull(parts):
		if parts.Kind != yaml.SequenceNode {
			p.schema(parts, "parts must be a list")
			return o
		}
		for _, part := range parts.Content {
			title, _ := p.text(get(part, "title"), "part title")
			o.Parts = append(o.Parts, Part{Title: title, Chapters: p.chapters(get(part, "chapters"))})
		}
	case !isNull(chapters):
		o.Parts = []Part{{Chapters: p.chapters(chapters)}}
	default:
		p.schema(root, "the outline lists no parts or chapters")
	}
	return o
}

func (p fm) chapters(n *yaml.Node) []Chapter {
	if isNull(n) || n.Kind != yaml.SequenceNode {
		p.schema(n, "chapters must be a list")
		return nil
	}
	var out []Chapter
	for _, ch := range n.Content {
		title, _ := p.text(get(ch, "title"), "chapter title")
		out = append(out, Chapter{Title: title, Scenes: p.refs(get(ch, "scenes"), "scenes"), Line: p.line(ch)})
	}
	return out
}

// order builds page order from the outline and checks it against the scenes.
func (l *loader) order() {
	b := l.book
	if len(l.outlines) == 0 {
		if len(b.Scenes) > 0 {
			l.findings.Add(diag.Error, "outline.missing", "", 0, "", "there are scenes but no outline page")
		}
		return
	}
	for _, extra := range l.outlines[1:] {
		l.findings.Add(diag.Error, "outline.duplicate", extra.Path, 1, extra.ID, "a book has one outline page; %s is already it", l.outlines[0].Path)
	}
	o := l.outlines[0]
	b.Outline = o
	chapterNo := 0
	for _, part := range o.Parts {
		for _, ch := range part.Chapters {
			chapterNo++
			seq := 0
			for _, r := range ch.Scenes {
				if _, listed := b.Position[r.ID]; listed {
					l.findings.Add(diag.Error, "outline.scene_twice", o.Path, r.Line, r.ID, "scene %s is listed more than once", r.ID)
					continue
				}
				if _, ok := b.Scenes[r.ID]; !ok {
					if k, exists := b.KindOf(r.ID); exists {
						l.findings.Add(diag.Error, "outline.unknown_scene", o.Path, r.Line, r.ID, "outline lists %s, which is a %s, not a scene", r.ID, k)
					} else {
						l.findings.Add(diag.Error, "outline.unknown_scene", o.Path, r.Line, r.ID, "outline lists %s, which is not a scene in canon", r.ID)
					}
					continue
				}
				seq++
				b.Position[r.ID] = Position{Chapter: chapterNo, Seq: seq}
				b.ReadingOrder = append(b.ReadingOrder, r.ID)
			}
		}
	}
	ids := make([]string, 0, len(b.Scenes))
	for id := range b.Scenes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		s := b.Scenes[id]
		pos, listed := b.Position[id]
		if !listed {
			l.findings.Add(diag.Warning, "outline.scene_unlisted", s.Path, 1, id, "scene %s is not in the outline, so it is not part of the book as read (its event still happens if it is on the timeline)", id)
			continue
		}
		if (s.Chapter != 0 && s.Chapter != pos.Chapter) || (s.Seq != 0 && s.Seq != pos.Seq) {
			l.findings.Add(diag.Warning, "scene.position", s.Path, s.Lines["chapter"], id,
				"scene says chapter %d seq %d; the outline puts it at chapter %d seq %d", s.Chapter, s.Seq, pos.Chapter, pos.Seq)
		}
	}
}

// budgets reads the style page's polish budgets: register to tic to a
// non-negative number.
func (p fm) budgets(n *yaml.Node) map[string]map[string]float64 {
	out := map[string]map[string]float64{}
	if isNull(n) {
		return out
	}
	if n.Kind != yaml.MappingNode {
		p.schema(n, "budgets must map registers to tic budgets")
		return out
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		reg, tics := n.Content[i], n.Content[i+1]
		if !Registers[reg.Value] {
			p.schema(reg, "budgets: %q is not a register (workhorse, set_piece, breather)", reg.Value)
			continue
		}
		if tics.Kind != yaml.MappingNode {
			p.schema(tics, "budgets.%s must map tics to numbers", reg.Value)
			continue
		}
		out[reg.Value] = map[string]float64{}
		for j := 0; j+1 < len(tics.Content); j += 2 {
			k, v := tics.Content[j], tics.Content[j+1]
			var f float64
			if _, known := TicNames[k.Value]; !known {
				p.schema(k, "budgets.%s: %q is not a polish tic (%s)", reg.Value, k.Value, ticList())
				continue
			}
			if v.Kind != yaml.ScalarNode || v.Decode(&f) != nil || f < 0 {
				p.schema(v, "budgets.%s.%s must be a number, zero or more", reg.Value, k.Value)
				continue
			}
			out[reg.Value][k.Value] = f
		}
	}
	return out
}

func ticList() string {
	var names []string
	for t := range TicNames {
		names = append(names, t)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func (p fm) timeline(root *yaml.Node, page *Page) *Timeline {
	t := &Timeline{Page: page}
	periods := get(root, "periods")
	events := get(root, "events")
	switch {
	case !isNull(periods) && !isNull(events):
		p.schema(events, "a timeline has periods or events at the top, not both")
	case !isNull(periods):
		if periods.Kind != yaml.SequenceNode {
			p.schema(periods, "periods must be a list")
			return t
		}
		for _, period := range periods.Content {
			title, _ := p.text(get(period, "title"), "period title")
			t.Periods = append(t.Periods, Period{Title: title, Events: p.refs(get(period, "events"), "events")})
		}
	case !isNull(events):
		t.Periods = []Period{{Events: p.refs(events, "events")}}
	default:
		p.schema(root, "the timeline lists no periods or events")
	}
	return t
}

// timeline builds story order from the timeline page and checks it against
// the events.
func (l *loader) timeline() {
	b := l.book
	if len(l.timelines) == 0 {
		if len(b.Events) > 0 {
			l.findings.Add(diag.Error, "timeline.missing", "", 0, "", "there are events but no timeline page")
		}
		return
	}
	for _, extra := range l.timelines[1:] {
		l.findings.Add(diag.Error, "timeline.duplicate", extra.Path, 1, extra.ID, "a book has one timeline page; %s is already it", l.timelines[0].Path)
	}
	t := l.timelines[0]
	b.Timeline = t
	for _, period := range t.Periods {
		for _, r := range period.Events {
			if _, listed := b.Period[r.ID]; listed {
				l.findings.Add(diag.Error, "timeline.event_twice", t.Path, r.Line, r.ID, "event %s is on the timeline more than once", r.ID)
				continue
			}
			if _, ok := b.Events[r.ID]; !ok {
				l.findings.Add(diag.Error, "timeline.not_event", t.Path, r.Line, r.ID, "timeline lists %s, %s", r.ID, b.notEvent(r.ID))
				continue
			}
			b.Period[r.ID] = period.Title
			b.StoryOrder = append(b.StoryOrder, r.ID)
		}
	}
	ids := make([]string, 0, len(b.Events))
	for id := range b.Events {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if _, listed := b.Period[id]; !listed {
			e := b.Events[id]
			l.findings.Add(diag.Warning, "timeline.event_unlisted", e.Path, 1, id, "event %s is not on the timeline, so it does not happen", id)
		}
	}
}

// notEvent explains why an ID is not an event, for findings.
func (b *Book) notEvent(id string) string {
	k, ok := b.KindOf(id)
	switch {
	case !ok:
		return "which is not declared in canon"
	case k == KindScene:
		return "a scene that shows other events, so it is not an event itself"
	default:
		return fmt.Sprintf("which is a %s, not an event", k)
	}
}

// NotEvent explains why an ID is not an event; "" when it is one.
func (b *Book) NotEvent(id string) string {
	if _, ok := b.Events[id]; ok {
		return ""
	}
	return b.notEvent(id)
}

// String describes a position.
func (p Position) String() string { return fmt.Sprintf("chapter %d, scene %d", p.Chapter, p.Seq) }
