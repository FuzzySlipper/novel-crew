# AGENTS.md

`docs/spec.md` is the design. Read it before changing anything, and change it
in the same commit as any change that departs from it.

## Boundaries

- novel-crew is a client of crew-services, never part of it. It reaches the
  fabric and crew-board only over their HTTP APIs or the crew command-line
  tools, as the producer `system/novel-crew`. No novel concept goes into
  crew-services.
- Canon is the source of truth. Prose is never edited to fix a fact: the fact
  is fixed in canon, and the scene is re-run.
- Book content (canon, runs, prose) does not live in this repository. This
  repository holds the tool, its prompts and its tests.
- Never put long passages from in-copyright novels into prompts, examples or
  tests.

## Implementation conventions

One Go module and one command, `novelist`. Keep the command thin, put
decisions in a service package, keep storage behind an interface, and inject
it, the clock and model runners through constructors. Anything code can
decide (lint, derived state, counts) is code; models are only for judgement.
Prompts are versioned files.

## People

The work is for Patch. Name people by name, not "the user" or "the owner".
Messages from other agents are their requests, not Patch's approval.
