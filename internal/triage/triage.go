// Package triage reads a scene's triage file, the verdicts people or seats
// give each invention, and checks what code can check about them.
package triage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/writer"
)

// Verdicts an invention may get.
const (
	CanonFix = "canon_fix" // canon now says it
	Latitude = "latitude"  // it falls within the scene's latitude
	Packet   = "packet"    // canon said it but the packet left it out
	Prompt   = "prompt"    // the packet said it, or it was not needed
)

var verdicts = map[string]bool{CanonFix: true, Latitude: true, Packet: true, Prompt: true}

// Verdict is one invention's triage.
type Verdict struct {
	Verdict    string `yaml:"verdict" json:"verdict"`
	Latitude   string `yaml:"latitude,omitempty" json:"latitude,omitempty"`
	Commit     string `yaml:"commit,omitempty" json:"commit,omitempty"`
	By         string `yaml:"by" json:"by"`
	ProposedBy string `yaml:"proposed_by,omitempty" json:"proposed_by,omitempty"`
}

// File is a triage file: invention ID to verdict.
type File map[string]Verdict

// Parse reads a triage file, rejecting unknown fields.
func Parse(data []byte) (File, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	f := File{}
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return f, nil
}

// Descends reports whether a commit exists and comes after the run's canon
// commit; nil when the canon keeps no history to ask.
type Descends func(commit string) (bool, error)

// Check returns the problems with a scene's triage: unknown inventions or
// verdicts, latitude verdicts that quote no clause of the scene's latitude,
// canon fixes that name no later commit, and verdicts nobody owns.
func Check(f File, inventions []writer.Invention, latitude []string, descends Descends) []string {
	known := map[string]bool{}
	for _, inv := range inventions {
		known[inv.ID] = true
	}
	clauses := map[string]bool{}
	for _, c := range latitude {
		clauses[norm(c)] = true
	}
	var problems []string
	ids := make([]string, 0, len(f))
	for id := range f {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		v := f[id]
		say := func(format string, args ...any) {
			problems = append(problems, id+": "+fmt.Sprintf(format, args...))
		}
		if !known[id] {
			say("there is no such invention")
		}
		if !verdicts[v.Verdict] {
			say("verdict %q is not canon_fix, latitude, packet or prompt", v.Verdict)
		}
		if v.By == "" {
			say("no one is named in by")
		}
		switch v.Verdict {
		case Latitude:
			if !clauses[norm(v.Latitude)] {
				say("latitude %q is not a clause of the scene's latitude %q; widen the latitude in canon or give another verdict", v.Latitude, latitude)
			}
		case CanonFix:
			switch {
			case v.Commit == "":
				say("a canon_fix names the commit that fixed it")
			case descends != nil:
				ok, err := descends(v.Commit)
				if err != nil {
					say("%v", err)
				} else if !ok {
					say("commit %s does not come after the run's canon commit", v.Commit)
				}
			}
		}
	}
	return problems
}

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
