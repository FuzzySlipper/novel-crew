package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/activity"
)

// Involvement levels: how much a person wants to be asked. Some set the
// story up and let it run; others want to write it with the agents, back and
// forth. Agents take their lead from it (Patch, 2026-12-04).
const (
	HandsOff   = "hands-off"
	Milestones = "milestones"
	Together   = "together"
)

// Level is one involvement level: its name, what it means to the person,
// and what it asks of the agents.
type Level struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Help     string `json:"help"`
	Guidance string `json:"guidance"`
}

// Levels are the involvement levels, from least to most asked.
var Levels = []Level{
	{Name: HandsOff, Label: "Set it and let it go",
		Help: "You set the story up and the agents take it from there. They ask only when they cannot go on without you, and tell you what they decided.",
		Guidance: "Decide what you can yourself, and say why in the canon commit. Ask only what blocks the build and cannot be worked out from canon or earlier answers, in as few rounds as you can. " +
			"Never ask to confirm a decision you can make."},
	{Name: Milestones, Label: "Check in at milestones",
		Help: "The agents decide the details, and ask before the big decisions: the cast, the outline, the ending, and whatever a run shows the plan got wrong.",
		Guidance: "Decide details yourself. Ask before choices that shape the book: new major characters, the outline and its turns, the ending, and changes to the premise or the style; " +
			"offer the options with your recommendation, and gather questions into one round at each of those points."},
	{Name: Together, Label: "Write it together",
		Help: "Back and forth as the book takes shape: the agents offer options and drafts and check in often.",
		Guidance: "Treat the person as your co-writer. Before deciding anything a reader would notice, offer two or three options with your recommendation. " +
			"Ask small rounds often, and wait for the answer before building on a choice."},
}

// DefaultInvolvement is the level agents follow until a person sets one.
const DefaultInvolvement = Milestones

// LevelOf finds a level by name or label, or by the interview v1 answers.
func LevelOf(s string) (Level, bool) {
	s = strings.TrimSpace(s)
	alias := map[string]string{"Only the big things": HandsOff, "Now and then": Milestones, "Often": Together}
	if name, ok := alias[s]; ok {
		s = name
	}
	for _, l := range Levels {
		if strings.EqualFold(s, l.Name) || strings.EqualFold(s, l.Label) {
			return l, true
		}
	}
	return Level{}, false
}

// Involvement is how much the people on a book want to be asked.
type Involvement struct {
	Level
	// Set is false while the level is the default.
	Set bool   `json:"set"`
	By  string `json:"by,omitempty"`
	At  string `json:"at,omitempty"`
}

type preferences struct {
	Involvement string `yaml:"involvement"`
	By          string `yaml:"by"`
	At          string `yaml:"at"`
}

const preferencesFile = "preferences.yml"

// Involvement reads a book's involvement level, or the default.
func (s *Service) Involvement(bookName string) (Involvement, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return Involvement{}, err
	}
	def, _ := LevelOf(DefaultInvolvement)
	data, err := s.deps.Books(book).ReadFile(preferencesFile)
	if errors.Is(err, os.ErrNotExist) {
		return Involvement{Level: def}, nil
	}
	if err != nil {
		return Involvement{}, err
	}
	var p preferences
	if err := yaml.Unmarshal(data, &p); err != nil {
		return Involvement{}, fmt.Errorf("%s: %w", preferencesFile, err)
	}
	l, ok := LevelOf(p.Involvement)
	if !ok {
		return Involvement{Level: def}, nil
	}
	return Involvement{Level: l, Set: true, By: p.By, At: p.At}, nil
}

// SetInvolvement changes a book's involvement level.
func (s *Service) SetInvolvement(ctx context.Context, bookName, level string) (Involvement, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return Involvement{}, err
	}
	l, ok := LevelOf(level)
	if !ok {
		var names []string
		for _, l := range Levels {
			names = append(names, l.Name)
		}
		return Involvement{}, &UsageError{fmt.Sprintf("involvement is one of %s, not %q", strings.Join(names, ", "), level)}
	}
	if cur, err := s.Involvement(bookName); err == nil && cur.Set && cur.Name == l.Name {
		return cur, nil
	}
	p := preferences{Involvement: l.Name, By: s.actor(), At: s.deps.Clock().UTC().Format(time.RFC3339)}
	data, err := yaml.Marshal(p)
	if err != nil {
		return Involvement{}, err
	}
	ctx, op, owned := s.begin(ctx, book, "involvement", "", "setting how involved people want to be")
	if err := s.deps.Books(book).WriteFile(preferencesFile, data); err != nil {
		return Involvement{}, op.end(ctx, owned, "", err, "")
	}
	op.say(activity.Entry{Event: activity.InvolvementSet, Text: fmt.Sprintf("Set how involved to be: %s", l.Label)})
	return Involvement{Level: l, Set: true, By: p.By, At: p.At}, op.end(ctx, owned, "", nil, "")
}
