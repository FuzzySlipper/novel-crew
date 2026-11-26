// Package writer holds what code decides about a writer call: the message it
// is sent (packet body and continuity tail), the shape its answer must have,
// and the continuity tail cut from the previous scene's prose.
package writer

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Kinds an invention may have.
var Kinds = map[string]bool{"name": true, "object": true, "place_detail": true, "motive": true, "event": true, "fact": true, "other": true}

// Invention is one ledger entry, numbered by code.
type Invention struct {
	ID         string `yaml:"id"`
	What       string `yaml:"what"`
	Kind       string `yaml:"kind"`
	Passage    string `yaml:"passage"`
	Why        string `yaml:"why"`
	Page       string `yaml:"page,omitempty"`
	Unanchored bool   `yaml:"unanchored,omitempty"`
}

// Output is a parsed answer.
type Output struct {
	Prose      string
	Inventions []Invention
}

// Unanchored counts inventions whose passage is not in the prose.
func (o Output) Unanchored() int {
	n := 0
	for _, inv := range o.Inventions {
		if inv.Unanchored {
			n++
		}
	}
	return n
}

// Tail is the continuity tail: the end of the previous scene in reading
// order, or why there is none.
type Tail struct {
	Text  string
	Scene string
	Run   string
	// None explains a missing tail.
	None string
}

// Message is the user message for one scene: the packet body and the tail.
func Message(packetBody string, tail Tail) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(packetBody, "\n"))
	b.WriteString(tailHeading)
	if tail.Text == "" {
		b.WriteString(tail.None + "\n")
		return b.String()
	}
	fmt.Fprintf(&b, "The last paragraphs of %s, as written in run %s. Carry on in this voice; do not repeat it.\n\n", tail.Scene, tail.Run)
	b.WriteString(tail.Text + "\n")
	return b.String()
}

// tailHeading starts the continuity tail in a message.
const tailHeading = "\n\n## The end of the previous scene\n\n"

// PacketOf returns the packet body from a stored writer message, without
// the continuity tail.
func PacketOf(message string) string {
	if i := strings.LastIndex(message, tailHeading); i >= 0 {
		return message[:i]
	}
	return message
}

// Retry is the message for a second attempt after an unusable answer.
func Retry(message string, problems []string) string {
	var b strings.Builder
	b.WriteString(message)
	b.WriteString("\n## Your previous answer could not be used\n\n")
	for _, p := range problems {
		b.WriteString("- " + p + "\n")
	}
	b.WriteString("\nWrite the scene again and answer in exactly the required shape: <prose>…</prose> then <inventions>…</inventions>, with nothing else.\n")
	return b.String()
}

var space = regexp.MustCompile(`\s+`)

func normalise(s string) string { return strings.TrimSpace(space.ReplaceAllString(s, " ")) }

// quoteMarks are trimmed from the ends of a passage before matching: writers
// often wrap a quoted sentence in its own quotes where the prose's quotation
// carries on.
const quoteMarks = "\"'“”‘’"

func anchored(flatProse, passage string) bool {
	p := strings.TrimSpace(strings.Trim(normalise(passage), quoteMarks))
	return p != "" && strings.Contains(flatProse, p)
}

// Parse reads an answer. It returns the problems that make the answer
// unusable; an invention whose passage is not in the prose is not one of
// them, but is marked Unanchored.
func Parse(answer string) (Output, []string) {
	var problems []string
	part := func(tag string) (inner string, start, end int, ok bool) {
		open, close := "<"+tag+">", "</"+tag+">"
		if n := strings.Count(answer, open); n != 1 {
			problems = append(problems, fmt.Sprintf("the answer must contain %s exactly once (found %d)", open, n))
			return "", 0, 0, false
		}
		if n := strings.Count(answer, close); n != 1 {
			problems = append(problems, fmt.Sprintf("the answer must contain %s exactly once (found %d)", close, n))
			return "", 0, 0, false
		}
		start = strings.Index(answer, open)
		end = strings.Index(answer, close) + len(close)
		if end < start {
			problems = append(problems, fmt.Sprintf("%s comes before %s", close, open))
			return "", 0, 0, false
		}
		return answer[start+len(open) : end-len(close)], start, end, true
	}
	prose, ps, pe, okP := part("prose")
	ledger, ls, le, okL := part("inventions")
	if !okP || !okL {
		return Output{}, problems
	}
	if ls < pe {
		problems = append(problems, "<inventions> must come after </prose>")
		return Output{}, problems
	}
	if outside := answer[:ps] + answer[pe:ls] + answer[le:]; strings.TrimSpace(outside) != "" {
		problems = append(problems, fmt.Sprintf("there is text outside the two parts: %q", clip(strings.TrimSpace(outside))))
	}
	out := Output{Prose: strings.TrimSpace(prose)}
	switch {
	case out.Prose == "":
		problems = append(problems, "the prose is empty")
	case strings.HasPrefix(out.Prose, "#"):
		problems = append(problems, "the prose starts with a heading; it must have no title or headings")
	}

	dec := yaml.NewDecoder(bytes.NewReader([]byte(ledger)))
	dec.KnownFields(true)
	var entries []struct {
		What    string `yaml:"what"`
		Kind    string `yaml:"kind"`
		Passage string `yaml:"passage"`
		Why     string `yaml:"why"`
		Page    string `yaml:"page"`
	}
	if strings.TrimSpace(ledger) == "" {
		problems = append(problems, "the inventions part is empty; write [] if there are none")
	} else if err := dec.Decode(&entries); err != nil {
		problems = append(problems, fmt.Sprintf("the inventions part is not a YAML list of entries: %v", err))
	}
	flat := normalise(out.Prose)
	for i, e := range entries {
		n := i + 1
		if e.What == "" || e.Passage == "" || e.Why == "" {
			problems = append(problems, fmt.Sprintf("invention %d needs what, passage and why", n))
		}
		if !Kinds[e.Kind] {
			problems = append(problems, fmt.Sprintf("invention %d has kind %q; use name, object, place_detail, motive, event, fact or other", n, e.Kind))
		}
		out.Inventions = append(out.Inventions, Invention{
			ID: fmt.Sprintf("inv-%d", n), What: e.What, Kind: e.Kind, Passage: e.Passage, Why: e.Why, Page: e.Page,
			Unanchored: e.Passage != "" && !anchored(flat, e.Passage),
		})
	}
	if len(problems) > 0 {
		return Output{}, problems
	}
	return out, nil
}

func clip(s string) string {
	if r := []rune(s); len(r) > 120 {
		return string(r[:120]) + "…"
	}
	return s
}

var paragraphBreak = regexp.MustCompile(`\n[ \t]*\n`)

// CutTail returns the last whole paragraphs of prose that fit in the given
// number of words, and always at least the last paragraph.
func CutTail(prose string, words int) string {
	var paras []string
	for _, p := range paragraphBreak.Split(strings.TrimSpace(prose), -1) {
		if p = strings.TrimSpace(p); p != "" {
			paras = append(paras, p)
		}
	}
	if len(paras) == 0 {
		return ""
	}
	start, count := len(paras)-1, len(strings.Fields(paras[len(paras)-1]))
	for start > 0 {
		next := len(strings.Fields(paras[start-1]))
		if count+next > words {
			break
		}
		count += next
		start--
	}
	return strings.Join(paras[start:], "\n\n")
}

// Ledger renders inventions for inventions/<scene>.yml.
func Ledger(inventions []Invention) []byte {
	if len(inventions) == 0 {
		return []byte("[]\n")
	}
	data, err := yaml.Marshal(inventions)
	if err != nil {
		panic(err) // plain strings and bools always marshal
	}
	return data
}

// Anchored reports whether a passage appears in prose, ignoring differences
// of whitespace and quote marks at the passage's ends.
func Anchored(prose, passage string) bool { return anchored(normalise(prose), passage) }
