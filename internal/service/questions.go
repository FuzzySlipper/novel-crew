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
	"novel-crew/prompts"
)

// Question kinds.
const (
	AskText    = "text"    // words
	AskChoice  = "choice"  // one option, and words beside it
	AskChoices = "choices" // any number of options, and words beside it
)

// Round states, decided by code from the answers.
const (
	RoundWaiting  = "waiting"
	RoundAnswered = "answered"
	RoundUsed     = "used"
)

// Question is one thing an agent asks a person.
type Question struct {
	ID      string   `yaml:"id" json:"id"`
	Section string   `yaml:"section,omitempty" json:"section,omitempty"`
	Text    string   `yaml:"text" json:"text"`
	Help    string   `yaml:"help,omitempty" json:"help,omitempty"`
	Kind    string   `yaml:"kind" json:"kind"`
	Options []string `yaml:"options,omitempty" json:"options,omitempty"`
	// Required questions cannot be passed.
	Required bool `yaml:"required,omitempty" json:"required,omitempty"`
	// Sets names a setting the answer sets: "involvement".
	Sets   string  `yaml:"sets,omitempty" json:"sets,omitempty"`
	On     NoteOn  `yaml:"on,omitempty" json:"on,omitempty"`
	Answer *Answer `yaml:"answer,omitempty" json:"answer,omitempty"`
	Used   *Used   `yaml:"used,omitempty" json:"used,omitempty"`
}

// Answer is a person's answer. A pass is an answer with nothing in it: the
// agent decides.
type Answer struct {
	By     string   `yaml:"by" json:"by"`
	At     string   `yaml:"at" json:"at"`
	Choice []string `yaml:"choice,omitempty" json:"choice,omitempty"`
	Text   string   `yaml:"text,omitempty" json:"text,omitempty"`
	Passed bool     `yaml:"passed,omitempty" json:"passed,omitempty"`
}

// Words says an answer in a line.
func (a Answer) Words() string {
	if a.Passed {
		return "(passed: the agent decides)"
	}
	parts := []string{}
	if len(a.Choice) > 0 {
		parts = append(parts, strings.Join(a.Choice, ", "))
	}
	if a.Text != "" {
		parts = append(parts, a.Text)
	}
	return strings.Join(parts, ": ")
}

// Chose says whether an answer picked an option.
func (a *Answer) Chose(option string) bool {
	return a != nil && contains(a.Choice, option)
}

// Used is what an agent did with an answer.
type Used struct {
	By     string `yaml:"by" json:"by"`
	At     string `yaml:"at" json:"at"`
	Said   string `yaml:"said" json:"said"`
	Commit string `yaml:"commit,omitempty" json:"commit,omitempty"`
}

// Round is questions asked together, with a line on why.
type Round struct {
	ID    string `yaml:"id" json:"id"`
	By    string `yaml:"by" json:"by"`
	At    string `yaml:"at" json:"at"`
	Title string `yaml:"title" json:"title"`
	Why   string `yaml:"why,omitempty" json:"why,omitempty"`
	// Interview names the interview version a round was asked from.
	Interview string     `yaml:"interview,omitempty" json:"interview,omitempty"`
	Canon     string     `yaml:"canon,omitempty" json:"canon,omitempty"` // canon HEAD when it was asked
	Questions []Question `yaml:"questions" json:"questions"`
}

// State is waiting while a question has no answer, answered when all have
// one (a pass counts), and used when every answer is used.
func (r Round) State() string {
	used := true
	for _, q := range r.Questions {
		if q.Answer == nil {
			return RoundWaiting
		}
		used = used && q.Used != nil
	}
	if used {
		return RoundUsed
	}
	return RoundAnswered
}

// Waiting counts the questions with no answer yet.
func (r Round) Waiting() int {
	n := 0
	for _, q := range r.Questions {
		if q.Answer == nil {
			n++
		}
	}
	return n
}

// fillSections puts a question without a section in the section of the
// question before it, as a round written section by section means.
func (r *Round) fillSections() {
	section := ""
	for i := range r.Questions {
		if r.Questions[i].Section == "" {
			r.Questions[i].Section = section
		}
		section = r.Questions[i].Section
	}
}

// Sections lists a round's sections in the order they first appear; a
// round without them has none.
func (r Round) Sections() []string {
	var out []string
	for _, q := range r.Questions {
		if q.Section != "" && !contains(out, q.Section) {
			out = append(out, q.Section)
		}
	}
	return out
}

// RoundSpec is a round as an agent asks it: what `ask --file` reads, and
// the interview's fixed first round.
type RoundSpec struct {
	Title     string         `yaml:"title"`
	Why       string         `yaml:"why"`
	Questions []QuestionSpec `yaml:"questions"`
}

// QuestionSpec is one question as an agent asks it.
type QuestionSpec struct {
	Section  string   `yaml:"section"`
	Text     string   `yaml:"text"`
	Help     string   `yaml:"help"`
	Kind     string   `yaml:"kind"`
	Options  []string `yaml:"options"`
	Required bool     `yaml:"required"`
	Sets     string   `yaml:"sets"`
	// On is what the question is about. A page that is a scene is moved
	// to Scene, so the scene's page lists it.
	On NoteOn `yaml:"on"`
}

// ParseRoundSpec reads a round from YAML, refusing fields it does not know.
func ParseRoundSpec(data []byte) (RoundSpec, error) {
	var spec RoundSpec
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&spec); err != nil {
		return RoundSpec{}, &UsageError{"a round of questions: " + err.Error()}
	}
	return spec, nil
}

// RoundFilter picks rounds. State is empty for any.
type RoundFilter struct {
	State string
}

const questionsDir = "questions"

// Ask asks a round of questions.
func (s *Service) Ask(ctx context.Context, bookName string, spec RoundSpec) (Round, error) {
	return s.ask(ctx, bookName, spec, "")
}

// Interview asks the interview's first round, from the fixed list kept with
// the prompts. A book has one interview.
func (s *Service) Interview(ctx context.Context, bookName string) (Round, error) {
	rounds, err := s.Rounds(bookName, RoundFilter{})
	if err != nil {
		return Round{}, err
	}
	for _, r := range rounds {
		if r.Interview != "" {
			return Round{}, &UsageError{fmt.Sprintf("book %s was already interviewed, in round %s", bookName, r.ID)}
		}
	}
	data, version, err := prompts.Interview()
	if err != nil {
		return Round{}, err
	}
	spec, err := ParseRoundSpec(data)
	if err != nil {
		return Round{}, err
	}
	return s.ask(ctx, bookName, spec, version)
}

func (s *Service) ask(ctx context.Context, bookName string, spec RoundSpec, interview string) (Round, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return Round{}, err
	}
	r := Round{Title: strings.TrimSpace(spec.Title), Why: strings.TrimSpace(spec.Why), Interview: interview}
	if len(spec.Questions) == 0 {
		return Round{}, &UsageError{"a round needs at least one question"}
	}
	store := s.deps.Books(book)
	for i, sq := range spec.Questions {
		q := Question{Section: strings.TrimSpace(sq.Section), Text: strings.TrimSpace(sq.Text), Help: strings.TrimSpace(sq.Help), Kind: sq.Kind, Required: sq.Required, Sets: sq.Sets, On: sq.On}
		if q.Kind == "" {
			q.Kind = AskText
		}
		for _, o := range sq.Options {
			if o = strings.TrimSpace(o); o != "" && !contains(q.Options, o) {
				q.Options = append(q.Options, o)
			}
		}
		where := fmt.Sprintf("question %d", i+1)
		switch {
		case q.Text == "":
			return Round{}, &UsageError{where + " has no text"}
		case q.Kind != AskText && q.Kind != AskChoice && q.Kind != AskChoices:
			return Round{}, &UsageError{fmt.Sprintf("%s: kind is text, choice or choices, not %q", where, q.Kind)}
		case q.Kind == AskText && len(q.Options) > 0:
			return Round{}, &UsageError{where + ": a text question has no options; make it a choice"}
		case q.Kind != AskText && len(q.Options) < 2:
			return Round{}, &UsageError{where + ": a choice needs at least two options"}
		case q.Sets != "" && q.Sets != "involvement":
			return Round{}, &UsageError{fmt.Sprintf("%s: the only setting a question can set is involvement, not %q", where, q.Sets)}
		case q.Sets == "involvement" && q.Kind != AskChoice:
			return Round{}, &UsageError{where + ": a question that sets involvement is a choice"}
		}
		if q.Sets == "involvement" {
			for _, o := range q.Options {
				if _, ok := LevelOf(o); !ok {
					return Round{}, &UsageError{fmt.Sprintf("%s: %q is not an involvement level", where, o)}
				}
			}
		}
		if q.On.Page != "" && q.On.Scene == "" {
			if head, err := s.lint(ctx, bookName, ""); err == nil {
				if _, ok := head.Book.Scenes[q.On.Page]; ok {
					q.On.Scene, q.On.Page = q.On.Page, ""
				}
			}
		}
		if q.On.Run != "" {
			if _, err := readRun(store, bookName, q.On.Run); err != nil {
				return Round{}, err
			}
		}
		r.Questions = append(r.Questions, q)
	}
	if r.Title == "" {
		if len(r.Questions) == 1 {
			r.Title = r.Questions[0].Text
		} else {
			return Round{}, &UsageError{"a round of several questions needs a title"}
		}
	}
	names, err := store.ListFiles(questionsDir)
	if err != nil {
		return Round{}, err
	}
	next := 1
	for _, name := range names {
		if k, ok := roundNumber(strings.TrimSuffix(name, ".yml")); ok && k >= next {
			next = k + 1
		}
	}
	r.fillSections()
	r.ID = "r" + strconv.Itoa(next)
	for i := range r.Questions {
		r.Questions[i].ID = fmt.Sprintf("%s-%d", r.ID, i+1)
	}
	r.By, r.At = s.actor(), s.deps.Clock().UTC().Format(time.RFC3339)
	if head, err := s.CanonHead(ctx, bookName); err == nil {
		r.Canon = head
	}
	ctx, op, owned := s.begin(ctx, book, "questions", "", "asking round "+r.ID)
	if err := s.saveRound(bookName, r); err != nil {
		return Round{}, op.end(ctx, owned, "", err, "")
	}
	what := "Asked " + plural(len(r.Questions), "question")
	if r.Interview != "" {
		what = "Started the interview: " + plural(len(r.Questions), "question")
	}
	op.say(activity.Entry{Event: activity.Asked, Question: r.ID, Text: fmt.Sprintf("%s in round %s, %s", what, r.ID, r.Title)})
	return r, op.end(ctx, owned, "", nil, "")
}

func roundNumber(id string) (int, bool) {
	rest, ok := strings.CutPrefix(id, "r")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	return n, err == nil && n > 0
}

func (s *Service) saveRound(bookName string, r Round) error {
	book, err := s.storeOf(bookName)
	if err != nil {
		return err
	}
	data, err := yaml.Marshal(r)
	if err != nil {
		return err
	}
	return s.deps.Books(book).WriteFile(questionsDir+"/"+r.ID+".yml", data)
}

// Round reads one round.
func (s *Service) Round(bookName, id string) (Round, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return Round{}, err
	}
	if _, ok := roundNumber(id); !ok {
		return Round{}, &UsageError{fmt.Sprintf("%q is not a round ID (r and a number)", id)}
	}
	data, err := s.deps.Books(book).ReadFile(questionsDir + "/" + id + ".yml")
	if errors.Is(err, os.ErrNotExist) {
		return Round{}, &UsageError{fmt.Sprintf("book %s has no round %s", bookName, id)}
	}
	if err != nil {
		return Round{}, err
	}
	var r Round
	if err := yaml.Unmarshal(data, &r); err != nil {
		return Round{}, fmt.Errorf("round %s: %w", id, err)
	}
	r.fillSections()
	return r, nil
}

// Rounds lists a book's rounds, newest first.
func (s *Service) Rounds(bookName string, f RoundFilter) ([]Round, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return nil, err
	}
	names, err := s.deps.Books(book).ListFiles(questionsDir)
	if err != nil {
		return nil, err
	}
	out := []Round{}
	for _, name := range names {
		id, ok := strings.CutSuffix(name, ".yml")
		if _, isRound := roundNumber(id); !ok || !isRound {
			continue
		}
		r, err := s.Round(bookName, id)
		if err != nil {
			return nil, err
		}
		if f.State == "" || r.State() == f.State {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := roundNumber(out[i].ID)
		b, _ := roundNumber(out[j].ID)
		return a > b
	})
	return out, nil
}

// splitQuestion reads "r3-2" as round r3 and its question.
func splitQuestion(id string) (string, bool) {
	round, num, ok := strings.Cut(id, "-")
	if !ok {
		return "", false
	}
	_, okR := roundNumber(round)
	n, err := strconv.Atoi(num)
	return round, okR && err == nil && n > 0
}

// Answer saves answers to some of a round's questions, by question ID. An
// answer with no choice, no words and no pass clears the question's answer.
// A used answer cannot change: a person leaves a note instead.
func (s *Service) Answer(ctx context.Context, bookName, roundID string, answers map[string]Answer) (Round, error) {
	r, err := s.Round(bookName, roundID)
	if err != nil {
		return Round{}, err
	}
	book, _ := s.storeOf(bookName)
	now := s.deps.Clock().UTC().Format(time.RFC3339)
	changed := 0
	cleared := 0
	var level string // an involvement an answer sets
	for id, a := range answers {
		i := r.question(id)
		if i < 0 {
			return Round{}, &UsageError{fmt.Sprintf("round %s has no question %s", roundID, id)}
		}
		q := &r.Questions[i]
		a.Text = strings.TrimSpace(a.Text)
		var choice []string
		for _, c := range a.Choice {
			if c = strings.TrimSpace(c); c == "" {
				continue
			}
			if !contains(q.Options, c) {
				return Round{}, &UsageError{fmt.Sprintf("%q is not one of question %s's options", c, id)}
			}
			if !contains(choice, c) {
				choice = append(choice, c)
			}
		}
		a.Choice = choice
		if q.Kind == AskText && len(a.Choice) > 0 {
			return Round{}, &UsageError{fmt.Sprintf("question %s takes words, not options", id)}
		}
		if q.Kind == AskChoice && len(a.Choice) > 1 {
			return Round{}, &UsageError{fmt.Sprintf("question %s takes one option", id)}
		}
		if a.Passed && q.Required {
			return Round{}, &UsageError{fmt.Sprintf("question %s needs an answer; it cannot be passed", id)}
		}
		if a.Passed {
			a.Choice, a.Text = nil, ""
		}
		empty := !a.Passed && a.Text == "" && len(a.Choice) == 0
		if q.Answer != nil && !empty && q.Answer.Passed == a.Passed && q.Answer.Text == a.Text && strings.Join(q.Answer.Choice, "\x00") == strings.Join(a.Choice, "\x00") {
			continue // unchanged: keep who answered and when
		}
		if q.Answer == nil && empty {
			continue
		}
		if q.Used != nil {
			return Round{}, &UsageError{fmt.Sprintf("question %s's answer was already used by %s; leave a note instead", id, q.Used.By)}
		}
		if empty {
			q.Answer = nil
			cleared++
			continue
		}
		a.By, a.At = s.actor(), now
		q.Answer = &a
		changed++
		if q.Sets == "involvement" && len(a.Choice) == 1 {
			level = a.Choice[0]
		}
	}
	if changed == 0 && cleared == 0 {
		return r, nil
	}
	ctx, op, owned := s.begin(ctx, book, "questions", "", "answering round "+roundID)
	if err := s.saveRound(bookName, r); err != nil {
		return Round{}, op.end(ctx, owned, "", err, "")
	}
	text := fmt.Sprintf("Answered %s in round %s, %s", plural(changed, "question"), roundID, r.Title)
	if changed == 0 {
		text = fmt.Sprintf("Took back %s in round %s", plural(cleared, "answer"), roundID)
	}
	if r.State() != RoundWaiting {
		text += "; every question in it is answered"
	} else {
		text += fmt.Sprintf("; %d still waiting", r.Waiting())
	}
	op.say(activity.Entry{Event: activity.Answered, Question: roundID, Text: text})
	if level != "" {
		if _, err := s.SetInvolvement(ctx, bookName, level); err != nil {
			return Round{}, op.end(ctx, owned, "", err, "")
		}
	}
	return r, op.end(ctx, owned, "", nil, "")
}

func (r Round) question(id string) int {
	for i := range r.Questions {
		if r.Questions[i].ID == id {
			return i
		}
	}
	return -1
}

// UseAnswer records what came of an answer. A commit must come after the
// canon the round was asked on, as a note's must.
func (s *Service) UseAnswer(ctx context.Context, bookName, questionID, said, commit string) (Round, error) {
	roundID, ok := splitQuestion(questionID)
	if !ok {
		return Round{}, &UsageError{fmt.Sprintf("%q is not a question ID (like r2-3)", questionID)}
	}
	r, err := s.Round(bookName, roundID)
	if err != nil {
		return Round{}, err
	}
	i := r.question(questionID)
	if i < 0 {
		return Round{}, &UsageError{fmt.Sprintf("round %s has no question %s", roundID, questionID)}
	}
	q := &r.Questions[i]
	if q.Answer == nil {
		return Round{}, &UsageError{fmt.Sprintf("question %s has no answer yet", questionID)}
	}
	if said = strings.TrimSpace(said); said == "" {
		return Round{}, &UsageError{"using an answer needs --said: what came of it"}
	}
	if commit != "" {
		if r.Canon == "" {
			return Round{}, &UsageError{fmt.Sprintf("round %s was asked without a canon commit to check against", roundID)}
		}
		d := s.descends(ctx, bookName, r.Canon)
		if d == nil {
			return Round{}, &UsageError{"the canon keeps no history to check the commit against"}
		}
		ok, err := d(commit)
		if err != nil {
			return Round{}, &UsageError{err.Error()}
		}
		if !ok {
			return Round{}, &UsageError{fmt.Sprintf("commit %s does not come after the canon the round was asked on (%s)", commit, shortRev(r.Canon))}
		}
	}
	q.Used = &Used{By: s.actor(), At: s.deps.Clock().UTC().Format(time.RFC3339), Said: said, Commit: commit}
	book, _ := s.storeOf(bookName)
	ctx, op, owned := s.begin(ctx, book, "questions", "", "using the answer to "+questionID)
	if err := s.saveRound(bookName, r); err != nil {
		return Round{}, op.end(ctx, owned, "", err, "")
	}
	op.say(activity.Entry{Event: activity.AnswerUsed, Question: questionID, Text: fmt.Sprintf("Used the answer to %s (%s): %s", questionID, q.Text, said)})
	return r, op.end(ctx, owned, "", nil, "")
}

// WaitAnswered returns once a round is answered, checking every poll, or
// with the context's error when it ends first.
func (s *Service) WaitAnswered(ctx context.Context, bookName, roundID string, poll time.Duration) (Round, error) {
	for {
		r, err := s.Round(bookName, roundID)
		if err != nil {
			return Round{}, err
		}
		if r.State() != RoundWaiting {
			return r, nil
		}
		t := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			t.Stop()
			return r, ctx.Err()
		case <-t.C:
		}
	}
}
