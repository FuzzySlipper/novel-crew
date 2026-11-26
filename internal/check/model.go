package check

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"novel-crew/internal/model"
	"novel-crew/internal/writer"
)

// Role is a checker's model: its runner, model, settings and versioned
// prompt.
type Role struct {
	Name     string
	Prompt   string
	System   string
	Runner   model.Runner
	Model    string
	Settings map[string]string
}

// OnCall is told about every model call, for usage records.
type OnCall func(attempt int, resp model.Response, err error)

// Message is what a model checker is sent: the packet the writer worked
// from and the prose to check.
func Message(s Scene) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Scene %s.\n\n<packet>\n%s\n</packet>\n\n<prose>\n%s\n</prose>\n", s.ID, strings.TrimSpace(s.Packet), strings.TrimSpace(s.Prose))
	return b.String()
}

// tagged returns the inside of the only <tag>…</tag> in an answer, which
// must have nothing else but whitespace.
func tagged(answer, tag string) (string, []string) {
	open, close := "<"+tag+">", "</"+tag+">"
	if strings.Count(answer, open) != 1 || strings.Count(answer, close) != 1 {
		return "", []string{fmt.Sprintf("the answer must contain %s and %s exactly once", open, close)}
	}
	start, end := strings.Index(answer, open), strings.Index(answer, close)
	if end < start {
		return "", []string{fmt.Sprintf("%s comes before %s", close, open)}
	}
	if outside := answer[:start] + answer[end+len(close):]; strings.TrimSpace(outside) != "" {
		return "", []string{fmt.Sprintf("there is text outside %s…%s", open, close)}
	}
	return answer[start+len(open) : end], nil
}

func decodeStrict(inner string, into any) []string {
	dec := json.NewDecoder(bytes.NewReader([]byte(inner)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return []string{fmt.Sprintf("the answer is not the JSON array asked for: %v", err)}
	}
	return nil
}

// ask calls the role's model, retrying once when parse finds the answer
// unusable.
func ask(ctx context.Context, r Role, message string, parse func(string) []string, onCall OnCall) error {
	prompt := message
	for attempt := 1; attempt <= 2; attempt++ {
		resp, err := r.Runner.Run(ctx, model.Request{System: r.System, Prompt: prompt, Model: r.Model, Settings: r.Settings})
		onCall(attempt, resp, err)
		if err != nil {
			return err
		}
		problems := parse(resp.Text)
		if problems == nil {
			return nil
		}
		if attempt == 2 {
			return fmt.Errorf("the answer was unusable twice: %s", strings.Join(problems, "; "))
		}
		prompt = message + "\n## Your previous answer could not be used\n\n- " + strings.Join(problems, "\n- ") + "\n\nAnswer again in exactly the required shape, with nothing else.\n"
	}
	return nil
}

// ModelFindings asks a model checker (spec or continuity) for findings.
// Code numbers them, fills in the checker, prompt and page, and marks as
// dropped any whose passage is not in the prose.
func ModelFindings(ctx context.Context, r Role, s Scene, onCall OnCall) ([]Finding, error) {
	var findings []Finding
	parse := func(answer string) []string {
		inner, problems := tagged(answer, "findings")
		if problems != nil {
			return problems
		}
		var raw []struct {
			Severity string `json:"severity"`
			Passage  string `json:"passage"`
			Rule     string `json:"rule"`
			Page     string `json:"page"`
			Detail   string `json:"detail"`
		}
		if problems := decodeStrict(inner, &raw); problems != nil {
			return problems
		}
		findings = nil
		for i, f := range raw {
			if !Severities[f.Severity] {
				problems = append(problems, fmt.Sprintf("finding %d has severity %q; use error, warning or note", i+1, f.Severity))
			}
			if strings.TrimSpace(f.Rule) == "" {
				problems = append(problems, fmt.Sprintf("finding %d has no rule", i+1))
			}
			page := f.Page
			if page == "" {
				page = s.ID
			}
			findings = append(findings, Finding{
				Prompt: r.Prompt, Severity: f.Severity, Passage: f.Passage, Rule: f.Rule, Page: page, Detail: f.Detail,
				Dropped: f.Passage != "" && !writer.Anchored(s.Prose, f.Passage),
			})
		}
		return problems
	}
	if err := ask(ctx, r, Message(s), parse, onCall); err != nil {
		return nil, err
	}
	Number(r.Name, findings)
	return findings, nil
}

// ModelMarks asks the polish model to mark figurative tics. Marks whose
// passage is not in the prose are dropped and counted.
func ModelMarks(ctx context.Context, r Role, s Scene, onCall OnCall) (marks []Mark, dropped int, err error) {
	known := map[string]bool{}
	for _, t := range ModelTics {
		known[t] = true
	}
	parse := func(answer string) []string {
		inner, problems := tagged(answer, "marks")
		if problems != nil {
			return problems
		}
		var raw []Mark
		if problems := decodeStrict(inner, &raw); problems != nil {
			return problems
		}
		marks, dropped = nil, 0
		for i, m := range raw {
			if !known[m.Tic] {
				problems = append(problems, fmt.Sprintf("mark %d has tic %q; use %s", i+1, m.Tic, strings.Join(ModelTics, ", ")))
				continue
			}
			if !writer.Anchored(s.Prose, m.Passage) {
				dropped++
				continue
			}
			marks = append(marks, m)
		}
		return problems
	}
	if err := ask(ctx, r, Message(s), parse, onCall); err != nil {
		return nil, 0, err
	}
	return marks, dropped, nil
}
