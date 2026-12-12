// Package report turns a run's files into counts: words against targets,
// inventions and their triage, findings by checker, polish rates and cost by
// role, and compares one run with another.
package report

import (
	"fmt"
	"sort"
	"strings"

	"novel-crew/internal/canon"
	"novel-crew/internal/check"
	"novel-crew/internal/writer"
)

// SceneData is what a run holds for one scene.
type SceneData struct {
	ID             string
	Written        bool
	Words          int
	Length         *canon.Length
	Inventions     []writer.Invention
	Triaged        map[string]string // invention ID to verdict
	TriageProblems []string
	Findings       []check.Finding
	Polish         *check.PolishStats
}

// Call is one usage.jsonl line, as far as the report needs it.
type Call struct {
	Role         string   `json:"role"`
	InputTokens  int      `json:"input_tokens"`
	OutputTokens int      `json:"output_tokens"`
	CostUSD      *float64 `json:"cost_usd"`
}

// RunData is everything a report is built from.
type RunData struct {
	Book, Run, Canon, Created string
	Format                    int
	Writer                    string
	// Checkers describes the run's checker roles; CheckerNames names them.
	Checkers     []string
	CheckerNames []string
	Scenes       []SceneData
	Calls        []Call
}

// Counts are one checker's findings.
type Counts struct {
	Errors   int `json:"errors"`
	Warnings int `json:"warnings"`
	Notes    int `json:"notes"`
	Dropped  int `json:"dropped"`
}

func (c Counts) String() string {
	if c == (Counts{}) {
		return "–"
	}
	var parts []string
	for _, p := range []struct {
		n    int
		unit string
	}{{c.Errors, "e"}, {c.Warnings, "w"}, {c.Notes, "n"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d%s", p.n, p.unit))
		}
	}
	s := strings.Join(parts, " ")
	if c.Dropped > 0 {
		if s != "" {
			s += " "
		}
		s += fmt.Sprintf("(%d dropped)", c.Dropped)
	}
	return s
}

func (c *Counts) add(o Counts) {
	c.Errors += o.Errors
	c.Warnings += o.Warnings
	c.Notes += o.Notes
	c.Dropped += o.Dropped
}

// Row is one scene's line.
type Row struct {
	Scene        string             `json:"scene"`
	Written      bool               `json:"written"`
	Words        int                `json:"words"`
	Target       string             `json:"target"`
	Inventions   int                `json:"inventions"`
	Unanchored   int                `json:"unanchored"`
	Untriaged    int                `json:"untriaged"`
	CanonGaps    int                `json:"canon_gaps"`
	WriterMisses int                `json:"writer_misses"`
	Outside      int                `json:"outside_latitude"`
	Findings     map[string]Counts  `json:"findings"`
	Polish       *check.PolishStats `json:"polish,omitempty"`
}

// RoleCost is what one role's calls cost.
type RoleCost struct {
	Role    string   `json:"role"`
	Calls   int      `json:"calls"`
	Input   int      `json:"input_tokens"`
	Output  int      `json:"output_tokens"`
	CostUSD *float64 `json:"cost_usd"`
}

// Report is a run's counts.
type Report struct {
	Book           string     `json:"book"`
	Run            string     `json:"run"`
	Canon          string     `json:"canon"`
	Format         int        `json:"format"`
	Created        string     `json:"created"`
	Writer         string     `json:"writer"`
	Checkers       []string   `json:"checkers"`
	CheckerNames   []string   `json:"-"`
	Rows           []Row      `json:"scenes"`
	Total          Row        `json:"total"`
	TriageProblems []string   `json:"triage_problems"`
	Cost           []RoleCost `json:"cost"`
}

// Build counts a run.
func Build(d RunData) Report {
	r := Report{Book: d.Book, Run: d.Run, Canon: d.Canon, Format: d.Format, Created: d.Created, Writer: d.Writer,
		Checkers: d.Checkers, CheckerNames: d.CheckerNames, Rows: []Row{}, TriageProblems: []string{}}
	r.Total = Row{Scene: "total", Findings: map[string]Counts{}}
	for _, s := range d.Scenes {
		row := Row{Scene: s.ID, Written: s.Written, Words: s.Words, Inventions: len(s.Inventions), Findings: map[string]Counts{}, Polish: s.Polish}
		if s.Length != nil {
			row.Target = fmt.Sprintf("%d±%d", s.Length.Words, s.Length.Tolerance)
		}
		for _, inv := range s.Inventions {
			if inv.Unanchored {
				row.Unanchored++
			}
			switch v, ok := s.Triaged[inv.ID]; {
			case !ok:
				row.Untriaged++
			case v == "latitude":
			case v == "canon_fix" || v == "packet":
				row.CanonGaps++
				row.Outside++
			case v == "prompt":
				row.WriterMisses++
				row.Outside++
			default:
				row.Outside++
			}
		}
		for _, f := range s.Findings {
			c := row.Findings[f.Checker]
			switch {
			case f.Dropped:
				c.Dropped++
			case f.Severity == "error":
				c.Errors++
			case f.Severity == "warning":
				c.Warnings++
			default:
				c.Notes++
			}
			row.Findings[f.Checker] = c
		}
		for _, p := range s.TriageProblems {
			r.TriageProblems = append(r.TriageProblems, s.ID+" "+p)
		}
		r.Rows = append(r.Rows, row)
		r.Total.Words += row.Words
		r.Total.Inventions += row.Inventions
		r.Total.Unanchored += row.Unanchored
		r.Total.Untriaged += row.Untriaged
		r.Total.CanonGaps += row.CanonGaps
		r.Total.WriterMisses += row.WriterMisses
		r.Total.Outside += row.Outside
		for k, c := range row.Findings {
			t := r.Total.Findings[k]
			t.add(c)
			r.Total.Findings[k] = t
		}
	}
	byRole := map[string]*RoleCost{}
	known := map[string]bool{}
	for _, c := range d.Calls {
		rc, ok := byRole[c.Role]
		if !ok {
			rc = &RoleCost{Role: c.Role}
			byRole[c.Role] = rc
			known[c.Role] = true
			zero := 0.0
			rc.CostUSD = &zero
		}
		rc.Calls++
		rc.Input += c.InputTokens
		rc.Output += c.OutputTokens
		if c.CostUSD == nil {
			known[c.Role] = false
		} else if rc.CostUSD != nil {
			*rc.CostUSD += *c.CostUSD
		}
	}
	for _, role := range sortedKeys(byRole) {
		rc := *byRole[role]
		if !known[role] {
			rc.CostUSD = nil
		}
		r.Cost = append(r.Cost, rc)
	}
	return r
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func money(c *float64) string {
	if c == nil {
		return "unknown"
	}
	return fmt.Sprintf("$%.4f", *c)
}

func short(rev string) string {
	if len(rev) > 12 {
		return rev[:12]
	}
	return rev
}

// checkerColumns are length and polish, which always run, and the model
// checkers the run has a role for or findings from, in a fixed order.
func (r Report) checkerColumns() []string {
	cols := []string{"length", "polish"}
	for _, c := range []string{"spec", "continuity"} {
		if _, ok := r.Total.Findings[c]; ok || contains(r.CheckerNames, c) {
			cols = append(cols, c)
		}
	}
	return cols
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Markdown renders the report, and a comparison when one or more against runs
// are given.
func (r Report) Markdown(against ...Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Run %s of %s\n\n", r.Run, r.Book)
	fmt.Fprintf(&b, "- Canon %s, packet format %d, made %s\n", short(r.Canon), r.Format, r.Created)
	fmt.Fprintf(&b, "- Writer: %s\n", r.Writer)
	if len(r.Checkers) > 0 {
		fmt.Fprintf(&b, "- Checkers: %s\n", strings.Join(r.Checkers, ", "))
	}
	cols := r.checkerColumns()
	b.WriteString("\n## Scenes\n\nFindings are e(rrors), w(arnings) and n(otes); dropped findings quoted prose that is not there, and count against the checker. Canon gaps count canon_fix and packet verdicts, writer misses count prompt verdicts, and outside latitude is their sum.\n\n")
	b.WriteString("| Scene | Words | Target | Inventions | Unanchored | Untriaged | Canon gaps | Writer misses | Outside latitude |")
	for _, c := range cols {
		b.WriteString(" " + c + " |")
	}
	b.WriteString("\n|" + strings.Repeat(" --- |", 9+len(cols)) + "\n")
	row := func(x Row, label string) {
		words := fmt.Sprint(x.Words)
		if label == "" && !x.Written {
			words = "not written"
		}
		if label == "" {
			label = x.Scene
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %d | %d | %d | %d | %d |", label, words, dash(x.Target), x.Inventions, x.Unanchored, x.Untriaged, x.CanonGaps, x.WriterMisses, x.Outside)
		for _, c := range cols {
			b.WriteString(" " + x.Findings[c].String() + " |")
		}
		b.WriteString("\n")
	}
	for _, x := range r.Rows {
		row(x, "")
	}
	row(r.Total, "**Total**")

	var polished []Row
	for _, x := range r.Rows {
		if x.Polish != nil {
			polished = append(polished, x)
		}
	}
	if len(polished) > 0 {
		tics := []string{canon.TicFigure, canon.TicLanding, canon.TicExplained, canon.TicTriplet, canon.TicHedge, canon.TicBeat}
		b.WriteString("\n## Polish\n\nRates per thousand words, except dialogue_beat (share of dialogue paragraphs); ! marks a rate over its register's budget, and – a tic not marked in this run.\n\n| Scene | Register |")
		for _, t := range tics {
			b.WriteString(" " + t + " |")
		}
		b.WriteString("\n|" + strings.Repeat(" --- |", 2+len(tics)) + "\n")
		for _, x := range polished {
			fmt.Fprintf(&b, "| %s | %s |", x.Scene, x.Polish.Register)
			for _, t := range tics {
				rate, ok := x.Polish.Rates[t]
				switch {
				case !ok:
					b.WriteString(" – |")
				case contains(x.Polish.Over, t):
					fmt.Fprintf(&b, " %g ! |", rate)
				default:
					fmt.Fprintf(&b, " %g |", rate)
				}
			}
			b.WriteString("\n")
		}
	}

	if len(r.TriageProblems) > 0 {
		b.WriteString("\n## Triage problems\n\n")
		for _, p := range r.TriageProblems {
			b.WriteString("- " + p + "\n")
		}
	}

	if len(r.Cost) > 0 {
		b.WriteString("\n## Cost by role\n\n| Role | Calls | Input tokens | Output tokens | Cost |\n| --- | --- | --- | --- | --- |\n")
		for _, c := range r.Cost {
			fmt.Fprintf(&b, "| %s | %d | %d | %d | %s |\n", c.Role, c.Calls, c.Input, c.Output, money(c.CostUSD))
		}
	}

	switch len(against) {
	case 1:
		r.compare(&b, against[0])
	default:
		if len(against) > 1 {
			r.compareMany(&b, against)
		}
	}
	return b.String()
}

func dash(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

func sumFindings(x Row) Counts {
	var c Counts
	for _, f := range x.Findings {
		c.add(f)
	}
	return c
}

func (r Report) compare(b *strings.Builder, o Report) {
	fmt.Fprintf(b, "\n## Compared with run %s\n\n", o.Run)
	fmt.Fprintf(b, "- That run: writer %s, canon %s\n", o.Writer, short(o.Canon))
	if o.Canon != r.Canon {
		b.WriteString("- The runs used different canon commits, so differences may come from canon changes as well as the writer.\n")
	}
	b.WriteString("\nEach cell is that run → this run.\n\n| Scene | Words | Inventions | Untriaged | Canon gaps | Writer misses | Outside latitude | Errors | Warnings |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	theirs := map[string]Row{}
	for _, x := range o.Rows {
		theirs[x.Scene] = x
	}
	arrow := func(a, b int) string {
		if a == b {
			return fmt.Sprint(a)
		}
		return fmt.Sprintf("%d → %d", a, b)
	}
	var totX, totY Row
	var totFX, totFY Counts
	for _, x := range r.Rows {
		y, ok := theirs[x.Scene]
		if !ok || !x.Written || !y.Written {
			continue
		}
		fx, fy := sumFindings(x), sumFindings(y)
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %s | %s | %s | %s |\n", x.Scene,
			arrow(y.Words, x.Words), arrow(y.Inventions, x.Inventions), arrow(y.Untriaged, x.Untriaged),
			arrow(y.CanonGaps, x.CanonGaps), arrow(y.WriterMisses, x.WriterMisses), arrow(y.Outside, x.Outside),
			arrow(fy.Errors, fx.Errors), arrow(fy.Warnings, fx.Warnings))
		totX.Words += x.Words
		totY.Words += y.Words
		totX.Inventions += x.Inventions
		totY.Inventions += y.Inventions
		totX.Untriaged += x.Untriaged
		totY.Untriaged += y.Untriaged
		totX.CanonGaps += x.CanonGaps
		totY.CanonGaps += y.CanonGaps
		totX.WriterMisses += x.WriterMisses
		totY.WriterMisses += y.WriterMisses
		totX.Outside += x.Outside
		totY.Outside += y.Outside
		totFX.add(fx)
		totFY.add(fy)
	}
	fmt.Fprintf(b, "| **Total** | %s | %s | %s | %s | %s | %s | %s | %s |\n",
		arrow(totY.Words, totX.Words), arrow(totY.Inventions, totX.Inventions), arrow(totY.Untriaged, totX.Untriaged),
		arrow(totY.CanonGaps, totX.CanonGaps), arrow(totY.WriterMisses, totX.WriterMisses), arrow(totY.Outside, totX.Outside),
		arrow(totFY.Errors, totFX.Errors), arrow(totFY.Warnings, totFX.Warnings))
}

func (r Report) compareMany(b *strings.Builder, others []Report) {
	runs := make([]Report, 0, 1+len(others))
	runs = append(runs, r)
	runs = append(runs, others...)

	b.WriteString("\n## Compared across runs\n\n")
	sameCanon := true
	for _, run := range runs {
		fmt.Fprintf(b, "- %s: writer %s, canon %s\n", run.Run, run.Writer, short(run.Canon))
		if run.Canon != r.Canon {
			sameCanon = false
		}
	}
	if !sameCanon {
		b.WriteString("- The runs used different canon commits, so differences may come from canon changes as well as the writer.\n")
	}

	// Collect scenes in order, preserving the primary run's order first.
	var scenes []string
	seen := map[string]bool{}
	targets := map[string]string{}
	byRun := make([]map[string]Row, len(runs))
	for i, run := range runs {
		byRun[i] = map[string]Row{}
		for _, row := range run.Rows {
			byRun[i][row.Scene] = row
			if !seen[row.Scene] {
				seen[row.Scene] = true
				scenes = append(scenes, row.Scene)
			}
			if targets[row.Scene] == "" && row.Target != "" {
				targets[row.Scene] = row.Target
			}
		}
	}

	type measure struct {
		title  string
		target bool
		value  func(Row) int
	}
	measures := []measure{
		{title: "Words", target: true, value: func(x Row) int { return x.Words }},
		{title: "Inventions", value: func(x Row) int { return x.Inventions }},
		{title: "Canon gaps", value: func(x Row) int { return x.CanonGaps }},
		{title: "Writer misses", value: func(x Row) int { return x.WriterMisses }},
		{title: "Outside latitude", value: func(x Row) int { return x.Outside }},
		{title: "Errors", value: func(x Row) int { return sumFindings(x).Errors }},
		{title: "Warnings", value: func(x Row) int { return sumFindings(x).Warnings }},
	}

	for _, m := range measures {
		fmt.Fprintf(b, "\n### %s\n\n| Scene |", m.title)
		extraCols := 1
		if m.target {
			b.WriteString(" Target |")
			extraCols = 2
		}
		for _, run := range runs {
			fmt.Fprintf(b, " %s |", run.Run)
		}
		b.WriteString("\n|" + strings.Repeat(" --- |", extraCols+len(runs)) + "\n")

		totals := make([]int, len(runs))
		for _, sc := range scenes {
			fmt.Fprintf(b, "| %s |", sc)
			if m.target {
				fmt.Fprintf(b, " %s |", dash(targets[sc]))
			}
			for i := range runs {
				row, ok := byRun[i][sc]
				if !ok || !row.Written {
					b.WriteString(" – |")
					continue
				}
				v := m.value(row)
				totals[i] += v
				fmt.Fprintf(b, " %d |", v)
			}
			b.WriteString("\n")
		}
		b.WriteString("| **Total** |")
		if m.target {
			b.WriteString(" – |")
		}
		for _, t := range totals {
			fmt.Fprintf(b, " %d |", t)
		}
		b.WriteString("\n")
	}
}
