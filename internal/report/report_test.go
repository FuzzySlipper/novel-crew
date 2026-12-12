package report

import (
	"strings"
	"testing"

	"novel-crew/internal/canon"
	"novel-crew/internal/check"
	"novel-crew/internal/writer"
)

func data(run string, words int) RunData {
	c1, c2 := 0.01, 0.02
	return RunData{
		Book: "b", Run: run, Canon: "0123456789abcdef", Created: "2026-11-26T12:00:00Z", Format: 1, Writer: "claude haiku (writer/v1)",
		Checkers: []string{"spec: codex terra (check/spec/v1)"}, CheckerNames: []string{"spec"},
		Scenes: []SceneData{
			{ID: "s01", Written: true, Words: words, Length: &canon.Length{Words: 1800, Tolerance: 300},
				Inventions:     []writer.Invention{{ID: "inv-1"}, {ID: "inv-2", Unanchored: true}, {ID: "inv-3"}, {ID: "inv-4"}, {ID: "inv-5"}},
				Triaged:        map[string]string{"inv-1": "latitude", "inv-2": "canon_fix", "inv-3": "packet", "inv-4": "prompt"},
				Findings:       []check.Finding{{Checker: "spec", Severity: "error"}, {Checker: "spec", Severity: "warning", Dropped: true}, {Checker: "length", Severity: "warning"}},
				Polish:         &check.PolishStats{Register: "workhorse", Rates: map[string]float64{"hedge": 1.5, "triplet": 0}, Over: []string{"hedge"}},
				TriageProblems: []string{"inv-9: there is no such invention"}},
			{ID: "s02", Triaged: map[string]string{}},
		},
		Calls: []Call{{Role: "writer", InputTokens: 100, OutputTokens: 50, CostUSD: &c1}, {Role: "writer", InputTokens: 10, OutputTokens: 5, CostUSD: &c2}, {Role: "check/spec", InputTokens: 7}},
	}
}

func TestBuild(t *testing.T) {
	r := Build(data("20261126-1", 881))
	s01 := r.Rows[0]
	if s01.Inventions != 5 || s01.Unanchored != 1 || s01.Untriaged != 1 || s01.CanonGaps != 2 || s01.WriterMisses != 1 || s01.Outside != 3 || s01.Target != "1800±300" {
		t.Errorf("s01 = %+v", s01)
	}
	if c := s01.Findings["spec"]; c.Errors != 1 || c.Dropped != 1 || c.String() != "1e (1 dropped)" {
		t.Errorf("spec counts = %+v %q", c, c.String())
	}
	if r.Total.Words != 881 || r.Total.CanonGaps != 2 || r.Total.WriterMisses != 1 || r.Total.Outside != 3 || r.Total.Findings["length"].Warnings != 1 {
		t.Errorf("total = %+v", r.Total)
	}
	if len(r.Cost) != 2 || r.Cost[0].Role != "check/spec" || r.Cost[0].CostUSD != nil || r.Cost[1].Calls != 2 || *r.Cost[1].CostUSD != 0.03 {
		t.Errorf("cost = %+v", r.Cost)
	}
	md := r.Markdown()
	for _, want := range []string{
		"# Run 20261126-1 of b",
		"| Scene | Words | Target | Inventions | Unanchored | Untriaged | Canon gaps | Writer misses | Outside latitude |",
		"| s01 | 881 | 1800±300 | 5 | 1 | 1 | 2 | 1 | 3 | 1w | – | 1e (1 dropped) |",
		"| s02 | not written | – | 0 | 0 | 0 | 0 | 0 | 0 | – | – | – |",
		"| **Total** | 881 | – | 5 | 1 | 1 | 2 | 1 | 3 | 1w | – | 1e (1 dropped) |",
		"| s01 | workhorse | – | – | – | 0 | 1.5 ! | – |",
		"- s01 inv-9: there is no such invention",
		"| writer | 2 | 110 | 55 | $0.0300 |",
		"| check/spec | 1 | 7 | 0 | unknown |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
}

func TestCompare(t *testing.T) {
	mine, theirs := Build(data("20261126-2", 1500)), Build(data("20261126-1", 881))
	theirs.Canon = "fedcba9876543210"
	md := mine.Markdown(theirs)
	for _, want := range []string{
		"## Compared with run 20261126-1",
		"| s01 | 881 → 1500 | 5 | 1 | 2 | 1 | 3 | 1 | 1 |",
		"| **Total** | 881 → 1500 | 5 | 1 | 2 | 1 | 3 | 1 | 1 |",
		"different canon commits",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("comparison lacks %q:\n%s", want, md[strings.Index(md, "## Compared"):])
		}
	}
}

func TestCompareMany(t *testing.T) {
	r1 := Build(data("20261126-1", 881))
	r2 := Build(data("20261126-2", 1500))
	r3 := Build(data("20261126-3", 1900))
	r3.Writer = "claude sonnet (writer/v3)"
	md := r1.Markdown(r2, r3)
	for _, want := range []string{
		"## Compared across runs",
		"- 20261126-1: writer claude haiku (writer/v1), canon 0123456789ab",
		"- 20261126-3: writer claude sonnet (writer/v3), canon 0123456789ab",
		"### Words",
		"| Scene | Target | 20261126-1 | 20261126-2 | 20261126-3 |",
		"| s01 | 1800±300 | 881 | 1500 | 1900 |",
		"| s02 | – | – | – | – |",
		"| **Total** | – | 881 | 1500 | 1900 |",
		"### Canon gaps",
		"| s01 | 2 | 2 | 2 |",
		"### Writer misses",
		"| s01 | 1 | 1 | 1 |",
		"### Outside latitude",
		"| s01 | 3 | 3 | 3 |",
		"### Errors",
		"### Warnings",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("multi comparison lacks %q:\n%s", want, md[strings.Index(md, "## Compared"):])
		}
	}
}
