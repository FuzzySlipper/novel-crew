// Package canon reads a book's canon: den-wiki-format pages with novel-crew's
// frontmatter, at one revision, into typed records. It reports what it
// cannot parse; meaning (references, order, state) is checked elsewhere.
package canon

// Kind is what an ID names: one of the page types, or a fact, item or injury.
type Kind string

const (
	KindWorld     Kind = "world"
	KindCharacter Kind = "character"
	KindPlace     Kind = "place"
	KindArc       Kind = "arc"
	KindEvent     Kind = "event"
	KindScene     Kind = "scene"
	KindStyle     Kind = "style"
	KindTimeline  Kind = "timeline"
	KindOutline   Kind = "outline"
	KindFact      Kind = "fact"
	KindItem      Kind = "item"
	KindInjury    Kind = "injury"
)

// PageKinds are the canon page types. Pages of other types (den-wiki hubs,
// for example) are left alone.
var PageKinds = map[Kind]bool{
	KindWorld: true, KindCharacter: true, KindPlace: true, KindArc: true,
	KindEvent: true, KindScene: true, KindStyle: true, KindTimeline: true, KindOutline: true,
}

// StartID is reserved: derived state says a value has held "since start" when
// it comes from a character's starting state, so no event may be called
// that.
const StartID = "start"

// Registers a scene may name.
var Registers = map[string]bool{"workhorse": true, "set_piece": true, "breather": true}

// Page is one canon page.
type Page struct {
	Path  string
	Blob  string
	Type  Kind
	ID    string
	Title string
	Body  string
	// BodyLine is the file line the body starts on.
	BodyLine int
}

// Entity is a registered ID: what it names and where it was declared.
type Entity struct {
	Kind Kind
	Path string
	Line int
}

// Fact is a declared fact.
type Fact struct {
	ID    string
	Says  string
	False bool
	Path  string
	Line  int
}

// Item is a declared item.
type Item struct {
	ID   string
	Says string
	Path string
	Line int
}

// Injury is an injury, declared either in a character's starting state or by
// an `injured` change.
type Injury struct {
	ID        string
	Says      string
	Character string
	// Event is the event whose change declared it, or "" for starting state.
	Event string
	Path  string
	Line  int
}

// Pair is one entry of an ordered map, with the line it was on.
type Pair struct {
	Key   string
	Value string
	Line  int
}

// Ref is an ID as written, with its line.
type Ref struct {
	ID   string
	Line int
}

// Start is a character's starting state, as written on the page.
type Start struct {
	At            Ref
	Knows         []Ref
	Believes      []Ref
	Carries       []Ref
	Injuries      []Pair
	Relationships []Pair
	Wants         string
	Feels         string
	Line          int
}

// Character is a character page.
type Character struct {
	*Page
	Start Start
}

// Length is a scene's target length in words.
type Length struct {
	Words     int
	Tolerance int
}

// Op is a change operation.
type Op string

const (
	OpLearns       Op = "learns"
	OpBelieves     Op = "believes"
	OpDoubts       Op = "doubts"
	OpGains        Op = "gains"
	OpLoses        Op = "loses"
	OpGives        Op = "gives"
	OpMoves        Op = "moves"
	OpInjured      Op = "injured"
	OpHeals        Op = "heals"
	OpRelationship Op = "relationship"
	OpWants        Op = "wants"
	OpFeels        Op = "feels"
	OpDies         Op = "dies"
)

// opSpec says which fields an operation takes and whether `who` may be a
// list. Every listed field is required and no other is allowed.
type opSpec struct {
	fields   []string
	multiWho bool
}

var opSpecs = map[Op]opSpec{
	OpLearns:       {fields: []string{"who", "fact"}, multiWho: true},
	OpBelieves:     {fields: []string{"who", "fact"}, multiWho: true},
	OpDoubts:       {fields: []string{"who", "fact"}, multiWho: true},
	OpGains:        {fields: []string{"who", "item"}},
	OpLoses:        {fields: []string{"who", "item"}},
	OpGives:        {fields: []string{"who", "item", "to"}},
	OpMoves:        {fields: []string{"who", "to"}, multiWho: true},
	OpInjured:      {fields: []string{"who", "injury", "says"}},
	OpHeals:        {fields: []string{"who", "injury"}},
	OpRelationship: {fields: []string{"who", "with", "to"}, multiWho: true},
	OpWants:        {fields: []string{"who", "says"}, multiWho: true},
	OpFeels:        {fields: []string{"who", "says"}, multiWho: true},
	OpDies:         {fields: []string{"who"}, multiWho: true},
}

// Change is one entry of a scene's changes. Which fields are set depends on
// Op; To is a character for gives, a place for moves and free text for
// relationship.
type Change struct {
	Op     Op
	Who    []string
	Fact   string
	Item   string
	To     string
	With   string
	Injury string
	Says   string
	Line   int
}

// Event is one continuous stretch of story-time action. It is either a
// scene's own event (Scene is set, and the ID is the scene's) or an event
// page.
type Event struct {
	ID      string
	Path    string
	Scene   string
	Place   Ref
	Time    string
	Present []Ref
	Changes []Change
	// Line of each field, for findings.
	Lines map[string]int
}

// Scene is a scene page.
type Scene struct {
	*Page
	// Chapter and Seq as written on the page (0 when absent). The outline is
	// authoritative; see Book.Position.
	Chapter int
	Seq     int
	POV     Ref
	// Own is the scene's own event, or nil when the scene shows other events.
	Own      *Event
	Shows    []Ref
	Recalls  []Ref
	Register string
	Latitude []string
	Length   *Length
	// Line of each top-level field, for findings.
	Lines map[string]int
}

// EventIDs are the events a scene shows: its own, or those in Shows.
func (s *Scene) EventIDs() []string {
	if s.Own != nil {
		return []string{s.Own.ID}
	}
	ids := make([]string, 0, len(s.Shows))
	for _, r := range s.Shows {
		ids = append(ids, r.ID)
	}
	return ids
}

// Chapter is one outline chapter.
type Chapter struct {
	Title  string
	Scenes []Ref
	Line   int
}

// Part is one outline part.
type Part struct {
	Title    string
	Chapters []Chapter
}

// Period is one titled stretch of the timeline.
type Period struct {
	Title  string
	Events []Ref
}

// Timeline is the timeline page.
type Timeline struct {
	*Page
	Periods []Period
}

// Polish tics a style page can budget. All are per thousand words except
// TicBeat, the share of dialogue paragraphs with an action attached.
const (
	TicFigure    = "figure"            // a simile or metaphor
	TicLanding   = "landing"           // a paragraph ending on an aphorism or a line meant to land
	TicExplained = "explained_emotion" // an emotion explained right after it was shown
	TicTriplet   = "triplet"           // "the X, the Y, and the Z"
	TicHedge     = "hedge"             // "something like…", "the kind of X that…"
	TicBeat      = "dialogue_beat"     // a gesture or action attached to a line of dialogue
)

// TicNames describes each tic for budget findings.
var TicNames = map[string]string{
	TicFigure: "figures of speech", TicLanding: "paragraph endings meant to land", TicExplained: "emotions explained after being shown",
	TicTriplet: "lists of three", TicHedge: "hedged comparisons", TicBeat: "dialogue beats",
}

// Style is the style page.
type Style struct {
	*Page
	// BudgetTokens is packet_budget_tokens: the most tokens a packet may
	// have, or 0 for no limit.
	BudgetTokens int
	// Budgets are the polish budgets by register, then tic.
	Budgets map[string]map[string]float64
}

// Outline is the outline page.
type Outline struct {
	*Page
	Parts []Part
}

// Position is a scene's place in the outline: chapter numbered from 1 across
// the book, seq from 1 within the chapter.
type Position struct {
	Chapter int
	Seq     int
}

// Book is the whole canon at one revision.
type Book struct {
	Rev   string
	Pages []*Page
	// PageByPath indexes canon pages by repository path; Files holds every
	// wiki/ Markdown path in the snapshot, canon or not, for link checks.
	PageByPath map[string]*Page
	Files      map[string]bool
	IDs        map[string]Entity
	Characters map[string]*Character
	Places     map[string]*Page
	Scenes     map[string]*Scene
	// Events holds event pages and scenes' own events, by ID.
	Events   map[string]*Event
	Facts    map[string]*Fact
	Items    map[string]*Item
	Injuries map[string]*Injury
	Outline  *Outline
	Timeline *Timeline
	Style    *Style
	// ReadingOrder is the scenes in outline order. Scenes not in the outline
	// are left out.
	ReadingOrder []string
	Position     map[string]Position
	// StoryOrder is the events in timeline order: story time, the order state
	// is derived in. Events not on the timeline are left out.
	StoryOrder []string
	// Period gives each event on the timeline its period's title.
	Period map[string]string
}

// KindOf returns what an ID names.
func (b *Book) KindOf(id string) (Kind, bool) {
	e, ok := b.IDs[id]
	return e.Kind, ok
}

// Is reports whether id names something of kind k.
func (b *Book) Is(id string, k Kind) bool {
	got, ok := b.KindOf(id)
	return ok && got == k
}
