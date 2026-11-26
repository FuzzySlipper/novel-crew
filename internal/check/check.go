// Package check holds the checkers: narrow questions asked of one scene's
// prose against its packet. Code answers what it can (length, countable
// polish tics); a cheap model answers the rest (spec, continuity, figurative
// polish), and code holds its answers to the prose.
package check

import (
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/canon"
)

// Severities a finding may have.
var Severities = map[string]bool{"error": true, "warning": true, "note": true}

// Finding is one checker's report of prose that breaks canon, the packet or
// a budget.
type Finding struct {
	ID       string `yaml:"id" json:"id"`
	Checker  string `yaml:"checker" json:"checker"`
	Prompt   string `yaml:"prompt,omitempty" json:"prompt,omitempty"`
	Severity string `yaml:"severity" json:"severity"`
	// Passage is quoted from the prose; empty for a whole-scene finding.
	Passage string `yaml:"passage" json:"passage"`
	// Rule is what canon, the packet or the budget says.
	Rule string `yaml:"rule" json:"rule"`
	// Page is the canon page the rule comes from, for routing.
	Page   string `yaml:"page" json:"page"`
	Detail string `yaml:"detail,omitempty" json:"detail,omitempty"`
	// Dropped marks a finding whose passage is not in the prose. It counts
	// against the checker, not the prose.
	Dropped bool `yaml:"dropped,omitempty" json:"dropped,omitempty"`
}

// Scene is what checkers are given for one written scene.
type Scene struct {
	ID    string
	Prose string
	// Packet is the compiled packet body the writer worked from (without
	// the continuity tail).
	Packet string
	Spec   *canon.Scene
	Style  *canon.Style
}

// Number gives a checker's findings their IDs, in order.
func Number(checker string, findings []Finding) {
	for i := range findings {
		findings[i].ID = fmt.Sprintf("%s-%d", checker, i+1)
		findings[i].Checker = checker
	}
}

// Merge replaces the findings of the given checkers in a scene's findings
// file with new ones, keeping the others, ordered by checker then ID.
func Merge(existing []byte, replaced []string, fresh []Finding) ([]byte, error) {
	var all []Finding
	if len(strings.TrimSpace(string(existing))) > 0 {
		if err := yaml.Unmarshal(existing, &all); err != nil {
			return nil, fmt.Errorf("existing findings: %w", err)
		}
	}
	drop := map[string]bool{}
	for _, c := range replaced {
		drop[c] = true
	}
	var out []Finding
	for _, f := range all {
		if !drop[f.Checker] {
			out = append(out, f)
		}
	}
	out = append(out, fresh...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Checker != out[j].Checker {
			return out[i].Checker < out[j].Checker
		}
		return idNumber(out[i].ID) < idNumber(out[j].ID)
	})
	if len(out) == 0 {
		return []byte("[]\n"), nil
	}
	return yaml.Marshal(out)
}

func idNumber(id string) int {
	var n int
	if i := strings.LastIndex(id, "-"); i >= 0 {
		fmt.Sscanf(id[i+1:], "%d", &n)
	}
	return n
}

// ParseFindings reads a findings file.
func ParseFindings(data []byte) ([]Finding, error) {
	var all []Finding
	if err := yaml.Unmarshal(data, &all); err != nil {
		return nil, err
	}
	return all, nil
}

// Words counts the words in prose.
func Words(prose string) int { return len(strings.Fields(prose)) }

// Length checks the prose against the scene's target length.
func Length(s Scene) []Finding {
	if s.Spec == nil || s.Spec.Length == nil {
		return nil
	}
	l := s.Spec.Length
	words := Words(s.Prose)
	rule := fmt.Sprintf("Length: %d words, give or take %d.", l.Words, l.Tolerance)
	var detail string
	switch {
	case words < l.Words-l.Tolerance:
		detail = fmt.Sprintf("The prose has %d words, %d short of the lowest allowed.", words, l.Words-l.Tolerance-words)
	case words > l.Words+l.Tolerance:
		detail = fmt.Sprintf("The prose has %d words, %d over the most allowed.", words, words-l.Words-l.Tolerance)
	default:
		return nil
	}
	f := []Finding{{Severity: "warning", Rule: rule, Page: s.ID, Detail: detail}}
	Number("length", f)
	return f
}
