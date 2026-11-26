// Package diag holds the finding record that canon loading, lint and state
// derivation all report in.
package diag

import (
	"fmt"
	"sort"
)

// Severity orders findings. A canon with any error is refused by compile.
type Severity int

const (
	Info Severity = iota
	Warning
	Error
)

func (s Severity) String() string {
	switch s {
	case Error:
		return "error"
	case Warning:
		return "warning"
	default:
		return "info"
	}
}

// ParseSeverity reads a severity name as printed by String.
func ParseSeverity(name string) (Severity, error) {
	switch name {
	case "error":
		return Error, nil
	case "warning":
		return Warning, nil
	case "info":
		return Info, nil
	}
	return Info, fmt.Errorf("unknown severity %q (want info, warning or error)", name)
}

// MarshalText makes severities print by name in JSON.
func (s Severity) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// Finding is one lint result. Code is stable and never reused; Message is for
// people and may change.
type Finding struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Path     string   `json:"path,omitempty"`
	Line     int      `json:"line,omitempty"`
	ID       string   `json:"id,omitempty"`
	Message  string   `json:"message"`
}

func (f Finding) String() string {
	loc := f.Path
	if loc == "" {
		loc = "(book)"
	}
	if f.Line > 0 {
		loc = fmt.Sprintf("%s:%d", loc, f.Line)
	}
	return fmt.Sprintf("%s: %s %s: %s", loc, f.Severity, f.Code, f.Message)
}

// List collects findings.
type List []Finding

// Add appends a finding.
func (l *List) Add(sev Severity, code, path string, line int, id, format string, args ...any) {
	*l = append(*l, Finding{Code: code, Severity: sev, Path: path, Line: line, ID: id, Message: fmt.Sprintf(format, args...)})
}

// Sort orders findings by path and line, keeping the order they were found in
// otherwise, so output is deterministic.
func Sort(findings []Finding) {
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Path != findings[j].Path {
			return findings[i].Path < findings[j].Path
		}
		return findings[i].Line < findings[j].Line
	})
}

// Count tallies findings by severity.
func Count(findings []Finding) map[string]int {
	counts := map[string]int{"error": 0, "warning": 0, "info": 0}
	for _, f := range findings {
		counts[f.Severity.String()]++
	}
	return counts
}

// Worst returns the highest severity present, and false when there are none.
func Worst(findings []Finding) (Severity, bool) {
	worst, any := Info, false
	for _, f := range findings {
		if !any || f.Severity > worst {
			worst, any = f.Severity, true
		}
	}
	return worst, any
}
