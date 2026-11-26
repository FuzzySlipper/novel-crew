package check

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"novel-crew/internal/canon"
)

// Mark is one sentence marked for a polish tic.
type Mark struct {
	Tic     string `yaml:"tic" json:"tic"`
	Passage string `yaml:"passage" json:"passage"`
}

// Tics marked by a model (figurative language needs judgement).
var ModelTics = []string{canon.TicFigure, canon.TicLanding, canon.TicExplained}

var paragraphBreak = regexp.MustCompile(`\n[ \t]*\n`)

func paragraphs(prose string) []string {
	var out []string
	for _, p := range paragraphBreak.Split(prose, -1) {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return out
}

// sentenceAt returns the sentence of text around [i, j), trimmed.
func sentenceAt(text string, i, j int) string {
	start := strings.LastIndexAny(text[:i], ".!?\n") + 1
	end := len(text)
	if k := strings.IndexAny(text[j:], ".!?\n"); k >= 0 {
		end = j + k + 1
		// keep a closing quote that follows the stop
		for end < len(text) && strings.ContainsRune(`"”’'`, rune(text[end])) {
			end++
		}
	}
	return strings.TrimSpace(text[start:end])
}

const determiner = `(?:the|a|an|his|her|their|its|my|our|your|this|that|every|each)`

var triplet = regexp.MustCompile(`(?i)\b(` + determiner + `)\s+[^,;:.!?"“”]{1,40}?,\s+(` + determiner + `)\s+[^,;:.!?"“”]{1,40}?,?\s+and\s+(` + determiner + `)\s+[\p{L}'’-]+`)

var hedge = regexp.MustCompile(`(?i)\bsomething like\b|\b(?:the|a|some) (?:kind|sort) of\b`)

func sameDeterminer(a, b, c string) bool {
	norm := func(s string) string {
		s = strings.ToLower(s)
		if s == "an" {
			return "a"
		}
		return s
	}
	return norm(a) == norm(b) && norm(b) == norm(c)
}

var quoted = regexp.MustCompile(`"[^"]*"|“[^”]*”`)

var tagWords = map[string]bool{
	"said": true, "says": true, "asked": true, "asks": true, "replied": true, "answered": true, "called": true,
	"whispered": true, "muttered": true, "shouted": true, "added": true, "went": true, "on": true,
	"he": true, "she": true, "they": true, "i": true, "we": true, "you": true, "it": true, "and": true, "then": true,
}

// dialogueBeat returns the action attached to a paragraph of dialogue, if
// it has more than a speech tag: the longest stretch of narration in it.
func dialogueBeat(p string) (string, bool) {
	if !quoted.MatchString(p) {
		return "", false
	}
	segments := quoted.Split(p, -1)
	longest, content := "", 0
	for _, seg := range segments {
		for _, w := range strings.FieldsFunc(seg, func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' && r != '’' }) {
			if !tagWords[strings.ToLower(w)] && !unicode.IsUpper([]rune(w)[0]) {
				content++
			}
		}
		if t := strings.Trim(seg, " \t\n,.;:—–-"); len(t) > len(longest) {
			longest = t
		}
	}
	return longest, content >= 3
}

// CodeMarks marks what code can count: triplets with a repeated
// determiner, hedged comparisons, and dialogue with an action attached. It
// also returns how many paragraphs have dialogue.
func CodeMarks(prose string) (marks []Mark, dialogue int) {
	for _, m := range triplet.FindAllStringSubmatchIndex(prose, -1) {
		a, b, c := prose[m[2]:m[3]], prose[m[4]:m[5]], prose[m[6]:m[7]]
		if sameDeterminer(a, b, c) {
			marks = append(marks, Mark{Tic: canon.TicTriplet, Passage: sentenceAt(prose, m[0], m[1])})
		}
	}
	for _, m := range hedge.FindAllStringIndex(prose, -1) {
		marks = append(marks, Mark{Tic: canon.TicHedge, Passage: sentenceAt(prose, m[0], m[1])})
	}
	for _, p := range paragraphs(prose) {
		if !quoted.MatchString(p) {
			continue
		}
		dialogue++
		if beat, ok := dialogueBeat(p); ok {
			marks = append(marks, Mark{Tic: canon.TicBeat, Passage: beat})
		}
	}
	return marks, dialogue
}

// PolishStats are one scene's polish counts against its register's budget.
type PolishStats struct {
	Register           string             `yaml:"register" json:"register"`
	Words              int                `yaml:"words" json:"words"`
	DialogueParagraphs int                `yaml:"dialogue_paragraphs" json:"dialogue_paragraphs"`
	ModelMarks         bool               `yaml:"model_marks" json:"model_marks"`
	Counts             map[string]int     `yaml:"counts" json:"counts"`
	Rates              map[string]float64 `yaml:"rates" json:"rates"`
	Budget             map[string]float64 `yaml:"budget,omitempty" json:"budget,omitempty"`
	Over               []string           `yaml:"over,omitempty" json:"over,omitempty"`
	Marks              []Mark             `yaml:"marks" json:"marks"`
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

// Polish counts marks against the register's budget: rates per thousand
// words, except dialogue beats, which are a share of dialogue paragraphs.
// Every mark of a tic over budget becomes a finding. modelMarks says
// whether the figurative tics were marked at all.
func Polish(s Scene, marks []Mark, dialogue int, modelMarks bool) (PolishStats, []Finding) {
	st := PolishStats{Words: Words(s.Prose), DialogueParagraphs: dialogue, ModelMarks: modelMarks, Counts: map[string]int{}, Rates: map[string]float64{}, Marks: marks}
	if st.Marks == nil {
		st.Marks = []Mark{}
	}
	if s.Spec != nil {
		st.Register = s.Spec.Register
	}
	tics := []string{canon.TicTriplet, canon.TicHedge, canon.TicBeat}
	if modelMarks {
		tics = append(tics, ModelTics...)
	}
	sort.Strings(tics)
	for _, t := range tics {
		st.Counts[t] = 0
	}
	for _, m := range marks {
		st.Counts[m.Tic]++
	}
	for _, t := range tics {
		n := float64(st.Counts[t])
		switch {
		case t == canon.TicBeat && dialogue > 0:
			st.Rates[t] = round2(n / float64(dialogue))
		case t == canon.TicBeat:
			st.Rates[t] = 0
		case st.Words > 0:
			st.Rates[t] = round2(n * 1000 / float64(st.Words))
		}
	}
	if s.Style != nil {
		st.Budget = s.Style.Budgets[st.Register]
	}
	var findings []Finding
	for _, t := range tics {
		limit, ok := st.Budget[t]
		if !ok || st.Rates[t] <= limit {
			continue
		}
		st.Over = append(st.Over, t)
		rule := fmt.Sprintf("%s register: at most %g %s per thousand words.", st.Register, limit, canon.TicNames[t])
		detail := fmt.Sprintf("This scene has %g per thousand words (%d marked).", st.Rates[t], st.Counts[t])
		if t == canon.TicBeat {
			rule = fmt.Sprintf("%s register: at most %g of dialogue paragraphs with an action attached.", st.Register, limit)
			detail = fmt.Sprintf("This scene has %g (%d of %d).", st.Rates[t], st.Counts[t], dialogue)
		}
		for _, m := range marks {
			if m.Tic == t {
				findings = append(findings, Finding{Severity: "warning", Passage: m.Passage, Rule: rule, Page: styleID(s), Detail: detail})
			}
		}
	}
	return st, findings
}

func styleID(s Scene) string {
	if s.Style != nil {
		return s.Style.ID
	}
	return "style"
}
