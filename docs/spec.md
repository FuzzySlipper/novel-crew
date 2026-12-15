# novel-crew: specification

Status: draft, 2026-11-20. Written from Patch's direction in a crew-services
design conversation. Amended 2026-11-26 to fix what code has to decide
before the first milestone: the typed form of `changes`, the split between
story time (the timeline of events) and reading order (the outline), the
split between the compiled packet and the continuity tail, the writer's
output, invention triage, findings, and `run.yml`. `novelist lint`,
`novelist new`, `state`, `compile`, `run`, `write`, `check`, `report`, `notes`,
`questions`, `stop` and `serve` are built.

## What it is

novel-crew builds long genre fiction the way a game is built. The book is
solved completely before any prose is written: universe, characters, plot,
every scene's beats, places and descriptions. The prose writer is then run
through that build like a playtesting agent through a level. Runs are
repeated, especially early, to find where the build is thin. Most runs use
cheap models. A state-of-the-art model writes only the final "gold run", once
the build no longer needs it to improvise.

The target is solid plot-driven genre writing at its best: the register of an
epic fantasy or adventure series, not experimental fiction.

### Principles

1. **Solved before written.** If the writer has to invent something, that is
   a gap in the build, and the fix goes into the build, not the prose.
2. **Expensive models build, cheap models run.** State-of-the-art models
   design and repair the build and do the gold run. Cheap models do the
   calibration runs, the checking and the trimming.
3. **Advisors, not a hub.** No model supervises a swarm. The pipeline is
   ordinary batch work. The expensive planners are woken through crew
   messages only when a run finds something they own.
4. **Prose should mostly just move the story.** Most pages carry the story
   along. Polish is budgeted per scene and enforced (see
   [Controlling polish](#controlling-polish)).
5. **Every run can be reproduced.** A run names the canon revision it was
   built from, and its packets, prompts and model settings are kept.
6. **Story time is the final say.** The timeline of events is the raw
   footage: what happened, in the order it happened. How the prose
   interleaves periods, threads and flashbacks is a separate, presentational
   decision, and can never change what is true in the story.
7. **Agents work, people watch and steer.** Agents run the pipeline and
   repair the build. Everything they do is recorded where a person can see it
   live and afterwards, in plain words, and a person steers with verdicts and
   notes, not by operating the tools.

### Not in scope

Experimental or literary fiction, interactive fiction, publishing and
formatting, and cover art. The web pages (`novelist serve`) show the work and
take a person's judgement; they are not a way to run the pipeline by hand.

## Terms

| Term | Meaning |
| --- | --- |
| **book** | One work: a novella, a novel, or one volume of a series. |
| **canon** | The solved book: every page describing the world, the characters and the scenes. The source of truth. |
| **event** | One continuous stretch of story-time action: where, who, when, and what it changes. |
| **timeline** | Every event in story order. The raw footage, and the final say on what is true when. |
| **scene spec** | One scene's canon page: its place in reading order, the event it shows, its beats. |
| **packet** | Everything a writer needs for one scene, compiled from canon at a pinned revision. The build output. |
| **run** | One pass of the pipeline over some or all scenes, with one model configuration. |
| **invention** | Something the writer had to make up because canon did not say. Each one is a defect in canon. |
| **finding** | A checker's report of prose that breaks canon, the packet or a budget. |
| **gold run** | The final run, by a state-of-the-art writer, whose prose is the book. |

## Canon

### Where it lives

Canon is Markdown with frontmatter in a git repository, following den-wiki's
content contract: one concept per page, `wiki/` pages edited in place, git
holding each page's versions and `trails/` holding the reasons. Being a
den-wiki-format repository means den-wiki's tooling can serve it, lint it and
search it.

**Each book has its own canon repository, in den-wiki's format** (Patch,
2026-11-26). The shared research wiki's librarian is allowed to merge, rename
and delete pages and to promote what it curates. That is right for research
and wrong for canon, where a merge silently changes the book, and fictional
facts would turn up in research searches. A repository per book keeps
den-wiki's format and tools but has its own writers and no librarian. Like
runs, it lives outside this repository; `books.yml` names it.

`novelist new BOOK --canon DIR --store DIR [--title TITLE]` makes a book. It
lays out den-wiki's content template (an embedded copy, which a test keeps
identical to den-wiki's) with novel-crew's taxonomy, canon rules for the
`wiki/` zone, a canon page template, and starter outline, timeline and style
pages (the style page with placeholder budgets). It records the start in a
trail, commits it all with `(trail:<book>-canon-start)` as den-wiki's commit
convention asks, makes the store, and adds the book to `books.yml`, keeping
the rest of that file. Both directories must be missing or empty. The new
canon passes `novelist lint` and `den-wiki lint` as it stands.

The rejected alternative was a namespace inside den-wiki
(`wiki/novel-<book>/…`) excluded from librarian curation: simpler to start,
but it needed a den-wiki change and kept fiction beside research.

A packet pins the canon repository's commit, so a run can always
be traced to the exact canon it was built from.

### Page types

| Type | Holds |
| --- | --- |
| `world` | Places, history, cultures, magic or technology systems, and the rules that constrain plot. |
| `character` | Who someone is: background, wants, fears, voice, speech habits, physical description, relationships. Their **starting** state only (see below). |
| `place` | One location as it appears on the page: layout, light, sound and smell, what a viewpoint character notices first. |
| `arc` | One plot line or character arc across scenes: its purpose, its turns, and the scenes that carry each turn. |
| `event` | Something that happens in story time that no scene defines as its own: an offstage event, or one several scenes show (see [Events](#events)). |
| `scene` | One scene spec (see [Scene spec](#scene-spec)). |
| `style` | The book's voice: point of view and tense, register definitions and budgets, the list of tics to avoid, and example passages. |
| `timeline` | Story time: every event in the order it happens, grouped into periods. The final say on order (see [The timeline](#the-timeline)). |
| `outline` | Reading order: parts, then chapters, then scenes. Presentation only (see [The outline](#the-outline)). |

### IDs and references

Every canon page carries den-wiki's required frontmatter (`type`, `title`,
`tags`, `curation`, `updated`), with `type` one of the page types above,
listed in the book's `taxonomy.yml`. novel-crew adds its own keys beside
them, which den-wiki allows.

Every canon page also has an `id`: a lowercase slug, unique within the book,
that stays the same when the file is renamed or moved. Facts, items and
injuries (see [State](#state)) take IDs from the same space, and `start` is
reserved. No ID is ever reused, even after what it named is cut. Frontmatter
refers to pages, facts and items by ID, never by path, so a reference
survives a rename; wherever this spec says a field holds a page, it holds
that page's `id`. The body of a page links with ordinary Markdown inline
links, as den-wiki requires.

### Story time and reading order

A book has two orders, and they are kept apart.

- **Story time** is the timeline: every event in the order it happens in the
  book's world. It is the raw footage, and the final say. Everything
  structural is derived over it and nothing else: what characters know,
  believe, carry, want and feel, where they are, their injuries,
  relationships and deaths. Each period on it resolves by the same rules as
  the rest, so a story told across several eras is one coherent history.
- **Reading order** is the outline: the order the reader meets scenes, and
  the order a run writes them in. It is presentation. Interleaving periods,
  opening on a flashback or cutting between threads are decisions about
  reading order, and reordering the outline never changes what is true at
  any point in the story.

The two meet only in the packet. A scene's packet carries state as of its
event on the timeline, and the continuity tail from the scene before it in
reading order.

### Events

An event is one continuous stretch of story-time action: where it happens,
who is there, when, and what it changes. Most scenes show exactly one event,
their own: a scene without `shows` defines an event with the scene's own ID,
from the scene's `place`, `present`, `time` and `changes`.

An `event` page declares an event no scene owns, with the same four fields
(and `facts` and `items`, like a scene). It is for:

- an **offstage** event, which happens but is never shown, such as a fire
  between chapters. Its changes take effect at its place on the timeline like
  any other's;
- an event **shown more than once**, or by a scene that shows several.

A scene with `shows: [EVENT, …]` dramatises those events instead of defining
its own, so it has no `place`, `present`, `time` or `changes` of its own. Two
scenes may show the same event, for example one confrontation seen again
later from a second point of view; its changes apply once, on the timeline.
A scene that shows several events is a montage. `shows` may name an event
page or a scene that defines its own event.

### The timeline

A book has exactly one `timeline` page. Its frontmatter lists every event in
story order, grouped into periods:

```yaml
periods:
  - title: Nine years before
    events: [s04]
  - title: The audit
    events: [s01, s02, bond-store-fire, s03, s05]
```

A book with one period may list `events:` at the top instead. Entries are
events: `event` pages, and scenes that define their own event. Each event
appears once. An event not on the timeline does not happen: lint warns, and
it changes nothing. Cutting a scene from the outline does not remove its
event, which still happens, offstage; to remove it from the story, take it
off the timeline.

Story time is a total order. Parallel threads are interleaved on the timeline
once, by the author, and the interleaving matters only where a character
crosses between threads.

### Flashbacks and recall

A flashback is a scene whose event sits earlier on the timeline than its
neighbours in reading order. It needs no special field: its packet carries
state as of its own event, so a character in a flashback knows only what
they knew then.

A memory inside a scene set in its own present is a `recalls: [EVENT, …]` on
that scene. The scene stays at its own point in story time, and the recalled
event is material its point-of-view character draws on. Lint checks that
each recalled event comes before the scene on the timeline, and that the
point-of-view character was present at it or, by the end of the scene's own
events, knows a fact that the recalled event's changes taught someone. A
character recalls only what they saw or were told.

### Reader knowledge (planned)

Reading order has its own knowledge: what the reader has been shown so far.
A scene's `reveals: [FACT, …]` will record when the reader learns a fact, so
a packet can tell the writer what must not slip yet, and the gap between
what characters know and what the reader knows (dramatic irony, a mystery's
withheld answer) is explicit and checkable. It is not part of the first
milestone.

### The outline

A book has exactly one `outline` page. Its frontmatter lists parts, each with
chapters, each with its scenes in reading order:

```yaml
parts:
  - title: Part One
    chapters:
      - title: Landfall
        scenes: [s01, s02]
      - title: The Strongroom
        scenes: [s03, s04, s05, s06]
```

A book without parts lists `chapters:` at the top instead. Chapters are
numbered from 1 across the whole book, and scenes from 1 within their
chapter. A scene page not in the outline is not part of the book as read:
lint warns, and no packet is built for it. Its event, if it defines one,
still happens on the timeline.

### Scene spec

Each `scene` page's frontmatter carries:

| Field | Meaning |
| --- | --- |
| `id` | Stable scene ID. Never reused, even when the scene is cut. Also the ID of the scene's own event. |
| `chapter`, `seq` | Position in reading order, as given by the `outline` page. |
| `pov` | The viewpoint character. Must be present at the scene's event, or at one of the events it shows. |
| `place`, `time` | Of the scene's own event: the `place` page, and in-story time as free text (not checked by code yet). |
| `present` | Of the scene's own event: the characters present. |
| `changes` | Of the scene's own event: the state changes it causes, in the typed form in [Changes](#changes). |
| `shows` | Instead of the four fields above: the events this scene dramatises (see [Events](#events)). |
| `recalls` | Earlier events the point-of-view character remembers in this scene (see [Flashbacks and recall](#flashbacks-and-recall)). |
| `register` | `workhorse`, `set_piece` or `breather` (see [Controlling polish](#controlling-polish)). |
| `latitude` | What the writer may vary freely, as a list of clauses, for example `["dialogue wording", "order of beats 2 and 3"]`. Everything else is fixed. A single string is one clause. |
| `length` | Target words, with a tolerance in words: `{words: 2500, tolerance: 400}`. |
| `facts`, `items` | Facts and items this scene introduces (see [State](#state)). |

The body holds the beats in order, the description each beat needs, the
lines of dialogue that are fixed, and notes on subtext.

### State

**Character state is derived, never maintained by hand.** A character's state
at an event is their starting state plus the `changes` of every event before
it on the [timeline](#the-timeline), applied in that order. A scene's state is
the state at the start of the earliest event it shows. That covers what they
know, believe, carry, want and feel, where they are, and their injuries and
relationships. "What does Mara know at scene 31, and since when?" is a query,
not a page someone keeps up to date: the derivation keeps, for every value,
the event that set it. The compiler refuses a canon where an event's
`changes` contradict that derived state.

For code to derive state and find contradictions, `changes` and starting
state are data with a fixed vocabulary, not prose.

#### Facts and items

A fact or an item is declared once, in the frontmatter of the page it belongs
to (a `world`, `place`, `character`, `event` or `scene` page), under `facts:`
or `items:`, keyed by its ID. A fact first revealed in a scene is declared on
that scene's page.

```yaml
facts:
  ledger-forged: "The harbour ledger Tobin keeps is a forgery."
  mara-informer:
    says: "Mara informs for the customs house."
    true: false     # a rumour or a lie: it can be believed, never learned
items:
  brass-key: "The key to the customs-house strongroom."
```

A fact is true unless it says `true: false`.

#### Starting state

A `character` page's `start:` holds their state at the start of the
timeline, before any event:

```yaml
start:
  at: harbour-gate                  # a place
  knows: [ledger-forged]            # true facts
  believes: []                      # facts held true, true or not
  carries: [brass-key]
  injuries: {}                      # injury ID: description
  relationships: {tobin: trusts}    # character: short free text
  wants: "To get off the island before winter."
  feels: "Tired and wary."
```

Relationship values, `wants` and `feels` are free text. Code compares them
only as strings, to report when they changed. Between events a character is
wherever they last were: canon need not say where they spent the years
between two periods, and the next event they are present at sets their
place. When a book reaches back years, the starting state is the earliest one,
and events (offstage ones if need be) carry each character into the main
story: in the fixture, Mara starts as a girl at the reef light, and an
offstage event, being sent to Kell, gives her the wants she opens the book
with.

#### Changes

An event's `changes` (a scene's own, or an `event` page's) is a list of
operations. `who` is one character or a list of them.

| Operation | Form | Effect |
| --- | --- | --- |
| `learns` | `{who, fact}` | Adds a true fact to what they know. |
| `believes` | `{who, fact}` | Adds a fact, true or false, to what they believe. |
| `doubts` | `{who, fact}` | Removes a fact from what they believe. |
| `gains` | `{who, item}` | They now carry an item nobody carried. |
| `loses` | `{who, item}` | They no longer carry it; nobody does. |
| `gives` | `{who, item, to}` | The item passes from one character to another. |
| `moves` | `{who, to}` | They end the event at another place. |
| `injured` | `{who, injury, says}` | Adds a new injury, with its own ID and a description. |
| `heals` | `{who, injury}` | Removes an injury. |
| `relationship` | `{who, with, to}` | Sets how they stand towards another character. |
| `wants`, `feels` | `{who, says}` | Replaces what they want or feel. |
| `dies` | `{who}` | They take no part in any later event on the timeline. |

```yaml
changes:
  - learns: {who: [mara, tobin], fact: ledger-forged}
  - gives: {who: tobin, item: brass-key, to: mara}
  - relationship: {who: mara, with: tobin, to: distrusts}
  - moves: {who: tobin, to: customs-house}
```

Presence sets place: everyone in an event's `present` is at its `place` for
the event, and stays there afterwards unless a `moves` says otherwise.

#### Contradictions

These are lint errors, and the compiler refuses a canon that has any:

- a reference to an unknown ID, or an ID declared twice;
- `learns` with a fact marked `true: false`;
- `doubts` with a fact the character does not believe;
- `loses` or `gives` with an item the character does not carry, or `gains`
  with an item someone else carries;
- `heals` with an injury the character does not have;
- any change to a character, or their presence at an event, after they die
  on the timeline;
- a `pov` not present at the scene's event, or at any event it shows;
- a timeline entry that is not an event, or an event on the timeline twice;
- a scene with `shows` that also has `place`, `present`, `time` or
  `changes`;
- a recalled event that is not before the scene on the timeline, or that its
  point-of-view character neither saw nor heard of.

`learns` with a fact the character already knows is a warning. Like
den-wiki's, each lint finding has a stable code, and codes are never reused
(see [novelist lint](#novelist-lint)).

## The packet

`novelist compile` builds one packet per scene in the outline from a pinned
canon commit, into the book store's packet cache at
`<store>/packets/<canon-commit>/<format>/<scene>.md`. It refuses a canon with
lint errors, and it never reads the working tree. A compiled packet is
deterministic: the same canon commit and compiler version produce
byte-identical packets. The compiler version is the packet format version, a
number in the code raised whenever compile's output could change for the same
canon. Two things hold it to that: golden packets for the fixture show every
change in output for review, and the cache refuses to replace a cached packet
with different bytes, so a compiler change without a bump fails the first
time an old commit is recompiled.

A packet is a YAML header for tools, then the body the writer reads. The
body holds:

1. **The scene**: its place in reading order, point of view, register,
   length and latitude; its own event (place, story time, who is present, and
   each change rendered as a sentence that must happen on the page) or, for a
   scene with `shows`, each event it shows with that event's own beats; the
   scene's beats; and each recalled event with its beats.
2. **The characters present**, at the start of the scene: each one's
   description (their page's text before its first section), their derived
   state now (where they last were, what they know, believe and carry, their
   injuries, how they stand towards the others present, what they want and
   feel), not its history, and their page's `## Voice` section.
3. **The places** of the events the scene shows, and the `world` pages the
   scene's beats link to.
4. **The style**: the `style` page's opening, and its section for this
   scene's register (`## Workhorse`, `## Set piece` or `## Breather`), with
   its examples.

The writer's instructions, including how to declare inventions, are not in
the packet: they are the run's versioned writer prompt, attached at write
time with the continuity tail, so a packet depends only on canon.

The header records the canon commit, the format, the events the scene shows,
the earlier events the characters' state was derived from (`state_from`),
the body's size and budget, and the inputs: each canon page the packet drew
from, with its git blob hash. That includes the pages declaring every fact
and item mentioned, the pages of the `state_from` events, the outline and the
timeline. A regression run recompiles and re-runs exactly the scenes whose
inputs changed.

A packet has a size budget, set on the `style` page as
`packet_budget_tokens`, so a cheap writer reads a tight brief rather than the
wiki. Tokens are estimated by a fixed rule in code, a token per four
characters of the body, so the check is deterministic. Compile fails a scene
whose packet is over budget, caches nothing for it, and reports its largest
parts.

### The continuity tail

For continuity of voice, the writer also gets the end of the previous scene
in reading order from the same run: the last whole paragraphs that fit in the
run's `tail_words` (300 to 500), and at least one paragraph. It is the only
input not taken from canon, so it is not part of the compiled packet and does
not affect its determinism. It is appended when the scene is written, under a
heading that names the run and scene it came from. The first scene in reading
order has none.

A run stores each packet as the writer received it, tail included, in
`packets/<scene>.md`, so a finding can always be checked against exactly
what the writer was given.

## Writing

A writer receives one packet and returns:

- the scene's prose;
- an **invention ledger**: every name, object, place detail, motive, event or
  fact it had to make up because the packet did not give it, each with the
  passage it appears in and why it was needed.

Inventions are not failures of the writer. They are the main output of a
calibration run: each one becomes a canon fix, or is recorded as falling
within the scene's `latitude` (see [Triage](#triage)). A build is ready for
the gold run when cheap runs stop producing inventions outside latitude.

Scenes are written in reading order within a run, because each packet carries
the end of the previous scene the reader saw. Separate books or separate runs
can go in parallel.

### Writer output

The writer's system prompt is the run's versioned writer prompt
(`prompts/writer/v1.md`, `v2.md` and so on, embedded in `novelist`; the run
configuration names one), and its message is the
packet body followed by the continuity tail. It answers in exactly this
shape:

```
<prose>
The scene's prose, as plain paragraphs, with no title or headings.
</prose>
<inventions>
[
  {"what": "The harbourmaster is called Osk.", "kind": "name",
   "passage": "\"Through you go,\" said Osk", "why": "The packet does not name the harbourmaster.",
   "page": "harbour-gate"}
]
</inventions>
```

The ledger is a JSON array. Passages quote prose full of dialogue, and models
escape quotes in JSON far more reliably than they quote YAML by hand: in the
first smoke run every hand-quoted YAML ledger broke on a line of dialogue.
`kind` is one of `name`, `object`, `place_detail`, `motive`, `event`, `fact`
or `other`. `passage` is quoted from the prose. `page` is optional: the canon
page the writer thinks should hold the answer. A scene with no inventions
gives `[]`. Wording (sentences, dialogue lines, small actions within a beat)
is the writer's own and is not an invention; anything new about the story's
world is, even inside the latitude.

Code checks the answer. It must have both parts and nothing but whitespace
outside them, the prose must be non-empty with no heading, and every ledger
entry must have `what`, a known `kind`, `passage` and `why`. If it fails, the
writer is asked once more, with the problems listed; a second failure fails
the scene, and because the next scene needs this one's tail, the run stops
there. `novelist write BOOK RUN` resumes it. Every raw answer is kept in
`attempts/<scene>-<n>.txt`. An entry whose `passage` is not in the prose
(ignoring differences of whitespace, and quote marks at the passage's ends)
is kept, marked `unanchored`, and counted in the report. Code numbers the
entries (`inv-1`, `inv-2`, …) in `inventions/<scene>.yml`, so triage and
reports can name them.

## Checking

Checkers are the test suite. Each one is narrow: one question, a cheap model
or code, one scene's prose against the packet its writer was given (as the
run stored it, without the continuity tail), and findings with evidence.
`novelist check` runs them over a run's written scenes, four calls at a time,
and `novelist run` runs them after writing. `length` and the countable half
of `polish` are code; `spec`, `continuity` and the figurative half of
`polish` need a role in `run.yml`. The first milestone builds `spec`,
`continuity`, `polish` and `length`.

| Checker | Asks |
| --- | --- |
| `spec` | Does each beat happen, in order, and nothing outside the beats and latitude? |
| `continuity` | Do people, objects, injuries, places and time agree with the derived state? |
| `knowledge` | Does anyone act on something they do not know yet, or forget something they do? |
| `voice` | Do characters speak in their own voice, and does the narration hold the book's point of view and tense? |
| `polish` | Is the prose within its register's budget? (next section) |
| `length` | Is it within the target's tolerance? |

Checkers that need the whole book run per run instead: timeline across scenes,
arcs carried through, and repetition (the same phrases or descriptions coming
back too often).

A finding is a structured record: the checker, the scene, the quoted
passage, what canon or the budget says, and a severity. A run's report counts
findings by checker and scene and compares them with earlier runs.

```yaml
- id: spec-3                  # assigned by code: checker and number
  checker: spec
  prompt: check/spec/v1       # absent for checkers that are only code
  severity: error             # error, warning or note
  passage: "Tobin pocketed the key"     # from the prose; empty for a whole-scene finding
  rule: "Beat 3: Tobin gives Mara the brass key."   # what canon, the packet or the budget says
  page: s07                   # the canon page the rule comes from, for routing
  detail: "He keeps it; the handover never happens."
```

`error` means the prose breaks canon or the packet, `warning` means it is
over a budget or likely wrong, and `note` is for the reader of the report.

A model checker's system prompt is its versioned prompt
(`prompts/check/<name>/v1.md`); its message is the packet inside
`<packet>…</packet>` and the prose inside `<prose>…</prose>`. It answers with
a JSON array inside `<findings>…</findings>` and nothing else, each object
having `severity`, `passage`, `rule`, and optionally `page` (default: the
scene) and `detail`. Code fills in `id`, `checker` and `prompt`. Checkers are
held to the writer's rule: an answer that does not parse is asked for once
more, then the checker fails for that scene, and the others carry on. A
finding whose `passage` is not in the prose is kept with `dropped: true` and
counted against its checker in the report, as a measure of the checker, not
the prose.

All of a scene's findings are in `findings/<scene>.yml`. Running a checker
again replaces that checker's findings and keeps the rest; a checker that
fails leaves its earlier findings in place.

A run made without a checker can gain it later: `novelist check --roles FILE`
adds checker roles (`checkers: {spec: {runner, model, settings, prompt}}`) to
`run.yml`, recording their prompts' hashes. A role a run already has never
changes; a different one needs a new run.

## Controlling polish

Models tend to polish every paragraph. Even when they are told to leave
things unresolved, they still give each paragraph its own flourish, which is
tiring to read. novel-crew controls this at three points.

### Registers in the spec

Every scene has a register, defined on the `style` page with a budget and
examples:

- **workhorse** (most scenes): moves people and information along. Plain
  sentences, few figures of speech, no closing lines that try to land.
- **set_piece**: battles, reveals, deaths. The prose may rise here.
- **breather**: character time, looser and warmer.

The examples are written for the book or taken from the public domain. They
are never long passages from in-copyright novels.

### Detection

The `polish` checker marks sentences for the known tics, and counts them
against the scene's register budget:

| Tic | Marks | Marked by |
| --- | --- | --- |
| `figure` | a simile or metaphor | model |
| `landing` | a paragraph's last sentence that is an aphorism or a line meant to land | model |
| `explained_emotion` | an emotion explained right after it has been shown | model |
| `triplet` | "the X, the Y, and the Z", with the same determiner three times | code |
| `hedge` | "something like…", "the kind of…", "a sort of…" | code |
| `dialogue_beat` | a gesture or action attached to a line of dialogue, beyond a speech tag | code |

Counting is done by code where it can be and by a cheap model where it
cannot (whether a phrase is figurative). Without a polish role, only code's
tics are counted. The model answers with a JSON array of `{tic, passage}`
inside `<marks>…</marks>`; marks whose passage is not in the prose are
dropped and counted.

Budgets are on the `style` page, per register and tic. Every tic is a rate
per thousand words except `dialogue_beat`, which is the share of dialogue
paragraphs with an action attached:

```yaml
budgets:
  workhorse: {figure: 2, landing: 0.5, explained_emotion: 0, triplet: 0.5, hedge: 0.5, dialogue_beat: 0.5}
  set_piece: {figure: 5, landing: 1.5, explained_emotion: 0.5, triplet: 1, hedge: 0.5, dialogue_beat: 0.6}
```

When a tic's rate is over budget, every sentence marked for it becomes a
`warning` finding against the `style` page, for the trimmer to work on. Each
scene's counts, rates, budget and marks are kept in `polish/<scene>.yml`
whether or not anything is over, because they are the calibration data. The
same counts, run over a published genre novel Patch chooses as a reference,
give the target numbers for calibration. Only the numbers are kept, never
the text.

### Trimming

The trimmer is not a stylist with a persona. Told "write like a minimalist",
a model swaps one mannerism for another. The trimmer gets the scene and the
detector's marked sentences, and rewrites only those, plainer, leaving
everything else as it was. Its output is checked again by the `polish`,
`spec` and `continuity` checkers, so trimming cannot drop a beat.

## Runs and calibration

A run is a configuration plus its results:

```
<store>/runs/<run-id>/
  run.yml            canon commit, compiler version, models and settings per role, scenes
  packets/<scene>.md the writer's message: packet body and continuity tail, exactly as sent
  attempts/<scene>-<n>.txt  every raw writer answer
  prose/<scene>.md
  inventions/<scene>.yml
  triage/<scene>.yml
  findings/<scene>.yml
  polish/<scene>.yml polish counts, rates, budget and marks
  triage/<scene>.yml written by people or seats, not by novelist
  trimmed/<scene>.md
  live/<scene>.txt   the answer so far while a scene is being written
  stop               present when someone asked the run to stop
  usage.jsonl        one line per model call: role, scene, attempt, runner, model, tokens in and out, cost, duration
  report.md          counts by checker and scene, compared with earlier runs; token cost per role
```

Runs are kept in the book's own store, beside its packet cache, not in this
repository. The store also holds the book's activity log
(`activity.jsonl`), notes for agents (`notes/`) and lint results per canon
commit (`lint/`); see [novelist serve](#novelist-serve).

### run.yml

```yaml
id: 20261126-1              # assigned by novelist: the date, then the next free number
book: lantern-road
canon: {commit: 3f2a9c1…}
compiler: 1                 # packet format version
scenes: [s01, s02, s03]     # in reading order
tail_words: 400             # default 400
created: "2026-11-26T12:00:00Z"
roles:
  writer: {runner: claude, model: haiku, settings: {effort: low}, prompt: writer/v1, prompt_sha256: …}
  checkers:
    spec:       {runner: codex, model: …, settings: {…}, prompt: check/spec/v1}
    continuity: {runner: codex, model: …, settings: {…}, prompt: check/continuity/v1}
    polish:     {runner: codex, model: …, settings: {…}, prompt: check/polish/v1}
  trimmer: {runner: …, model: …, settings: {…}, prompt: trim/v1}
```

`novelist run --config` takes the same file without `id`, `compiler`,
`created` and `prompt_sha256`, which novelist fills in; with `book` optional;
with `canon.commit` optional, defaulting to the canon repository's `HEAD`; and
with `scenes` as IDs or ranges (`scenes: s01..s06`), defaulting to the whole
outline. A run records the resolved commit, never a branch name, and the
SHA-256 of each prompt it uses: `write` refuses a prompt that has changed
since, because prompts are never edited once used. Unknown fields are
errors.

The continuity tail comes from the previous scene in reading order, cut from
this run's prose. When that scene is not part of the run, the scene has no
tail and its message says so; when it is part of the run but not written
yet, the scene waits.

Each model call appends a line to `usage.jsonl`: time, role, scene, attempt,
runner, model, input tokens (all of them, cached or not), output tokens,
cache read and cache write tokens, cost in US dollars where known, duration,
and whether it succeeded.

### Triage

Each invention gets a verdict in `triage/<scene>.yml`, keyed by its entry:

```yaml
inv-3:
  verdict: latitude
  latitude: "dialogue wording"     # the clause of the scene's latitude it falls under
  by: patch
inv-4:
  verdict: canon_fix
  commit: 8be01d2…                 # the canon commit that now says it
  by: novel-lantern-road.planner
  proposed_by: check/triage/v1     # when a cheap model proposed the verdict
```

| Verdict | Means | Code checks |
| --- | --- | --- |
| `canon_fix` | Canon now says it. | The commit exists and descends from the run's canon commit. |
| `latitude` | It falls within the scene's `latitude`. | The quoted clause is in the scene's `latitude` field. If no clause covers it, it is not latitude: widen `latitude` in canon (a canon fix) or fix canon. |
| `packet` | Canon said it, but the compiled packet left it out: a compiler defect. | None. |
| `prompt` | The packet said it and the writer missed it, or invented without need: a writer prompt defect. | None. |

A cheap model may propose verdicts; a person or a seat confirms them, and
`by` records who. **Inventions outside latitude**, the measure that decides
when a build is ready, is every entry whose verdict is not `latitude`, with
untriaged entries counted beside them.

`novelist report` checks triage as it counts: unknown inventions or
verdicts, a `latitude` verdict whose quoted clause is not one of the scene's
latitude clauses, a `canon_fix` without a commit, or with one that does not
exist or does not come after the run's canon commit (asked of the canon's
git history), and a verdict with no `by`. These are listed as triage
problems in the report.

### Reports and comparisons

`novelist report BOOK RUN [--against RUN]...` counts a run and writes
`report.md` into it: per scene, words against the target, inventions,
unanchored inventions, untriaged inventions, canon gaps (`canon_fix` and
`packet` verdicts), writer misses (`prompt` verdicts), and outside latitude
(their sum), plus findings by checker (errors, warnings, notes, dropped);
polish rates per scene with the ones over budget marked; triage problems; and
calls, tokens and cost by role, from `usage.jsonl`. One `--against` adds a
table of each scene's counts in the other run beside this one's (with a Total
row); repeating `--against` compares all N runs with one table per measure and
a column per run, noting when the runs used different canon commits.

The same comparison makes an informal bake-off: runs over the same canon
commit and scenes with different writers (say `claude` with `haiku` and
`sonnet`, `codex` with its newest model) show their default styles side by
side, in words, inventions, findings and polish rates. It is not a
leaderboard, but it shows quickly how differently models write the same
scene.

How a book moves through calibration:

1. **Spec hardening.** Several cheap runs over the same scenes. Inventions are
   folded into canon, and checker findings are traced to canon or to the
   writer prompt. Repeat until inventions outside latitude stop appearing.
   Misses that canon cannot fix, where the writer went against its packet,
   become a new writer prompt version. writer/v2 came from Builder's first
   two runs: it tells the writer to keep earlier events it cannot see
   general, to add no events the beats do not call for, not to list packet
   facts as inventions, and to open its answer with `<prose>`, which haiku
   left out in 8 of 20 scenes. writer/v3 came from the third run, where
   haiku listed more packet facts as inventions and one scene listed none of
   the many it made: it has the writer make the list in two passes (find
   everything in its prose, then drop what the packet gives), names the past
   events it kept getting wrong, and keeps it from working out numbers the
   packet does not give.
2. **Early state-of-the-art sample.** A few chapters by the gold-run model,
   early. A stronger model reads the same spec differently: it fills gaps
   more confidently and so invents more quietly. Calibrating only on cheap
   models would tune the build for the wrong writer.
3. **Polish calibration.** Set the register budgets so that the cheap
   writer, after trimming, matches the reference numbers. Then check the
   state-of-the-art sample against the same budgets.
4. **Regression runs.** A canon change recompiles every packet whose recorded
   inputs changed, and only those scenes are re-run and compared.
5. **Gold run.** The state-of-the-art writer, with full checking and trimming.
   Its findings are fixed scene by scene; its prose is the book.

Every run reports its token cost by role, because prose output from the best
models is the largest cost at several hundred thousand words.

## Crew integration

novel-crew uses the crew fabric as an ordinary client. It never needs a
change to crew-services, and no novel concept enters the fabric.

- **Producer.** The pipeline sends messages as the producer `system/novel-crew`,
  over the fabric's HTTP API, the same way crew-board does.
- **Seats** per book, held by whatever session suits the job:
  - `novel-<book>.planner`: owns plot, arcs and scene specs. The expensive model.
  - `novel-<book>.world`: owns `world` and `place` pages.
  - `novel-<book>.cast`: owns `character` pages and voice.
  - `novel-<book>.editor`: owns the `style` page and accepts gold-run scenes.

  A seat outlives any one session, so the model or harness behind it can
  change without the pipeline noticing.
- **Routing.** At the end of a run, inventions and findings are grouped by the
  canon page they point at, and each group goes to that page's owning seat as
  one message per run, never one per finding. Routine reports use `no_wake`;
  only a gap that blocks the next run uses `next_turn`.
- **Board.** Each book has a crew-board board. Calibration reports and canon
  arguments are threads there; settled decisions are `decision` posts that
  name the canon commit, and the canon commit names the post.

Each seat's session follows a guide kept with the prompts and printed by
`novelist guide ROLE`; like a prompt, a guide is versioned and not edited
once used. `prompts/planner/v1.md` is the planner's: how to start a session
(set `NOVELIST_ACTOR`, read `novelist questions` and its involvement level,
open notes and lint), the order of work from the interview's answers to
compiled briefs (premise, style, world, cast, places, arcs, timeline and
scenes, outline), when to ask, committing with trails and using each answer
and note, and what a planner never does. The other seats get guides when
they are needed; until then the planner holds their pages too.

Who decides what: the planner seat may change plot and scenes, the editor
seat may change style and budgets, and Patch decides anything that changes
the book's premise, ending or main characters' fates. Seats propose those as
decisions on the board.

## Command surface

One Go command, `novelist`:

```
novelist new     BOOK --canon DIR --store DIR [--title TITLE] [--interview]   make a book: canon repository, store, config entry
novelist serve   [--listen ADDR | --host HOST --port PORT] [--base-path PATH]   web pages and JSON API that show the pipeline at work
novelist compile BOOK [--canon REV] [--scenes RANGE]   build packets
novelist write   BOOK RUN [--scenes RANGE]            run the writer: write what is not written yet
novelist check   BOOK RUN [--checkers LIST] [--scenes RANGE] [--roles FILE]   run checkers
novelist check-draft [--prose FILE] [--inventions FILE] [--target N] [--tolerance N]   check a workspace writer's draft locally
novelist trim    BOOK RUN [--scenes RANGE]            trim marked sentences, re-check
novelist run     BOOK --config FILE [--scenes RANGE]  make a run: compile, write, check, trim in order
novelist report  BOOK RUN [--against RUN]...          counts, inventions, cost, comparison
novelist council BOOK --config FILE [--scene SCENE] [--runs LIST] [--pages LIST] [--files LIST] [--topic TEXT] [--rounds N]   multi-round editorial council with shepherd decision
novelist state   BOOK CHARACTER --at SCENE|EVENT       derived character state
novelist route   BOOK RUN                             send findings to owning seats
novelist notes   BOOK [take|close NOTE …]              read and answer notes left on the pages
novelist stop    BOOK RUN                             ask a run to stop before its next model call
novelist guide   ROLE                                 the guide an agent session in that role follows
novelist questions BOOK [ask|wait|use|interview …]     ask a person questions and read the answers
novelist lint    BOOK                                  canon checks: references, order, changes against derived state
```

`BOOK` names a book in novelist's configuration, which gives its canon
repository and its store. `RUN` is a run ID within that book's store. `RANGE` is a
comma-separated list of scene IDs and inclusive ranges in reading order
(`s01,s03..s07`). `state --at` takes a scene or an event and gives the
state at its start (for a scene, the start of the earliest event it shows),
with the event that set each value.

### novelist serve

`novelist serve [--listen ADDR | --host HOST --port PORT] [--base-path PATH]`
serves web pages and a small read-only JSON API (`/api/books`,
`/api/b/{book}/entities`, `/api/b/{book}/councils`, `/api/b/{book}/councils/{id}`)
that make the pipeline observable and embeddable behind a reverse proxy such as
Asset Studio Hub (`--base-path` or `X-Forwarded-Prefix` rewrites root-relative
links, form actions and SSE streams). Agents do the work, through the command
and the canon repository; the pages show that work as it happens and as it
accumulates, so someone who never opens a terminal can follow a book and steer
it at the creative level. The pages are not a second control panel. They take
only what a person decides: triage verdicts, notes for agents, and stopping work
that should not go on (Patch, 2026-12-03).

It listens on `0.0.0.0:7480` by default, every interface, because Patch works
across machines; it prints the addresses it can be reached at, and reads the
configuration again on every request, so a book made with `novelist new`
appears without a restart. The pages are server-rendered HTML, CSS and a
little script, all inside the binary, with nothing fetched from the
internet. They are dark unless a person picks light with the switch in
the header, which their browser remembers (Patch, 2026-12-04). They have no login: anyone who can reach the port can read the
books' canon and runs, save triage and leave notes, so it belongs on a
trusted network. A form posted from another site is refused.

#### Written for a reader, not an operator

Every page is written so a person who knows the story but not the tool can
read it:

- Pages, scenes, characters and events are named by title, with the ID only
  where it has to be typed.
- States are words ("needs rewriting: the plan changed"), never codes. Hashes,
  commit IDs, prompt versions and token counts sit behind a "details"
  disclosure.
- Terms the tool uses (packet, invention, latitude, finding) explain
  themselves on hover, from one glossary. The pages call the packet the
  writer's brief.
- Money is shown in dollars, time in minutes, size in words.

#### Activity

Everything the service does is recorded as it happens, whoever runs it, in
`<store>/activity.jsonl`. Without this only work started by the server could
be watched; with it, an agent's `novelist run` in its own terminal shows up
live on the pages.

```json
{"time":"2026-12-03T14:02:11Z","actor":"novel-salt-ledger.planner","op":"op-20261203-140208-4f1c","command":"run","event":"written","run":"20261203-1","scene":"s03","text":"Wrote 1,212 words with 2 inventions","words":1212,"inventions":2,"cost":0.0061}
```

- **`actor`** is who ran it: `$NOVELIST_ACTOR` when set (an agent's seat or
  crew address; agents are asked to set it), else `command line`. Work done
  from the pages is `pages`, or the name the person gave the pages (kept in
  their browser; the page header asks for it, and the triage form needs
  it).
- **`op`** ties together the events of one command, from `started` to one of
  `finished`, `failed` or `stopped`. An operation with a `started` and no end
  whose process is gone (its `pid` and host are on the `started` event) is
  shown as interrupted.
- **`event`** is one of a fixed list: `started`, `run-made`, `compiled`,
  `writing`, `retrying`, `written`, `checking`, `checked`, `reported`,
  `triaged`, `noted`, `note-taken`, `note-closed`, `asked`, `answered`,
  `answer-used`, `involvement-set`, `stop-asked`, `resumed`, `finished`, `failed`, `stopped`. The counts it carries (words,
  inventions, findings, cost) are whatever that event has; `text` says it
  in a sentence, and an operation's last entry names what it did
  ("Finished writing run 20261203-1"). A `checked` event names its
  checker and carries a findings count only when the check succeeded, so
  the board can tell which checkers have read a scene.

Lines are appended under a lock on the file, so two processes cannot
interleave a line. `lint` and `state`, which only read, record nothing.

Canon work is not recorded here: the canon repository's history already is
the record. The pages read it with `git log` and show each commit beside the
activity: who made it (author and trail), which pages it changed, how lint
changed (counts at the commit against its parent, computed once per commit
and kept in `<store>/lint/<commit>.json`), and which scenes' packets it put
out of date.

The server follows `activity.jsonl`, the live file of any scene being
written (see [Live writing](#live-writing)) and the canon repository's
`HEAD`, and tells open pages through a server-sent event stream
(`/b/BOOK/live`) whenever one changes. The stream carries no content: a
page fetches itself again and redraws the parts that show work, leaving
alone a form someone is typing in.

#### Stopping

A person can stop work from the pages; it is the one control they keep,
because work costs money. Stopping writes `<store>/runs/<run>/stop` (who asked
and when). The service checks for it before each scene it writes or checks
and before asking a writer again, and finishes with `stopped` without
starting another call; the call in flight completes and is kept. It works the same for a command in an agent's terminal and anything
else, since it is a file and not a signal. `novelist stop BOOK RUN` does the
same from the command line. The next `write` or `check` on the run removes
the file and records who resumed it.

#### Pipeline

A book's pipeline is a board: one row per scene, in reading order or story
order, and one column per stage. Code decides every cell; nothing is
reported by hand.

| Stage | Done when | Otherwise shows |
| --- | --- | --- |
| Plan | The scene has a complete spec and lint finds no errors on it or its events. | The lint findings, in words. |
| Packet | The scene's packet compiles at canon `HEAD` within budget, and its inputs match the packet its latest run was written from. | "Not written yet", or "the plan changed": the pages whose content changed since that run, from the packet header's input hashes. |
| Written | The latest run that includes the scene has prose for it. | Writing now (live), stopped, or failed with the reason. |
| Checked | That run has findings from each of its checkers for the scene. | Which checkers have not run. |
| Triaged | Every invention in that run's scene has a verdict. | How many wait for one. |
| Settled | Every invention is allowed by latitude or answered by a `canon_fix` with its commit, and no error finding is left. | What is still open. |

A scene whose packet is out of date is shown as needing a rewrite, whatever
its later columns say, because those describe prose written from an older
plan. The board's header counts scenes at each stage and inventions outside
latitude per run, which is the measure that decides when a build is ready.

#### Scene history

Each scene has a history, the loop the method rests on laid out in time:
the canon commits that changed its packet's inputs, each run's prose of it,
the inventions and findings each run raised, the verdicts given, the canon
fix that answered an invention, and the next run's prose written from the
fixed plan. An invention that came back after its fix is marked, since it
means the fix did not reach the packet or the writer ignored it. Code calls an invention
the same as an earlier one when it has the same kind and shares at least
half of its longer words, and the earlier one's canon fix is an ancestor of
the later run's canon commit; it is a hint for a person, not a verdict.

#### Notes for agents

A person steers by leaving notes, not by editing canon or prose. A note is
attached to something: a passage of a run's prose, a canon page, a scene, an
event or a character. It has a kind and the person's words:

| Kind | Means |
| --- | --- |
| `wrong` | This contradicts the story as it should be. |
| `unclear` | A reader would not follow this. |
| `tone` | The register or voice is off. |
| `more` | This needs more room or weight. |
| `less` | This should be cut down or cut. |
| `idea` | A suggestion to consider, not a correction. |

Notes are kept in the store, `<store>/notes/<note-id>.yml`, not in the
canon repository: a note is a request about the story, not a fact in it, and
saving it must never touch a working tree an agent is editing.

```yaml
id: n-20261203-3
by: patch
at: 2026-12-03T15:10:00Z
kind: wrong
on: {run: 20261203-1, scene: s03, passage: "the clerk had never been to Kell"}
canon: 4be0c1a…            # canon HEAD when the note was left
text: Mara was sent to Kell as a child, so she would know the road.
status: open               # open, taken, closed
taken_by: novel-salt-ledger.planner
closed: {by: novel-salt-ledger.planner, commit: 9d2e7f0…, said: "Fixed in Mara's page; s03 to re-run."}
```

Agents read and answer notes with `novelist notes`:

```
novelist notes BOOK [--open] [--on PAGE|SCENE] [--run RUN] [--format text|json]   list notes
novelist notes BOOK take NOTE                                          mark a note as being worked on
novelist notes BOOK close NOTE --said TEXT [--commit REV] [--run RUN]  answer it
```

`close` checks a `--commit` as triage checks a `canon_fix` (it exists and
descends from the note's `canon`). The note and its answer show where it was
left, in the scene history and the activity. `novelist route` will send open
notes to the owning seat with the run's findings.

#### Questions for people

Notes carry a person's word to the agents; questions carry an agent's to a
person. An agent asks when only a person can decide: what the story is
about, a choice between two plans, whether a scene's ending lands as meant.
A question can be about something (a scene, a page, a run) or about the
book as a whole, which nothing else on the pages can hold (Patch,
2026-12-04).

Questions come in rounds. A round is a few questions asked together, with a
line on why; a single question is a round of one. Each round is a file,
`<store>/questions/r<N>.yml`, numbered per book, holding its questions and,
as they come, their answers:

```yaml
id: r2
by: novel-builder.planner
at: 2026-12-04T10:20:00Z
title: Harold's crew
why: The interview named Sylwen and Marta; the outline needs two more hands on the site.
questions:
  - id: r2-1
    text: Should the crew include someone who fought on the settlers' side?
    help: It would give the rebuilding a quiet tension that is not a villain.
    kind: choice                     # text, choice, choices
    options: [Yes, No, You decide]
    required: false                  # a required question cannot be passed
    on: {page: thornhaven}           # optional, as a note's on
    answer: {by: patch, at: 2026-12-04T11:02:00Z, choice: [Yes], text: "A Gerna man who was conscripted, not a volunteer."}
    used: {by: novel-builder.planner, at: 2026-12-04T11:40:00Z, said: "Added Kesk to the cast.", commit: 7c1d…}
```

- **`kind`** is `text` (words), `choice` (one option) or `choices` (any
  number). A choice still takes words beside it. "You decide" is an answer,
  not a skip: it tells the agent the choice is theirs.
- A person may **pass** on a question that is not `required`; it is then
  answered with nothing, and the agent decides.
- An answer can be changed, or taken back by emptying it, until an agent
  marks it **used**, saying what
  came of it and, when canon changed, the commit (checked as a note's is).
  After that, a person leaves a note instead.
- Code decides a round's state: **waiting** while any question has no
  answer, **answered** when every one has an answer or a pass, **used**
  when every answer is used.

Answers are not canon. An agent turns them into canon pages and commits
those; the round stays in the store as the record of what was asked and
said, and each canon commit that used an answer names it.

Agents ask and read with `novelist questions`:

```
novelist questions BOOK [--waiting | --answered] [--round ROUND] [--format text|json]   list rounds and their questions
novelist questions BOOK ask --file FILE                                     ask a round (YAML: title, why, questions)
novelist questions BOOK ask --text TEXT [--help-text TEXT] [--choices A,B,… [--many]] [--on PAGE|SCENE] [--run RUN]   ask one question
novelist questions BOOK wait ROUND [--timeout DURATION]                     block until a round is answered
novelist questions BOOK use QUESTION --said TEXT [--commit REV]             say what came of an answer
novelist questions BOOK interview                                           ask the interview's first round
novelist questions BOOK involvement [hands-off|milestones|together]         read or set how much people want to be asked
```

`wait` is for an agent that has nothing else to do until a person answers;
it ends when the round is answered, or when the timeout passes, with exit
status 4. A round file `ask --file` reads has `title`, `why` and
`questions`, each with `text` and optionally `section`, `help`, `kind`,
`options`, `required` and `on`; a field it does not know is refused, and
a question without a `section` belongs to the section of the one before it. A
question `--on` a page that is a scene is recorded as on the scene, so the
scene's page can find it. The activity log records `asked`, `answered`
and `answer-used`, and the book page says how many questions wait for an
answer above everything else on it.

#### How involved a person wants to be

People differ in how they want to make a book. Some set the story up like a
watchmaker and let it run; others want to write it with the agents, back
and forth. Both are supported, and the person chooses, on the book page at
any time or by answering the interview's last question (Patch, 2026-12-04).
The choice is kept in `<store>/preferences.yml`; until someone makes it,
agents follow `milestones`.

| Level | The person sees | What it asks of agents |
| --- | --- | --- |
| `hands-off`, "Set it and let it go" | They set the story up and the agents take it from there, asking only when they cannot go on. | Decide what you can, and say why in the canon commit. Ask only what blocks the build and cannot be worked out from canon or earlier answers, in as few rounds as you can. Never ask to confirm a decision you can make. |
| `milestones`, "Check in at milestones" | The agents decide details and ask before the big decisions. | Decide details yourself. Ask before choices that shape the book: new major characters, the outline and its turns, the ending, changes to the premise or style; offer options with a recommendation, one round at each such point. |
| `together`, "Write it together" | Back and forth as the book takes shape, with options and drafts. | Treat the person as co-writer. Before deciding anything a reader would notice, offer two or three options with a recommendation. Ask small rounds often, and wait for the answer before building on a choice. |

The guidance is text in the code, not a model's choice, and it goes where
agents look: `novelist questions BOOK` prints the level and its guidance
above the rounds, and `involvement` prints it alone. Whatever the level,
everything agents do shows on the pages, and notes are always welcome; the
level only says how readily they ask first. A question can set the level
(`sets: involvement`, a choice whose options are the levels), as the
interview's does.

#### Starting a book: the interview

A book can start with an interview, so a person who has only an idea can
begin without writing a single canon page. `novelist new BOOK … --interview`
(or `novelist questions BOOK interview` later) asks the first round from a
fixed, versioned list in this repository, `prompts/interview/v2.yml`, the
same for every book: code asks it, no model chooses it, and like a prompt a
version is not edited once a book has been asked it. The book page leads
with the interview while it waits; its page shows one section at a time,
starting at the first with questions waiting, and saves the section's
answers before going on, so it can be left and resumed. Only the first
question is required.

| Section | Asks |
| --- | --- |
| The idea | The story, in as many words as come (the main prompt; nothing else is required). What made you want to write it. |
| Shape | How long (short story, novella, novel, a volume of a series). The genre in your words. Books or authors it should feel like, and what about them: the planner turns names into traits on the `style` page, never "write like X". |
| People | The main character, then and now. Who else matters. The relationship at its centre, if there is one, and how fast it should move. |
| World | Where and when. What technology there is. Magic or not, and what it cannot do. Anything this world must never have. |
| Telling | Viewpoint (one character close, several in turn, first person, or you decide). Tense. The tone in a few words. Humour (none, dry, broad). What should get detail other books would skip. |
| Lines | What it is not. Anything to keep off the page. The ending (happy, bittersweet, open, you decide). |
| Working | How involved to be: set it and let it go, check in at milestones, or write it together (see above). |

The planner reads the answers, writes the canon it can (premise, `style`
page, characters, places), and asks a second round about what the first left
open: follow-ups are ordinary rounds, so they show and are answered the same
way. Rounds go on, each asked when the canon needs them, until the planner
has what it needs to solve the outline; the involvement level says how
readily it asks. Later in the book, questions keep the same shape, about a
scene, a run or the book. (Version 1 of the interview asked how often to be
asked; its answers map to the same levels.)

#### Live writing

A scene being written is shown as it arrives. `claude` (asked for
stream-json with partial messages), `agy` (its `text_delta` steps) and `pi`
(its JSONL `text_delta` updates) stream the answer; `codex` and `dsh` answer
whole, so their scenes show as being written until they are done. While an answer streams, the text so far is
kept in `<store>/runs/<run>/live/<scene>.txt`, saved at most every 0.7
seconds; the attempt is still saved whole when the answer ends, and the live
file is removed then. The run scene page and the board follow the live
file.

#### Pages

| Page | Shows |
| --- | --- |
| Books | Each book: its title, how many scenes are settled, what is happening now, and the last activity. |
| Book | Questions waiting for an answer, first; the interview while it is open; how involved the person wants to be, to change at any time; whether the plan at `HEAD` is consistent; the pipeline board; who is working on the book now (operations started and not ended, by actor); the activity and canon commits as one feed; open notes; runs. |
| Story | Lint's findings, as problems in the plan; reading order (the outline) beside story order (the timeline), with each event's scenes or "offstage"; characters and places; a chart with a lane per character across the timeline's periods, marking the events they are at and the scenes that show them. The working tree, `HEAD` or any commit. |
| Character | Every event on the timeline the character is at or is changed by, in story order, with the changes as sentences; their derived state at the start of any of them. |
| Scene | The scene's spec in words, the pages its brief reads, its pipeline row, its history, and its notes. |
| Packet | The scene's packet compiled from the chosen revision, working tree included, without caching it; its size against the budget by part, the events its state came from, and its inputs. |
| Run | The report: scenes, findings by checker, polish rates against budgets, triage problems, cost by role; who is working on it now, with a button to stop it; its activity; a comparison with another run. |
| Run scene | The prose with every finding, invention, polish mark and note highlighted where its passage is, live while it is written; the findings, the inventions with a triage form, the polish counts, what the writer was sent, and its raw answers. |
| Compare | One scene's prose from two runs side by side, for bake-offs. |
| Questions | Every round, newest first: what was asked and why, the answers, and what came of each. Answering happens here and on the book page. |
| Activity | The whole feed for a book, filtered by actor, run, scene or event. |

Triage saved from the pages is the same `triage/<scene>.yml` a person would
write; a verdict cleared in the form leaves the invention untriaged. The
person's name from the pages is its `by`.

The jobs the pages could start (making runs from presets, resuming a write,
running checkers) are removed: starting work is the agents' part, through the
command. A bake-off is asked for in words and run by an agent; the pages
show it.

### Configuration

novelist reads `$NOVELIST_CONFIG`, else `$XDG_CONFIG_HOME/novelist/books.yml`,
else `~/.config/novelist/books.yml`. Relative paths in it are relative to the
file.

```yaml
books:
  salt-ledger:
    canon: /home/patch/novels/salt-ledger-canon   # the canon git repository
    store: /home/patch/novels/salt-ledger-store   # packet cache and runs; needed from compile on
```

### novelist compile

`novelist compile BOOK [--canon REV] [--scenes RANGE] [--format text|json]`
compiles the chosen scenes (default: every scene in the outline) at a canon
commit (default `HEAD`), and reports each scene as `written`, `unchanged`
(the same bytes were already cached), `over_budget` or `failed`. It exits `1`
when it refuses the canon for lint errors or any scene does not compile,
and `2` when the book has no `store:` or the range names an unknown scene.

### novelist lint

`novelist lint BOOK [--canon REV | --worktree] [--format text|json]
[--fail-on info|warning|error]`. `--canon` defaults to `HEAD`; `--worktree`
reads uncommitted canon, for authoring. Only lint and state accept it:
compile pins a commit. `novelist state` takes the same revision flags, and
warns when the canon it derived from has lint errors.

Exit codes follow den-wiki lint: `0` ran, `1` a finding at or above
`--fail-on` (default `error`), `2` usage error, `3` the configuration or canon
could not be read. Findings carry a code, severity, path, line and the ID
they concern. novelist reads only canon pages under `wiki/`; den-wiki's own
lint checks everything else about the repository.

| Code | Severity | Meaning |
| --- | --- | --- |
| `frontmatter.missing` | warning | A `wiki/` page has no frontmatter, so it is not read as canon |
| `frontmatter.invalid` | error | Frontmatter is unclosed, not YAML, or not a mapping |
| `frontmatter.duplicate_key` | error | A key appears twice in one mapping; the page is not read |
| `page.no_id` | error | A canon page has no `id` |
| `page.schema` | error | A field has the wrong shape |
| `id.invalid` | error | An ID is not a lowercase slug |
| `id.reserved` | error | An ID is `start` |
| `id.duplicate` | error | An ID is declared twice, across pages, facts, items and injuries |
| `decl.misplaced` | warning | Facts or items declared on a page type that should not hold them |
| `character.no_start` | warning | A character page has no `start:` |
| `character.no_voice` | warning | A character page has no `## Voice` section, so packets carry no voice notes |
| `style.missing` | warning | There are scenes but no style page, so compile cannot run |
| `style.duplicate` | error | More than one style page |
| `style.no_register` | warning | The style page has no section for a register a scene uses |
| `link.broken` | warning | A page body links to a Markdown file not in the canon |
| `change.unknown_op` | error | A change names an unknown operation |
| `change.shape` | error | A change has missing or extra fields, or a list of `who` where it takes one |
| `outline.missing` | error | There are scenes but no outline |
| `outline.duplicate` | error | More than one outline page |
| `outline.unknown_scene` | error | The outline lists something that is not a scene |
| `outline.scene_twice` | error | The outline lists a scene twice |
| `outline.scene_unlisted` | warning | A scene page is not in the outline |
| `scene.position` | warning | A scene's `chapter`/`seq` disagree with the outline |
| `scene.field_missing` | error or warning | No `pov`, or a scene's own event has no `place` or `present` (error); no `register` or `length` (warning) |
| `scene.register` | error | `register` is not `workhorse`, `set_piece` or `breather` |
| `scene.pov_absent` | error | `pov` is not present at the scene's event, or at any event it shows |
| `scene.present_twice` | warning | A character is listed in an event's `present` twice |
| `ref.unknown` | error | A reference names an undeclared ID |
| `ref.wrong_kind` | error | A reference names an ID of the wrong kind |
| `timeline.missing` | error | There are events but no timeline |
| `timeline.duplicate` | error | More than one timeline page |
| `timeline.not_event` | error | The timeline lists something that is not an event |
| `timeline.event_twice` | error | The timeline lists an event twice |
| `timeline.event_unlisted` | warning | An event is not on the timeline, so it does not happen |
| `scene.shows_and_defines` | error | A scene with `shows` also has `place`, `present`, `time` or `changes` |
| `event.field_missing` | error | An event page has no `place` or `present` |
| `recall.not_earlier` | error | A recalled event is not before the scene on the timeline |
| `recall.unknown_to_pov` | error | The point-of-view character neither saw a recalled event nor knows a fact it taught |
| `state.false_fact_known` | error | Starting state knows a fact marked `true: false` |
| `state.false_fact_learned` | error | `learns` with a fact marked `true: false` |
| `state.knows_already` | warning | `learns` with a fact already known |
| `state.not_believed` | error | `doubts` with a fact not believed |
| `state.item_held` | error | An item would have two holders |
| `state.item_not_carried` | error | `loses` or `gives` with an item not carried |
| `state.injury_absent` | error | `heals` with an injury the character does not have |
| `state.after_death` | error | A dead character is present at an event, changes, or is given something |

## Implementation notes

- **One Go module**, following crew-services' conventions: thin command,
  decisions in a service package, storage behind an interface, constructor
  injection, typed configuration.
- **Models behind one interface.** Each role (writer, checker, trimmer) names
  a runner, a model and settings in the run's config. Runners call harnesses
  headlessly in an empty working directory, so no project context leaks in:
  - `claude` runs `claude -p --output-format json` with the role's prompt as
    the system prompt, and tools, MCP servers, slash commands and session
    persistence off. Settings: `effort`, and `bare` (`--bare`, which needs
    `ANTHROPIC_API_KEY`). Its JSON reports tokens and cost. Without
    `bare`, the user's own `CLAUDE.md` instructions can still be loaded.
  - `codex` runs `codex exec --json` in a read-only sandbox, with the prompt
    and message together on stdin. Settings: `reasoning_effort`, and
    `price_in`, `price_cached_in` and `price_out` (dollars per million
    tokens), because codex reports tokens but not cost. Codex adds about
    20,000 tokens of its own context to every call. Its newest models are
    named by slug, such as `gpt-6.1-terra`.
  - `agy` runs Antigravity's `agy -p` with stream-json input and output and
    its terminal sandbox on, without permission bypass. agy has no system
    prompt flag and its built-in tools cannot be switched off, so the prompt
    and message go together as one message on stdin, and agy adds about
    11,500 tokens of its own context to every call. Models are named with or
    without an effort suffix (`gemini-4-hydrogen-low`, or
    `gemini-4-hydrogen` with the `effort` setting). Settings: `effort`, and
    `price_in`, `price_cached_in` and `price_out`, since agy reports tokens
    but not cost.
  - `dsh` runs `dsh --profile headless --json`, read-only and never asking
    for approval, with the message on stdin. dsh has no model or system
    prompt flags, so each call gets a profile patch that sets the model,
    makes the role's prompt the whole system prompt, and switches off every
    tool, workspace instructions and session persistence; it also switches
    dsh's local credentials store back on, which the headless profile turns
    off, so the DeepSeek key saved through `dsh web` is found. A system prompt
    containing a `{{name}}` group is refused, since dsh reads it as a template
    variable. Models are DeepSeek's (`deepseek-flash`). Settings: `provider`
    (default `deepseek-official`), `reasoning_effort`, and the three price
    settings, since dsh reports tokens but not cost.
  - `pi` runs `pi -p --mode json` in an empty directory with tools, MCP
    servers, skills, prompt templates, themes, context files and session
    persistence switched off, keeping extensions enabled so local provider
    extensions (such as Lemonade) still register their models. The role's
    prompt is `--system-prompt` and the message goes on stdin. Settings:
    `provider`, `thinking`, and the three price settings (`price_in`,
    `price_cached_in`, `price_out`).
  An unknown setting is an error. Every runner also accepts `mode: single`
  (default, tool-less single-shot in an empty directory) or `mode: workspace`
  (agent loop inside a fresh scratch directory containing `packet.md` and an
  executable `./check.sh` running `novelist check-draft`, with file and shell
  tools enabled so the writer can keep its own `notes.md`, draft and edit
  `prose.md` and `inventions.json`, and self-check before signing off; still
  isolated from the canon repository and store). `novelist council` runs
  multiple providers in parallel across 1–3 rounds (blind Round 1, then
  cross-critique) over an anonymized brief or competing drafts, followed by an
  orchestrating shepherd decision stored under `<store>/councils/<id>/`. A
  provider API runner can come later.
- **Mechanical before model.** Anything code can decide (lint, derived state,
  length, counts) is code. Models are used only for judgement.
- **Prompts are files** in this repository, versioned, and named in `run.yml`.

## First milestone

A novella of about 20 scenes, end to end:

1. The canon layout and a hand-built novella canon, with `novelist lint` and
   `novelist state`.
2. `compile`, then `write` with invention ledgers, using one cheap writer.
3. The `spec`, `continuity` and `polish` checkers, and `report`.
4. Three cheap runs, triaging inventions and folding them back into canon
   between them.

The method holds if inventions outside latitude drop to near zero within
those runs. Only then: the remaining checkers, the trimmer, seats and routing,
and a state-of-the-art sample.

### Implementation phases

The milestone is built in this order: deterministic code first, models
second, crew integration only once the method holds.

| Phase | Builds | Needs from Patch | Status |
| --- | --- | --- | --- |
| 0. Spec | What code has to decide: the `changes` vocabulary, the timeline and events, the packet and continuity tail split, writer output, findings, triage, `run.yml`. | Approval. | Done, 2026-11-26. |
| 1. Canon, lint, state | Canon parsing; git, working-tree and in-memory stores; derivation over the timeline with contradiction and recall checks; `novelist lint` and `novelist state`; the `salt-ledger` fixture. | Nothing. | Done, 2026-11-26. |
| 2. Compile | Deterministic packets in the book store's packet cache, which refuses to replace a packet with different bytes; packet headers recording inputs (page blob hashes, the events state was derived from); the `style` page's token budget; golden packets for the fixture; `novelist compile`. Lint gained the checks compile relies on (voice notes, the style page's register sections, broken links). | A store location per book in the configuration (`store:`). | Done, 2026-11-26. |
| 3. Models and write | The runner interface (`claude -p`, `codex exec`, scripted fakes), with tokens and cost per call in `usage.jsonl`; the run store and `run.yml`; `prompts/writer/v1.md`; output parsing with one retry; the continuity tail; `novelist run` and `novelist write`. Smoke-tested on the fixture with `claude` and `haiku`: about half a cent a scene. | The cheap writer model to calibrate with (anything `claude` or `codex` can run). | Done, 2026-11-26. |
| 4. Checkers and report | `length` and the countable half of `polish` in code; `spec`, `continuity` and the figurative half of `polish` by a cheap model, each prompt versioned; quote checks on findings; polish budgets on the `style` page; triage files and their checks; `novelist check` (with `--roles`), `report --against`, and `run` checking what it writes. Smoke-tested on the fixture with `haiku` writing and checking: about one cent a scene for both. | Nothing to start: placeholder budgets on the `style` page will do. The reference novel is only needed to calibrate them. | Done, 2026-11-26. |
| 5. Calibration | Not code: the hand-built novella canon, then three cheap runs with triage between them. | The novella canon itself, written with planner sessions, in its own repository (`novelist new` makes it). It will be the builder story from Patch's earlier novel tool: its premise and style guide, outside this repository, answer the interview's first round (Patch, 2026-12-04). | Next. |
| 6. Observable pipeline | The web pages turned from a control panel into a view of the work: the activity log written by every command, with `$NOVELIST_ACTOR`; canon commits in the feed with lint changes; the pipeline board with code-decided stages and out-of-date packets; scene history; notes for agents and `novelist notes`; stopping by file and `novelist stop`; live writing for runners that stream; plain-language pages and the story chart; the jobs removed. Built in that order, each part useful on its own. | Approval of this design (given 2026-12-04). | Done, 2026-12-04. |
| 7. Questions and the interview | Rounds of questions from agents to a person, answered on the pages; `novelist questions`; the fixed first-round interview in `prompts/interview/`, asked by `novelist new --interview`; the book page leading with waiting questions; the involvement level and its guidance for agents. | Approval of this design (given 2026-12-04). | Done, 2026-12-04. |
| 8. Planner guide | `prompts/planner/v1.md` and `novelist guide`, so a planner session can take a book from the interview to a canon ready for its first run. | Nothing. | Done, 2026-12-09. |

Phase 6 needs nothing from phase 5 and can be built while the novella canon
is drafted, which gives it real work to show.

The novella canon is the longest task and depends only on phase 1, so it can
be written alongside phases 2 to 4: `novelist lint --worktree` keeps it
honest while it is drafted.

## Open questions

- Which reference novel or novels set the polish targets.
- Which model does the gold run. For cheap runs Patch named `haiku` and
  `sonnet` through `claude`; for trying other harnesses, codex's newest
  model (`terra`), agy with `hydrogen`, and dsh with `ds flash`.
- Whether the gold run also writes in reading order, or in parallel by chapter
  with a continuity pass at the joins.
