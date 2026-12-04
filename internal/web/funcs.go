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
	"clock": clock,
	"term": func(word string) template.HTML {
		key := strings.ToLower(word)
		help, ok := glossary[key]
		if !ok {
			help = glossary[strings.TrimSuffix(key, "s")]
		}
		if help == "" {
			return template.HTML(template.HTMLEscapeString(word))
		}
		return template.HTML(`<abbr class="term" title="` + template.HTMLEscapeString(help) + `">` + template.HTMLEscapeString(word) + `</abbr>`)
	},
	"levels": func() []service.Level { return service.Levels },
	"roundState": func(state string) string {
		switch state {
		case service.RoundWaiting:
			return "waiting for answers"
		case service.RoundAnswered:
			return "answered"
		case service.RoundUsed:
			return "answered and used"
		}
		return state
	},
	"percent": func(a, b int) int {
		if b == 0 {
			return 0
		}
		return a * 100 / b
	},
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

// glossary explains the tool's words to someone who does not know it, one
// place for every page.
var glossary = map[string]string{
	"brief":            "What the writer model is given for a scene: compiled from the plan by code, never written by hand. Also called the packet.",
	"packet":           "What the writer model is given for a scene: compiled from the plan by code, never written by hand. Also called the brief.",
	"invention":        "Something the writer made up because the plan did not say it. Each one is a possible gap in the plan.",
	"latitude":         "What a scene's plan lets the writer vary freely, such as dialogue wording. An invention inside it is fine.",
	"finding":          "Something a checker found in the prose: an error, a warning or a note, quoting the passage.",
	"triage":           "Giving each invention a verdict: allowed by the scene's latitude, fixed in the plan, or a fault of the brief or the writer's instructions.",
	"verdict":          "What was decided about an invention: allowed, fixed in the plan, the brief left it out, or the writer's instructions.",
	"run":              "One pass of a writer model over some scenes, from one version of the plan, with everything it wrote and what the checkers found.",
	"polish":           "Habits of decorative prose (figures, landing lines, explained feelings, triplets, hedges, dialogue beats), counted against a budget per kind of scene.",
	"unanchored":       "Inventions whose quoted passage is not in the prose, so they cannot be shown where they are.",
	"outside latitude": "Inventions with a verdict other than allowed: gaps the plan had. The plan is ready when runs stop producing them.",
	"canon":            "The plan: the world, characters, timeline and scenes, kept in their own repository. It is the final say on what is true.",
}
