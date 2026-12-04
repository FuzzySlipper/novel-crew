package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/activity"
)

// Note kinds.
var NoteKinds = []string{"wrong", "unclear", "tone", "more", "less", "idea"}

// NoteKindHelp says what each kind means, for the pages.
var NoteKindHelp = map[string]string{
	"wrong":   "This contradicts the story as it should be.",
	"unclear": "A reader would not follow this.",
	"tone":    "The register or voice is off.",
	"more":    "This needs more room or weight.",
	"less":    "This should be cut down or cut.",
	"idea":    "A suggestion to consider, not a correction.",
}

// Note states.
const (
	NoteOpen   = "open"
	NoteTaken  = "taken"
	NoteClosed = "closed"
)

// NoteOn is what a note is attached to: a passage of a run's prose, or a
// canon page (a scene, event, character, place or any other) by ID.
type NoteOn struct {
	Run     string `yaml:"run,omitempty" json:"run,omitempty"`
	Scene   string `yaml:"scene,omitempty" json:"scene,omitempty"`
	Passage string `yaml:"passage,omitempty" json:"passage,omitempty"`
	Page    string `yaml:"page,omitempty" json:"page,omitempty"`
}

// NoteClosed is how a note was answered.
type NoteAnswer struct {
	By     string `yaml:"by" json:"by"`
	At     string `yaml:"at" json:"at"`
	Said   string `yaml:"said" json:"said"`
	Commit string `yaml:"commit,omitempty" json:"commit,omitempty"`
	Run    string `yaml:"run,omitempty" json:"run,omitempty"`
}

// Note is a person's request about the story, for agents to answer. Notes
// live in the store, not canon: a note is not a fact in the story, and
// saving one must never touch a working tree an agent is editing.
type Note struct {
	ID      string      `yaml:"id" json:"id"`
	By      string      `yaml:"by" json:"by"`
	At      string      `yaml:"at" json:"at"`
	Kind    string      `yaml:"kind" json:"kind"`
	On      NoteOn      `yaml:"on" json:"on"`
	Canon   string      `yaml:"canon,omitempty" json:"canon,omitempty"` // canon HEAD when it was left
	Text    string      `yaml:"text" json:"text"`
	Status  string      `yaml:"status" json:"status"`
	TakenBy string      `yaml:"taken_by,omitempty" json:"taken_by,omitempty"`
	Closed  *NoteAnswer `yaml:"closed,omitempty" json:"closed,omitempty"`
}

// About says what a note is on, in words.
func (n Note) About() string {
	switch {
	case n.On.Passage != "":
		return fmt.Sprintf("%q in %s of run %s", n.On.Passage, n.On.Scene, n.On.Run)
	case n.On.Run != "" && n.On.Scene != "":
		return fmt.Sprintf("%s in run %s", n.On.Scene, n.On.Run)
	case n.On.Scene != "":
		return n.On.Scene
	case n.On.Page != "":
		return n.On.Page
	}
	return "the book"
}

// Concerns says whether a note is about a canon ID or scene.
func (n Note) Concerns(id string) bool {
	return n.On.Scene == id || n.On.Page == id
}

// NoteFilter picks notes. Empty fields match anything.
type NoteFilter struct {
	Open bool   // open or taken, not closed
	On   string // a scene or page ID
	Run  string
}

const notesDir = "notes"

// AddNote saves a new note, from the pages.
func (s *Service) AddNote(ctx context.Context, bookName string, n Note) (Note, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return Note{}, err
	}
	n.Kind, n.Text = strings.TrimSpace(n.Kind), strings.TrimSpace(n.Text)
	if !contains(NoteKinds, n.Kind) {
		return Note{}, &UsageError{fmt.Sprintf("a note's kind is one of %s, not %q", strings.Join(NoteKinds, ", "), n.Kind)}
	}
	if n.Text == "" {
		return Note{}, &UsageError{"a note needs words"}
	}
	if n.On == (NoteOn{}) {
		return Note{}, &UsageError{"a note must be on something: a passage, a scene or a page"}
	}
	if n.On.Run != "" {
		if _, err := readRun(s.deps.Books(book), bookName, n.On.Run); err != nil {
			return Note{}, err
		}
	}
	files := s.deps.Books(book)
	now := s.deps.Clock().UTC()
	names, err := files.ListFiles(notesDir)
	if err != nil {
		return Note{}, err
	}
	prefix := "n-" + now.Format("20060102") + "-"
	next := 1
	for _, name := range names {
		if num, ok := strings.CutPrefix(strings.TrimSuffix(name, ".yml"), prefix); ok {
			if k, err := strconv.Atoi(num); err == nil && k >= next {
				next = k + 1
			}
		}
	}
	n.ID = prefix + strconv.Itoa(next)
	n.By, n.At, n.Status = s.actor(), now.Format(time.RFC3339), NoteOpen
	n.TakenBy, n.Closed = "", nil
	if head, err := s.CanonHead(ctx, bookName); err == nil {
		n.Canon = head
	}
	ctx, op, owned := s.begin(ctx, book, "note", n.On.Run, "leaving a note")
	if err := s.saveNote(bookName, n); err != nil {
		return Note{}, op.end(ctx, owned, n.On.Run, err, "")
	}
	op.say(activity.Entry{Event: activity.Noted, Run: n.On.Run, Scene: n.On.Scene, Note: n.ID,
		Text: fmt.Sprintf("Left a note (%s) on %s: %s", n.Kind, n.About(), n.Text)})
	return n, op.end(ctx, owned, n.On.Run, nil, "")
}

func (s *Service) saveNote(bookName string, n Note) error {
	book, err := s.storeOf(bookName)
	if err != nil {
		return err
	}
	data, err := yaml.Marshal(n)
	if err != nil {
		return err
	}
	return s.deps.Books(book).WriteFile(notesDir+"/"+n.ID+".yml", data)
}

// Note reads one note.
func (s *Service) Note(bookName, id string) (Note, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return Note{}, err
	}
	if strings.ContainsAny(id, "/\\") || !strings.HasPrefix(id, "n-") {
		return Note{}, &UsageError{fmt.Sprintf("%q is not a note ID (n-date-number)", id)}
	}
	data, err := s.deps.Books(book).ReadFile(notesDir + "/" + id + ".yml")
	if errors.Is(err, os.ErrNotExist) {
		return Note{}, &UsageError{fmt.Sprintf("book %s has no note %s", bookName, id)}
	}
	if err != nil {
		return Note{}, err
	}
	var n Note
	if err := yaml.Unmarshal(data, &n); err != nil {
		return Note{}, fmt.Errorf("note %s: %w", id, err)
	}
	return n, nil
}

// Notes lists a book's notes, oldest first.
func (s *Service) Notes(bookName string, f NoteFilter) ([]Note, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return nil, err
	}
	names, err := s.deps.Books(book).ListFiles(notesDir)
	if err != nil {
		return nil, err
	}
	out := []Note{}
	for _, name := range names {
		id, ok := strings.CutSuffix(name, ".yml")
		if !ok {
			continue
		}
		n, err := s.Note(bookName, id)
		if err != nil {
			return nil, err
		}
		if (f.Open && n.Status == NoteClosed) || (f.On != "" && !n.Concerns(f.On)) || (f.Run != "" && n.On.Run != f.Run) {
			continue
		}
		out = append(out, n)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At < out[j].At
		}
		return noteNumber(out[i].ID) < noteNumber(out[j].ID)
	})
	return out, nil
}

func noteNumber(id string) int {
	n, _ := strconv.Atoi(id[strings.LastIndex(id, "-")+1:])
	return n
}

// TakeNote marks a note as being worked on by whoever runs this.
func (s *Service) TakeNote(ctx context.Context, bookName, id string) (Note, error) {
	n, err := s.Note(bookName, id)
	if err != nil {
		return Note{}, err
	}
	if n.Status == NoteClosed {
		return Note{}, &UsageError{fmt.Sprintf("note %s is already closed", id)}
	}
	book, _ := s.storeOf(bookName)
	n.Status, n.TakenBy = NoteTaken, s.actor()
	ctx, op, owned := s.begin(ctx, book, "notes", n.On.Run, "taking note "+id)
	if err := s.saveNote(bookName, n); err != nil {
		return Note{}, op.end(ctx, owned, n.On.Run, err, "")
	}
	op.say(activity.Entry{Event: activity.NoteTaken, Run: n.On.Run, Scene: n.On.Scene, Note: id, Text: fmt.Sprintf("Took note %s (%s on %s)", id, n.Kind, n.About())})
	return n, op.end(ctx, owned, n.On.Run, nil, "")
}

// CloseNote answers a note. A commit must be in canon and come after the
// canon the note was left on, as a canon fix's must; a run must exist.
func (s *Service) CloseNote(ctx context.Context, bookName, id string, answer NoteAnswer) (Note, error) {
	n, err := s.Note(bookName, id)
	if err != nil {
		return Note{}, err
	}
	if n.Status == NoteClosed {
		return Note{}, &UsageError{fmt.Sprintf("note %s is already closed, by %s", id, n.Closed.By)}
	}
	answer.Said = strings.TrimSpace(answer.Said)
	if answer.Said == "" {
		return Note{}, &UsageError{"closing a note needs --said: what was done about it"}
	}
	book, _ := s.storeOf(bookName)
	if answer.Commit != "" {
		if n.Canon == "" {
			return Note{}, &UsageError{fmt.Sprintf("note %s was left without a canon commit to check against", id)}
		}
		d := s.descends(ctx, bookName, n.Canon)
		if d == nil {
			return Note{}, &UsageError{"the canon keeps no history to check the commit against"}
		}
		ok, err := d(answer.Commit)
		if err != nil {
			return Note{}, &UsageError{err.Error()}
		}
		if !ok {
			return Note{}, &UsageError{fmt.Sprintf("commit %s does not come after the canon the note was left on (%s)", answer.Commit, shortRev(n.Canon))}
		}
	}
	if answer.Run != "" {
		if _, err := readRun(s.deps.Books(book), bookName, answer.Run); err != nil {
			return Note{}, err
		}
	}
	answer.By, answer.At = s.actor(), s.deps.Clock().UTC().Format(time.RFC3339)
	n.Status, n.Closed = NoteClosed, &answer
	ctx, op, owned := s.begin(ctx, book, "notes", n.On.Run, "closing note "+id)
	if err := s.saveNote(bookName, n); err != nil {
		return Note{}, op.end(ctx, owned, n.On.Run, err, "")
	}
	op.say(activity.Entry{Event: activity.NoteDone, Run: n.On.Run, Scene: n.On.Scene, Note: id, Text: fmt.Sprintf("Closed note %s: %s", id, answer.Said)})
	return n, op.end(ctx, owned, n.On.Run, nil, "")
}
