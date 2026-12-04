// Package service holds novelist's decisions: which book, which revision,
// what to check and what to report. The command only parses arguments and
// prints what this package returns.
package service

import (
	"context"
	"fmt"
	"sort"
	"time"

	"novel-crew/internal/bookstore"
	"novel-crew/internal/canon"
	"novel-crew/internal/config"
	"novel-crew/internal/diag"
	"novel-crew/internal/lint"
	"novel-crew/internal/model"
	"novel-crew/internal/state"
)

// CanonOpener returns the canon store for a book.
type CanonOpener func(book config.Book) canon.Store

// GitCanon opens each book's canon repository with git.
func GitCanon(book config.Book) canon.Store { return canon.GitStore{Dir: book.Canon} }

// BookStoreOpener returns a book's store: its packet cache and runs.
type BookStoreOpener func(book config.Book) bookstore.Store

// DirBookStore opens each book's store directory.
func DirBookStore(book config.Book) bookstore.Store { return bookstore.Dir{Root: book.Store} }

// RunnerFactory returns the model runner a role names.
type RunnerFactory func(name string) (model.Runner, error)

// HarnessRunners runs claude, codex, agy and dsh as processes.
func HarnessRunners(name string) (model.Runner, error) {
	switch name {
	case "claude":
		return model.Claude{Exec: model.SystemExec}, nil
	case "codex":
		return model.Codex{Exec: model.SystemExec}, nil
	case "agy":
		return model.Agy{Exec: model.SystemExec}, nil
	case "dsh":
		return model.Dsh{Exec: model.SystemExec}, nil
	}
	return nil, &UsageError{fmt.Sprintf("no runner named %q", name)}
}

// Deps is what a Service needs from outside.
type Deps struct {
	Canon   CanonOpener
	Books   BookStoreOpener
	Runners RunnerFactory
	Clock   func() time.Time
	// Actor is who the activity log says did the work: $NOVELIST_ACTOR for
	// the command, empty for "command line".
	Actor string
	// Host and PID identify the process, so the pages can tell an
	// operation still running from one whose process is gone.
	Host string
	PID  int
}

// Service runs novelist's commands against configured books.
type Service struct {
	cfg      config.Config
	deps     Deps
	progress func(Event)
}

// Event is one step of progress in a long operation (a run, a write, a
// check), for whoever is watching it.
type Event struct {
	// Run is set when the event names a run, such as the one just made.
	Run   string `json:"run,omitempty"`
	Scene string `json:"scene,omitempty"`
	Text  string `json:"text"`
}

// WithProgress returns a copy of the service that reports progress to f.
func (s *Service) WithProgress(f func(Event)) *Service {
	c := *s
	c.progress = f
	return &c
}

func (s *Service) note(e Event) {
	if s.progress != nil {
		s.progress(e)
	}
}

// New builds a Service.
func New(cfg config.Config, deps Deps) *Service {
	return &Service{cfg: cfg, deps: deps}
}

// book looks a configured book up; an unknown name is the caller's mistake.
func (s *Service) book(name string) (config.Book, error) {
	b, err := s.cfg.Book(name)
	if err != nil {
		return config.Book{}, &UsageError{err.Error()}
	}
	return b, nil
}

func (s *Service) lint(ctx context.Context, bookName, rev string) (lint.Result, error) {
	book, err := s.book(bookName)
	if err != nil {
		return lint.Result{}, err
	}
	snap, err := s.deps.Canon(book).Snapshot(ctx, rev)
	if err != nil {
		return lint.Result{}, err
	}
	return lint.Run(snap), nil
}

// LintReport is the outcome of novelist lint.
type LintReport struct {
	Book     string         `json:"book"`
	Canon    string         `json:"canon"`
	Counts   map[string]int `json:"counts"`
	Findings []diag.Finding `json:"findings"`
}

// Lint checks a book's canon at rev ("" for HEAD, canon.Worktree for the
// working tree).
func (s *Service) Lint(ctx context.Context, bookName, rev string) (LintReport, error) {
	res, err := s.lint(ctx, bookName, rev)
	if err != nil {
		return LintReport{}, err
	}
	findings := res.Findings
	if findings == nil {
		findings = []diag.Finding{}
	}
	return LintReport{Book: bookName, Canon: res.Book.Rev, Counts: diag.Count(findings), Findings: findings}, nil
}

// Entry is one value in a state report.
type Entry struct {
	ID    string `json:"id,omitempty"`
	Says  string `json:"says,omitempty"`
	Since string `json:"since"`
}

// StateReport is the outcome of novelist state.
type StateReport struct {
	Book      string `json:"book"`
	Canon     string `json:"canon"`
	Character string `json:"character"`
	// At is the scene or event asked about; Event is the event whose start the
	// state is taken at (the same, or the earliest event a scene shows).
	At    string `json:"at"`
	Event string `json:"event"`
	// Position is a scene's place in reading order, when At is a scene in
	// the outline.
	Position *canon.Position `json:"position,omitempty"`
	// TimelineIndex is the event's place on the timeline, from 1, of
	// TimelineLength; Period is its period's title.
	TimelineIndex  int     `json:"timeline_index"`
	TimelineLength int     `json:"timeline_length"`
	Period         string  `json:"period,omitempty"`
	Place          *Entry  `json:"place,omitempty"`
	Knows          []Entry `json:"knows"`
	Believes       []Entry `json:"believes"`
	Carries        []Entry `json:"carries"`
	Injuries       []Entry `json:"injuries"`
	Relationships  []Entry `json:"relationships"`
	Wants          *Entry  `json:"wants,omitempty"`
	Feels          *Entry  `json:"feels,omitempty"`
	DiedIn         string  `json:"died_in,omitempty"`
	// LintErrors counts the canon's lint errors: when there are any, the
	// state may be wrong.
	LintErrors int `json:"lint_errors"`
}

// State derives a character's state at the start of a scene or event.
func (s *Service) State(ctx context.Context, bookName, rev, character, at string) (StateReport, error) {
	res, err := s.lint(ctx, bookName, rev)
	if err != nil {
		return StateReport{}, err
	}
	d := res.Derivation
	c, err := d.At(character, at)
	if err != nil {
		return StateReport{}, err
	}
	event, _ := d.Resolve(at)
	b := res.Book
	idx, _ := d.Index(event)
	r := StateReport{
		Book: bookName, Canon: b.Rev, Character: character, At: at, Event: event,
		TimelineIndex: idx + 1, TimelineLength: len(d.Order), Period: b.Period[event],
		LintErrors: diag.Count(res.Findings)["error"],
		DiedIn:     c.DiedIn,
	}
	if pos, ok := b.Position[at]; ok {
		r.Position = &pos
	}
	if c.At.Value != "" {
		r.Place = &Entry{ID: c.At.Value, Says: pageTitle(b, c.At.Value), Since: c.At.Since}
	}
	r.Knows = entries(d, c.Knows, func(id string) string { return factSays(b, id) })
	r.Believes = entries(d, c.Believes, func(id string) string { return factSays(b, id) })
	r.Carries = entries(d, c.Carries, func(id string) string {
		if it, ok := b.Items[id]; ok {
			return it.Says
		}
		return ""
	})
	r.Injuries = sourcedEntries(d, c.Injuries)
	r.Relationships = sourcedEntries(d, c.Relationships)
	if c.Wants.Value != "" {
		r.Wants = &Entry{Says: c.Wants.Value, Since: c.Wants.Since}
	}
	if c.Feels.Value != "" {
		r.Feels = &Entry{Says: c.Feels.Value, Since: c.Feels.Since}
	}
	return r, nil
}

func pageTitle(b *canon.Book, id string) string {
	for _, p := range b.Pages {
		if p.ID == id {
			return p.Title
		}
	}
	return ""
}

func factSays(b *canon.Book, id string) string {
	if f, ok := b.Facts[id]; ok {
		return f.Says
	}
	return ""
}

// chronological sorts entries by when they were set, in story order, then by
// ID.
func chronological(d *state.Derivation, out []Entry) []Entry {
	rank := func(since string) int {
		if since == state.Start {
			return -1
		}
		i, _ := d.Index(since)
		return i
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := rank(out[i].Since), rank(out[j].Since)
		if ri != rj {
			return ri < rj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func entries(d *state.Derivation, m map[string]string, says func(string) string) []Entry {
	out := []Entry{}
	for id, since := range m {
		out = append(out, Entry{ID: id, Says: says(id), Since: since})
	}
	return chronological(d, out)
}

func sourcedEntries(d *state.Derivation, m map[string]state.Sourced) []Entry {
	out := []Entry{}
	for id, v := range m {
		out = append(out, Entry{ID: id, Says: v.Value, Since: v.Since})
	}
	return chronological(d, out)
}
