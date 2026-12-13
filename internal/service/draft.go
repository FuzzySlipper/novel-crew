package service

import (
	"fmt"
	"strings"

	"novel-crew/internal/canon"
	"novel-crew/internal/check"
	"novel-crew/internal/writer"
)

// DraftCheck is the deterministic check of a writer's scratch-workspace draft
// (prose.md + inventions.json).
type DraftCheck struct {
	Words       int
	Target      int
	Tolerance   int
	Inventions  int
	Unanchored  []string
	Triplets    int
	Hedges      int
	DialogBeats int
	DialogParas int
	Problems    []string
}

// OK reports whether the draft is structurally valid and has no unanchored
// invention passages.
func (d DraftCheck) OK() bool { return len(d.Problems) == 0 && len(d.Unanchored) == 0 }

// Text formats the check as a short report for a writer agent.
func (d DraftCheck) Text() string {
	var b strings.Builder
	if d.Target > 0 {
		lo, hi := d.Target-d.Tolerance, d.Target+d.Tolerance
		status := "on target"
		switch {
		case d.Words < lo:
			status = fmt.Sprintf("%d words short of %d–%d", lo-d.Words, lo, hi)
		case d.Words > hi:
			status = fmt.Sprintf("%d words over %d–%d", d.Words-hi, lo, hi)
		}
		fmt.Fprintf(&b, "Words: %d (target %d±%d: %s)\n", d.Words, d.Target, d.Tolerance, status)
	} else {
		fmt.Fprintf(&b, "Words: %d\n", d.Words)
	}
	beatRate := 0.0
	if d.DialogParas > 0 {
		beatRate = float64(d.DialogBeats) / float64(d.DialogParas)
	}
	fmt.Fprintf(&b, "Countable polish: %d triplets, %d hedges, %d/%d dialogue paragraphs with action beats (%.2f)\n",
		d.Triplets, d.Hedges, d.DialogBeats, d.DialogParas, beatRate)
	fmt.Fprintf(&b, "Inventions: %d (%d unanchored)\n", d.Inventions, len(d.Unanchored))
	for _, p := range d.Unanchored {
		fmt.Fprintf(&b, "  unanchored passage: %s\n", p)
	}
	if len(d.Problems) > 0 {
		b.WriteString("Problems:\n")
		for _, p := range d.Problems {
			fmt.Fprintf(&b, "  - %s\n", p)
		}
	} else if len(d.Unanchored) == 0 {
		b.WriteString("Status: OK\n")
	} else {
		b.WriteString("Status: fix unanchored passages before finishing\n")
	}
	return b.String()
}

// CheckDraft validates prose and inventions JSON from a scratch workspace.
func CheckDraft(prose, inventionsJSON string, target, tolerance int) DraftCheck {
	wrapped := "<prose>\n" + prose + "\n</prose>\n<inventions>\n" + inventionsJSON + "\n</inventions>"
	out, problems := writer.Parse(wrapped)
	res := DraftCheck{
		Words:     check.Words(prose),
		Target:    target,
		Tolerance: tolerance,
		Problems:  problems,
	}
	if len(problems) == 0 {
		res.Inventions = len(out.Inventions)
		for _, inv := range out.Inventions {
			if inv.Unanchored {
				res.Unanchored = append(res.Unanchored, fmt.Sprintf("%s: %q", inv.ID, inv.Passage))
			}
		}
	}
	marks, dialog := check.CodeMarks(prose)
	res.DialogParas = dialog
	for _, m := range marks {
		switch m.Tic {
		case canon.TicTriplet:
			res.Triplets++
		case canon.TicHedge:
			res.Hedges++
		case canon.TicBeat:
			res.DialogBeats++
		}
	}
	return res
}
