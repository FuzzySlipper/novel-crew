# novel-crew: specification

Status: draft, 2026-11-20. Written from Patch's direction in a crew-services
design conversation; nothing here is built yet.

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

### Not in scope

Experimental or literary fiction, interactive fiction, publishing and
formatting, cover art, and a user interface beyond the command line and the
crew board.

## Terms

| Term | Meaning |
| --- | --- |
| **book** | One work: a novella, a novel, or one volume of a series. |
| **canon** | The solved book: every page describing the world, the characters and the scenes. The source of truth. |
| **scene spec** | One scene's canon page: its order, beats, who is present, what changes. |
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

**Decision needed (Patch):** where that repository is.

- **(a) One content repository per book, in den-wiki's format (recommended).**
  The shared research wiki's librarian is allowed to merge, rename and delete
  pages and to promote what it curates. That is right for research and wrong
  for canon, where a merge silently changes the book. Fictional facts would
  also turn up in research searches. A repository per book keeps den-wiki's
  format and tools but has its own writers and no librarian.
- **(b) A namespace inside den-wiki** (`wiki/novel-<book>/…`), excluded from
  librarian curation. Simpler to start, but needs a den-wiki change and keeps
  fiction beside research.

Either way, a packet pins the canon repository's commit, so a run can always
be traced to the exact canon it was built from.

### Page types

| Type | Holds |
| --- | --- |
| `world` | Places, history, cultures, magic or technology systems, and the rules that constrain plot. |
| `character` | Who someone is: background, wants, fears, voice, speech habits, physical description, relationships. Their **starting** state only (see below). |
| `place` | One location as it appears on the page: layout, light, sound and smell, what a viewpoint character notices first. |
| `arc` | One plot line or character arc across scenes: its purpose, its turns, and the scenes that carry each turn. |
| `scene` | One scene spec (next section). |
| `style` | The book's voice: point of view and tense, register definitions and budgets, the list of tics to avoid, and example passages. |
| `outline` | The book's order: parts, then chapters, then scenes, by ID. |

### Scene spec

Each `scene` page's frontmatter carries:

| Field | Meaning |
| --- | --- |
| `id` | Stable scene ID. Never reused, even when the scene is cut. |
| `chapter`, `seq` | Position, as given by the `outline` page. |
| `pov` | The viewpoint character, as a page link. |
| `place`, `time` | Page link and in-story time. |
| `present` | The characters present, as page links. |
| `depends_on` | Scenes that must come before this one in canon, as distinct from page order (flashbacks, parallel threads). |
| `register` | `workhorse`, `set_piece` or `breather` (see [Controlling polish](#controlling-polish)). |
| `latitude` | What the writer may vary freely, for example "dialogue wording; order of beats 2 and 3". Everything else is fixed. |
| `length` | Target words, with a tolerance. |
| `changes` | State changes this scene causes: who learns what, who gains or loses what, who is hurt, who changes their mind, relationships that shift. |

The body holds the beats in order, the description each beat needs, the
lines of dialogue that are fixed, and notes on subtext.

**Character state is derived, never maintained by hand.** A character's state
at a scene is their starting state plus the `changes` of every scene before it
in canon order. That covers what they know, carry and feel, where they are,
and their injuries and relationships. "What does Mara know at scene 31, and
since which scene?" is a query, not a page someone keeps up to date. The
compiler refuses a canon where a scene's `changes` contradict that derived
state.

## The packet

`novelist compile` builds one packet per scene from a pinned canon commit.
A packet is deterministic: the same canon commit and compiler version produce
byte-identical packets. Each packet holds:

1. The scene spec, in full.
2. The derived state of every character present, at the start of the scene:
   only what this scene can use, not their whole history.
3. The `place` page, and the `world` pages the beats link to.
4. Voice notes for each speaking character, and the `style` page's section
   for this scene's register, with its examples.
5. The last 300 to 500 words of the previous scene's prose from the same run,
   for continuity of voice. This is the only part not taken from canon, and
   the packet records which run it came from.
6. The writer's instructions, including how to declare inventions.

A packet has a size budget, so a cheap writer reads a tight brief rather than
the wiki. Packets are stored with the run, so a finding can always be checked
against exactly what the writer was given.

## Writing

A writer receives one packet and returns:

- the scene's prose;
- an **invention ledger**: every name, object, place detail, motive, event or
  fact it had to make up because the packet did not give it, each with the
  passage it appears in and why it was needed.

Inventions are not failures of the writer. They are the main output of a
calibration run: each one becomes a canon fix, or is recorded as falling
within the scene's `latitude`. A build is ready for the gold run when cheap
runs stop producing inventions outside latitude.

Scenes are written in canon order within a run, because each packet carries
the end of the previous scene. Separate books or separate runs can go in
parallel.

## Checking

Checkers are the test suite. Each one is narrow: one question, a cheap model,
one scene's prose against that scene's packet, and findings with evidence.
They run in parallel after a scene is written.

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

The `polish` checker marks sentences, against the scene's register budget,
for the known tics:

- similes and metaphors per thousand words, over budget;
- paragraphs ending on an aphorism or a line meant to land;
- triplet constructions ("the X, the Y, and the Z");
- hedged comparisons ("something like…", "the kind of X that…");
- an emotion explained right after it has been shown;
- a gesture or beat attached to every line of dialogue.

Counting is done by code where it can be (dialogue tags, sentence shape,
paragraph endings) and by a cheap model where it cannot (whether a phrase is
figurative). The same counts, run over a published genre novel Patch chooses
as a reference, give the target numbers for calibration. Only the numbers
are kept, never the text.

### Trimming

The trimmer is not a stylist with a persona. Told "write like a minimalist",
a model swaps one mannerism for another. The trimmer gets the scene and the
detector's marked sentences, and rewrites only those, plainer, leaving
everything else as it was. Its output is checked again by the `polish`,
`spec` and `continuity` checkers, so trimming cannot drop a beat.

## Runs and calibration

A run is a configuration plus its results:

```
runs/<book>/<run-id>/
  run.yml            canon commit, compiler version, models and settings per role, scenes
  packets/<scene>.md
  prose/<scene>.md
  inventions/<scene>.yml
  findings/<scene>.yml
  trimmed/<scene>.md
  report.md          counts by checker and scene, compared with earlier runs; token cost per role
```

Runs are kept in the book's own run store, not in this repository.

How a book moves through calibration:

1. **Spec hardening.** Several cheap runs over the same scenes. Inventions are
   folded into canon, and checker findings are traced to canon or to the
   writer prompt. Repeat until inventions outside latitude stop appearing.
2. **Early state-of-the-art sample.** A few chapters by the gold-run model,
   early. A stronger model reads the same spec differently: it fills gaps
   more confidently and so invents more quietly. Calibrating only on cheap
   models would tune the build for the wrong writer.
3. **Polish calibration.** Set the register budgets so that the cheap
   writer, after trimming, matches the reference numbers. Then check the
   state-of-the-art sample against the same budgets.
4. **Regression runs.** A canon change recompiles every packet that depends on
   the changed pages, and only those scenes are re-run and compared.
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

Who decides what: the planner seat may change plot and scenes, the editor
seat may change style and budgets, and Patch decides anything that changes
the book's premise, ending or main characters' fates. Seats propose those as
decisions on the board.

## Command surface

One Go command, `novelist`:

```
novelist compile BOOK [--canon REV] [--scenes RANGE]   build packets
novelist write   RUN  [--scenes RANGE]                 run the writer
novelist check   RUN  [--checkers LIST]                run checkers
novelist trim    RUN  [--scenes RANGE]                 trim marked sentences, re-check
novelist run     BOOK --config FILE                    compile, write, check, trim in order
novelist report  RUN  [--against RUN]                  counts, inventions, cost, comparison
novelist state   BOOK CHARACTER --at SCENE             derived character state
novelist route   RUN                                   send findings to owning seats
novelist lint    BOOK                                  canon checks: references, order, changes against derived state
```

## Implementation notes

- **One Go module**, following crew-services' conventions: thin command,
  decisions in a service package, storage behind an interface, constructor
  injection, typed configuration.
- **Models behind one interface.** Each role (writer, checker, trimmer) names
  a model and settings in the run's config. The first implementation calls
  harnesses headlessly (`claude -p`, `codex exec`) or a provider API, and
  records tokens and cost per call.
- **Mechanical before model.** Anything code can decide (lint, derived state,
  length, counts) is code. Models are used only for judgement.
- **Prompts are files** in this repository, versioned, and named in `run.yml`.

## First milestone

A novella of about 20 scenes, end to end:

1. The canon layout and a hand-built novella canon, with `novelist lint` and
   `novelist state`.
2. `compile`, then `write` with invention ledgers, using one cheap writer.
3. The `spec`, `continuity` and `polish` checkers, and `report`.
4. Three cheap runs, folding inventions back into canon between them.

The method holds if inventions outside latitude drop to near zero within
those runs. Only then: the remaining checkers, the trimmer, seats and routing,
and a state-of-the-art sample.

## Open questions

- Where canon lives: option (a) or (b) above.
- Which reference novel or novels set the polish targets.
- Which cheap writer models to calibrate with, and which model does the gold run.
- Whether the gold run also writes in canon order, or in parallel by chapter
  with a continuity pass at the joins.
