package web

import (
	"html/template"
	"regexp"
	"sort"
	"strings"
)

// Span marks a stretch of prose: a finding's, invention's or polish mark's
// passage.
type Span struct {
	Start, End int
	Class      string // CSS class for the kind of mark
	Label      string // shown on hover
	Target     string // the id of the item it belongs to on the page
}

const quoteMarks = "\"'“”‘’"

// Locate finds a passage in prose the way anchoring matches it: ignoring
// differences of whitespace, and quote marks at the passage's ends. It
// returns the byte range of the first match.
func Locate(prose, passage string) (int, int, bool) {
	words := strings.Fields(strings.Trim(strings.TrimSpace(passage), quoteMarks))
	if len(words) == 0 {
		return 0, 0, false
	}
	parts := make([]string, len(words))
	for i, w := range words {
		parts[i] = regexp.QuoteMeta(w)
	}
	re, err := regexp.Compile(strings.Join(parts, `\s+`))
	if err != nil {
		return 0, 0, false
	}
	loc := re.FindStringIndex(prose)
	if loc == nil {
		return 0, 0, false
	}
	return loc[0], loc[1], true
}

// Highlight renders prose as escaped text with each span wrapped in a mark
// carrying its classes, labels and targets. Spans may overlap.
func Highlight(prose string, spans []Span) template.HTML {
	cuts := map[int]bool{0: true, len(prose): true}
	for _, s := range spans {
		cuts[s.Start], cuts[s.End] = true, true
	}
	points := make([]int, 0, len(cuts))
	for p := range cuts {
		points = append(points, p)
	}
	sort.Ints(points)
	var b strings.Builder
	for i := 0; i+1 < len(points); i++ {
		from, to := points[i], points[i+1]
		text := template.HTMLEscapeString(prose[from:to])
		var classes, labels, targets []string
		for _, s := range spans {
			if s.Start <= from && to <= s.End {
				classes = append(classes, s.Class)
				labels = append(labels, s.Label)
				targets = append(targets, s.Target)
			}
		}
		if len(classes) == 0 {
			b.WriteString(text)
			continue
		}
		b.WriteString(`<mark class="` + template.HTMLEscapeString(strings.Join(unique(classes), " ")) +
			`" title="` + template.HTMLEscapeString(strings.Join(labels, "\n")) +
			`" data-targets="` + template.HTMLEscapeString(strings.Join(targets, " ")) + `">` + text + `</mark>`)
	}
	return template.HTML(b.String())
}

func unique(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
