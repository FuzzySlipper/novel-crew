package web

import (
	"fmt"
	"html/template"
	"strings"

	"novel-crew/internal/canon"
	"novel-crew/internal/report"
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
	"join":  strings.Join,
	"lower": strings.ToLower,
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
