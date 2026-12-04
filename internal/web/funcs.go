package web

import (
	"fmt"
	"html/template"
	"strings"
	"time"

	"novel-crew/internal/canon"
	"novel-crew/internal/report"
	"novel-crew/internal/service"
	"novel-crew/internal/writer"
)

var funcs = template.FuncMap{
	"pair":  func(p, s any) map[string]any { return map[string]any{"P": p, "S": s} },
	"inc":   func(i int) int { return i + 1 },
	"minus": func(a, b int) int { return a - b },
	"short": func(rev string) string {
		if len(rev) > 12 && rev != canon.Worktree {
			return rev[:12]
		}
		return rev
	},
	"join": strings.Join,
	"dict": func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[fmt.Sprint(kv[i])] = kv[i+1]
		}
		return m
	},
	"clock":     clock,
	"noteKinds": func() []string { return service.NoteKinds },
	"noteHelp":  func(k string) string { return service.NoteKindHelp[k] },
	"parseTime": func(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t },
	"verdictWords": func(v string) string {
		if w, ok := map[string]string{"latitude": "allowed", "canon_fix": "fixed in the plan", "packet": "the brief left it out", "prompt": "the writer's instructions"}[v]; ok {
			return w
		}
		return v
	},
	"stages": func() []string { return service.Stages },
	"stageName": func(st string) string {
		return map[string]string{"plan": "Plan", "packet": "Brief", "written": "Written", "checked": "Checked", "triaged": "Verdicts", "settled": "Settled"}[st]
	},
	"stageHelp": func(st string) string { return stageHelp[st] },
	"ago":       func(t time.Time) string { return ago(time.Since(t)) },
	"dollars":   func(c float64) string { return fmt.Sprintf("$%.2f", c) },
	"lower":     strings.ToLower,
	"money": func(c *float64) string {
		if c == nil {
			return "unknown"
		}
		return fmt.Sprintf("$%.4f", *c)
	},
	"counts": func(c report.Counts) string { return c.String() },
	"words":  func(s string) int { return len(strings.Fields(s)) },
	"inv":    func(v any) writer.Invention { inv, _ := v.(writer.Invention); return inv },
	"has": func(list []string, s string) bool {
		for _, x := range list {
			if x == s {
				return true
			}
		}
		return false
	},
	"tics": func() []string {
		return []string{canon.TicFigure, canon.TicLanding, canon.TicExplained, canon.TicTriplet, canon.TicHedge, canon.TicBeat}
	},
	"rate": func(rates map[string]float64, tic string) string {
		r, ok := rates[tic]
		if !ok {
			return "–"
		}
		return fmt.Sprintf("%g", r)
	},
	"budget": func(budget map[string]float64, tic string) string {
		b, ok := budget[tic]
		if !ok {
			return ""
		}
		return fmt.Sprintf("%g", b)
	},
	"checkers": func(r report.Report) []string {
		cols := []string{"length", "polish"}
		for _, c := range []string{"spec", "continuity"} {
			if _, ok := r.Total.Findings[c]; ok {
				cols = append(cols, c)
				continue
			}
			for _, n := range r.CheckerNames {
				if n == c {
					cols = append(cols, c)
				}
			}
		}
		return cols
	},
	"rowFor": func(r report.Report, scene string) *report.Row {
		for i := range r.Rows {
			if r.Rows[i].Scene == scene {
				return &r.Rows[i]
			}
		}
		return nil
	},
	"sum": func(fs map[string]report.Counts) report.Counts {
		var c report.Counts
		for _, f := range fs {
			c.Errors += f.Errors
			c.Warnings += f.Warnings
			c.Notes += f.Notes
			c.Dropped += f.Dropped
		}
		return c
	},
}

// clock shows a time as people read it: the time alone today, else with
// the date.
func clock(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	t = t.Local()
	if y, m, d := time.Now().Date(); t.Year() == y && t.Month() == m && t.Day() == d {
		return t.Format("15:04")
	}
	if t.Year() == time.Now().Year() {
		return t.Format("Jan 2, 15:04")
	}
	return t.Format("Jan 2 2006, 15:04")
}

// ago says how long ago something was, roughly.
func ago(d time.Duration) string {
	switch {
	case d < 10*time.Second:
		return "just now"
	case d < time.Minute:
		return fmt.Sprintf("%d seconds ago", int(d.Seconds()))
	case d < 2*time.Minute:
		return "a minute ago"
	case d < time.Hour:
		return fmt.Sprintf("%d minutes ago", int(d.Minutes()))
	case d < 2*time.Hour:
		return "an hour ago"
	case d < 48*time.Hour:
		return fmt.Sprintf("%d hours ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}

// stageHelp explains each pipeline stage to someone who does not know the
// tool.
var stageHelp = map[string]string{
	"plan":    "The scene's plan in canon: who is there, what happens, what changes. Done when nothing in it contradicts the rest of the plan.",
	"packet":  "The brief the writer is given for this scene, compiled from the plan. It goes out of date when the plan changes after the scene was written.",
	"written": "The scene's prose, from the latest run that includes it.",
	"checked": "Checkers have read the prose against the plan, for length, polish, the plan's beats and continuity.",
	"triaged": "Every invention (something the writer made up) has a verdict: allowed, or a gap to fix in the plan.",
	"settled": "Nothing is left open: no invention outside what the scene allows, and no error finding without an answer.",
}
