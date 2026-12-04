package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/activity"
	"novel-crew/internal/canon"
	"novel-crew/internal/check"
	"novel-crew/internal/diag"
	"novel-crew/internal/packet"
	"novel-crew/internal/report"
	"novel-crew/internal/triage"
	"novel-crew/internal/writer"
)

// These views serve novelist serve's pages; each is what one page shows.

// BookSummary is one configured book, as the list of books shows it.
type BookSummary struct {
	Name  string
	Canon string
	Store string
	Runs  int
	// Scenes and Settled count the pipeline's rows and those settled; Stale
	// those needing a rewrite. Problem says why the pipeline could not be
	// read, if it could not.
	Scenes, Settled, Stale int
	Problem                string
	// Working are the operations running now; Last is the latest entry in
	// the activity log.
	Working   []activity.Op
	Last      *activity.Entry
	OpenNotes int
	// Waiting counts questions waiting for a person's answer.
	Waiting int
}

// Books lists the configured books with where each stands.
func (s *Service) Books(ctx context.Context) []BookSummary {
	var out []BookSummary
	for _, name := range sortedNames(s.cfg.Books) {
		b := s.cfg.Books[name]
		sum := BookSummary{Name: name, Canon: b.Canon, Store: b.Store}
		if b.Store == "" {
			sum.Problem = "no store in the configuration"
			out = append(out, sum)
			continue
		}
		if runs, err := s.deps.Books(b).ListRuns(); err == nil {
			sum.Runs = len(runs)
		}
		if pv, err := s.Pipeline(ctx, name); err != nil {
			sum.Problem = err.Error()
		} else {
			sum.Scenes, sum.Settled = len(pv.Rows), pv.Counts[StageSettled]
			for _, r := range pv.Rows {
				if r.Stale {
					sum.Stale++
				}
			}
		}
		if data, err := s.deps.Books(b).ReadFile(activity.File); err == nil {
			entries, _, _ := activity.Parse(data)
			for _, o := range activity.Ops(entries, s.alive) {
				if o.State == activity.Running {
					sum.Working = append(sum.Working, o)
				}
			}
			if len(entries) > 0 {
				sum.Last = &entries[len(entries)-1]
			}
		}
		if notes, err := s.Notes(name, NoteFilter{Open: true}); err == nil {
			sum.OpenNotes = len(notes)
		}
		if rounds, err := s.Rounds(name, RoundFilter{State: RoundWaiting}); err == nil {
			for _, r := range rounds {
				sum.Waiting += r.Waiting()
			}
		}
		out = append(out, sum)
	}
	return out
}

// Ref names something in canon.
type Ref struct {
	ID    string
	Title string
}

// SceneRef is a scene in reading order.
type SceneRef struct {
	ID       string
	Title    string
	POV      string
	Register string
	// Events are the events it shows: its own, or those in shows.
	Events []string
	Shows  bool
}

// ChapterView is one chapter of the outline.
type ChapterView struct {
	Number int
	Part   string
	Title  string
	Scenes []SceneRef
}

// EventRef is an event on the timeline.
type EventRef struct {
	ID    string
	Title string
	Place string
	Time  string
	// ShownBy are the scenes that show it; none means it happens offstage.
	ShownBy []string
	Page    bool // an event page, not a scene's own event
	// Present are the characters at it.
	Present []string
}

// PeriodView is one period of the timeline.
type PeriodView struct {
	Title  string
	Events []EventRef
}

// RunSummary is one run in a book's store.
type RunSummary struct {
	ID       string
	Created  string
	Writer   string
	Canon    string
	Scenes   int
	Written  int
	Checkers []string
	Error    string
}

// CanonView is a book's canon at a revision, side by side in reading order
// and story order, with its lint findings and runs.
type CanonView struct {
	Book       string
	Rev        string
	Lint       LintReport
	Chapters   []ChapterView
	Periods    []PeriodView
	Characters []Ref
	Places     []Ref
	Runs       []RunSummary
	// Number gives each scene its place in reading order, from 1.
	Number map[string]int
}

func title(b *canon.Book, id string) string {
	if e, ok := b.IDs[id]; ok {
		if p := b.PageByPath[e.Path]; p != nil && p.ID == id && p.Title != "" {
			return p.Title
		}
	}
	return id
}

// shownBy maps each event to the scenes showing it, in reading order.
func shownBy(b *canon.Book) map[string][]string {
	out := map[string][]string{}
	for _, id := range b.ReadingOrder {
		for _, ev := range b.Scenes[id].EventIDs() {
			out[ev] = append(out[ev], id)
		}
	}
	return out
}

// CanonView reads a book's canon at rev ("" for HEAD, canon.Worktree for
// the working tree).
func (s *Service) CanonView(ctx context.Context, bookName, rev string) (CanonView, error) {
	res, err := s.lint(ctx, bookName, rev)
	if err != nil {
		return CanonView{}, err
	}
	b := res.Book
	findings := res.Findings
	if findings == nil {
		findings = []diag.Finding{}
	}
	v := CanonView{Book: bookName, Rev: b.Rev, Lint: LintReport{Book: bookName, Canon: b.Rev, Findings: findings}, Number: map[string]int{}}
	for i, id := range b.ReadingOrder {
		v.Number[id] = i + 1
	}
	v.Lint.Counts = countsOf(findings)
	if b.Outline != nil {
		n := 0
		for _, part := range b.Outline.Parts {
			for _, ch := range part.Chapters {
				n++
				cv := ChapterView{Number: n, Part: part.Title, Title: ch.Title}
				for _, r := range ch.Scenes {
					sc, ok := b.Scenes[r.ID]
					if !ok {
						cv.Scenes = append(cv.Scenes, SceneRef{ID: r.ID, Title: "(not a scene)"})
						continue
					}
					cv.Scenes = append(cv.Scenes, SceneRef{ID: sc.ID, Title: sc.Title, POV: sc.POV.ID, Register: sc.Register, Events: sc.EventIDs(), Shows: sc.Own == nil})
				}
				v.Chapters = append(v.Chapters, cv)
			}
		}
	}
	shown := shownBy(b)
	if b.Timeline != nil {
		for _, p := range b.Timeline.Periods {
			pv := PeriodView{Title: p.Title}
			for _, r := range p.Events {
				e, ok := b.Events[r.ID]
				if !ok {
					pv.Events = append(pv.Events, EventRef{ID: r.ID, Title: "(not an event)"})
					continue
				}
				er := EventRef{ID: e.ID, Title: title(b, e.ID), Place: title(b, e.Place.ID), Time: e.Time, ShownBy: shown[e.ID], Page: e.Scene == ""}
				for _, p := range e.Present {
					er.Present = append(er.Present, p.ID)
				}
				pv.Events = append(pv.Events, er)
			}
			v.Periods = append(v.Periods, pv)
		}
	}
	for _, id := range sortedNames(b.Characters) {
		v.Characters = append(v.Characters, Ref{ID: id, Title: title(b, id)})
	}
	for _, id := range sortedNames(b.Places) {
		v.Places = append(v.Places, Ref{ID: id, Title: title(b, id)})
	}
	if runs, err := s.Runs(bookName); err == nil {
		v.Runs = runs
	}
	return v, nil
}

func countsOf(findings []diag.Finding) map[string]int {
	counts := map[string]int{"error": 0, "warning": 0, "info": 0}
	for _, f := range findings {
		counts[f.Severity.String()]++
	}
	return counts
}

// Runs lists a book's runs, newest first.
func (s *Service) Runs(bookName string) ([]RunSummary, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return nil, err
	}
	store := s.deps.Books(book)
	ids, err := store.ListRuns()
	if err != nil {
		return nil, err
	}
	var out []RunSummary
	for i := len(ids) - 1; i >= 0; i-- {
		id := ids[i]
		sum := RunSummary{ID: id}
		cfg, err := readRun(store, bookName, id)
		if err != nil {
			sum.Error = err.Error()
			out = append(out, sum)
			continue
		}
		sum.Created, sum.Canon, sum.Scenes = cfg.Created, cfg.Canon.Commit, len(cfg.Scenes)
		sum.Writer = fmt.Sprintf("%s %s", cfg.Roles.Writer.Runner, cfg.Roles.Writer.Model)
		sum.Checkers = sortedNames(cfg.Roles.Checkers)
		for _, sc := range cfg.Scenes {
			if _, err := store.ReadRun(id, "prose/"+sc+".md"); err == nil {
				sum.Written++
			}
		}
		out = append(out, sum)
	}
	return out, nil
}

// HistoryEntry is one event in a character's history.
type HistoryEntry struct {
	Event   string
	Title   string
	Period  string
	Time    string
	Place   string
	Present bool
	// Changes are the event's changes that involve the character, as
	// sentences.
	Changes []string
	ShownBy []string
}

// CharacterView is a character's history on the timeline, and their state
// at one point.
type CharacterView struct {
	Book      string
	Rev       string
	Character Ref
	History   []HistoryEntry
	// At is the scene or event the state is taken at, if one was asked for.
	At    string
	State *StateReport
}

// CharacterView lists every event on the timeline that involves a character
// (present at it, or named in a change), and their state at the start of at
// when it is set.
func (s *Service) CharacterView(ctx context.Context, bookName, rev, character, at string) (CharacterView, error) {
	res, err := s.lint(ctx, bookName, rev)
	if err != nil {
		return CharacterView{}, err
	}
	b := res.Book
	if _, ok := b.Characters[character]; !ok {
		return CharacterView{}, &UsageError{fmt.Sprintf("%s is not a character in canon", character)}
	}
	v := CharacterView{Book: bookName, Rev: b.Rev, Character: Ref{ID: character, Title: title(b, character)}, At: at}
	shown := shownBy(b)
	for _, id := range res.Derivation.Order {
		e := b.Events[id]
		entry := HistoryEntry{Event: id, Title: title(b, id), Period: b.Period[id], Time: e.Time, Place: title(b, e.Place.ID), ShownBy: shown[id]}
		for _, r := range e.Present {
			if r.ID == character {
				entry.Present = true
			}
		}
		for _, ch := range e.Changes {
			involved := ch.To == character && ch.Op == canon.OpGives || ch.With == character
			for _, w := range ch.Who {
				involved = involved || w == character
			}
			if involved {
				entry.Changes = append(entry.Changes, packet.Describe(b, ch))
			}
		}
		if entry.Present || len(entry.Changes) > 0 {
			v.History = append(v.History, entry)
		}
	}
	if at != "" {
		st, err := s.State(ctx, bookName, rev, character, at)
		if err != nil {
			return CharacterView{}, err
		}
		v.State = &st
	}
	return v, nil
}

// PacketView is a scene's packet compiled from any revision, the working
// tree included, without caching it.
type PacketView struct {
	Book       string
	Rev        string
	Scene      Ref
	Text       string
	Tokens     int
	Budget     int
	Parts      []packet.Part
	Inputs     []packet.Input
	StateFrom  []string
	Error      string
	LintErrors int
}

// PacketView compiles one scene's packet for viewing. Lint errors do not stop
// it, but are counted, since compile would refuse the canon.
func (s *Service) PacketView(ctx context.Context, bookName, rev, scene string) (PacketView, error) {
	res, err := s.lint(ctx, bookName, rev)
	if err != nil {
		return PacketView{}, err
	}
	v := PacketView{Book: bookName, Rev: res.Book.Rev, Scene: Ref{ID: scene, Title: title(res.Book, scene)}}
	v.LintErrors = countsOf(res.Findings)["error"]
	pk, err := packet.Compile(res.Book, res.Derivation, bookName, scene)
	if pk != nil {
		v.Text, v.Tokens, v.Budget, v.Parts, v.Inputs, v.StateFrom = string(pk.Text), pk.Tokens, pk.Budget, pk.Parts, pk.Inputs, pk.StateFrom
	}
	if err != nil {
		var over *packet.BudgetError
		if !errors.As(err, &over) && pk == nil {
			return PacketView{}, &UsageError{err.Error()}
		}
		v.Error = err.Error()
	}
	return v, nil
}

// RunSceneView is everything a run holds for one scene.
type RunSceneView struct {
	Book    string
	Run     string
	Scene   Ref
	Written bool
	Prose   string
	// Message is what the writer was sent; Packet is its packet part.
	Message        string
	Packet         string
	Inventions     []writer.Invention
	Triage         triage.File
	TriageProblems []string
	Latitude       []string
	Findings       []check.Finding
	Polish         *check.PolishStats
	Attempts       []string
	Writer         string
	// Live is the prose so far while the scene is being written.
	Live string
}

// RunScene reads one scene of a run.
func (s *Service) RunScene(ctx context.Context, bookName, runID, scene string) (RunSceneView, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return RunSceneView{}, err
	}
	store := s.deps.Books(book)
	cfg, err := readRun(store, bookName, runID)
	if err != nil {
		return RunSceneView{}, err
	}
	if !contains(cfg.Scenes, scene) {
		return RunSceneView{}, &UsageError{fmt.Sprintf("run %s has no scene %s", runID, scene)}
	}
	res, err := s.lint(ctx, bookName, cfg.Canon.Commit)
	if err != nil {
		return RunSceneView{}, err
	}
	v := RunSceneView{Book: bookName, Run: runID, Scene: Ref{ID: scene, Title: title(res.Book, scene)}, Triage: triage.File{},
		Writer: fmt.Sprintf("%s %s", cfg.Roles.Writer.Runner, cfg.Roles.Writer.Model)}
	if sc, ok := res.Book.Scenes[scene]; ok {
		v.Latitude = sc.Latitude
	}
	read := func(rel string) ([]byte, bool, error) {
		data, err := store.ReadRun(runID, rel)
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return data, err == nil, err
	}
	if data, ok, err := read("prose/" + scene + ".md"); err != nil {
		return RunSceneView{}, err
	} else if ok {
		v.Written, v.Prose = true, string(data)
	}
	if !v.Written {
		if data, ok, _ := read(LivePath(scene)); ok {
			v.Live = LiveProse(string(data))
		}
	}
	if data, ok, err := read("packets/" + scene + ".md"); err != nil {
		return RunSceneView{}, err
	} else if ok {
		v.Message, v.Packet = string(data), writer.PacketOf(string(data))
	}
	if data, ok, err := read("inventions/" + scene + ".yml"); err != nil {
		return RunSceneView{}, err
	} else if ok {
		if err := yaml.Unmarshal(data, &v.Inventions); err != nil {
			return RunSceneView{}, fmt.Errorf("%s inventions: %w", scene, err)
		}
	}
	if data, ok, err := read("triage/" + scene + ".yml"); err != nil {
		return RunSceneView{}, err
	} else if ok {
		f, err := triage.Parse(data)
		if err != nil {
			v.TriageProblems = []string{"the triage file does not parse: " + err.Error()}
		} else {
			v.Triage = f
			v.TriageProblems = triage.Check(f, v.Inventions, v.Latitude, s.descends(ctx, book.Name, cfg.Canon.Commit))
		}
	}
	if data, ok, err := read("findings/" + scene + ".yml"); err != nil {
		return RunSceneView{}, err
	} else if ok {
		if v.Findings, err = check.ParseFindings(data); err != nil {
			return RunSceneView{}, err
		}
	}
	if data, ok, err := read("polish/" + scene + ".yml"); err != nil {
		return RunSceneView{}, err
	} else if ok {
		var st check.PolishStats
		if err := yaml.Unmarshal(data, &st); err != nil {
			return RunSceneView{}, err
		}
		v.Polish = &st
	}
	for n := 1; ; n++ {
		data, ok, err := read(fmt.Sprintf("attempts/%s-%d.txt", scene, n))
		if err != nil {
			return RunSceneView{}, err
		}
		if !ok {
			break
		}
		v.Attempts = append(v.Attempts, string(data))
	}
	return v, nil
}

// descends asks the book's canon history whether a commit comes after the
// run's; nil when the canon keeps no history.
func (s *Service) descends(ctx context.Context, bookName, base string) triage.Descends {
	book, err := s.book(bookName)
	if err != nil {
		return nil
	}
	if h, ok := s.deps.Canon(book).(canon.History); ok {
		return func(commit string) (bool, error) { return h.Descends(ctx, commit, base) }
	}
	return nil
}

// SaveTriage replaces a scene's triage file. Entries with no verdict are
// left out (untriaged). It returns the problems triage checks find, which
// do not stop the save: the report lists them too.
func (s *Service) SaveTriage(ctx context.Context, bookName, runID, scene string, f triage.File) ([]string, error) {
	v, err := s.RunScene(ctx, bookName, runID, scene)
	if err != nil {
		return nil, err
	}
	if !v.Written {
		return nil, &UsageError{fmt.Sprintf("%s is not written in run %s, so has nothing to triage", scene, runID)}
	}
	clean := triage.File{}
	for id, verdict := range f {
		verdict.Verdict = strings.TrimSpace(verdict.Verdict)
		if verdict.Verdict == "" {
			continue
		}
		verdict.By = strings.TrimSpace(verdict.By)
		verdict.Commit = strings.TrimSpace(verdict.Commit)
		if verdict.Verdict != triage.Latitude {
			verdict.Latitude = ""
		}
		if verdict.Verdict != triage.CanonFix {
			verdict.Commit = ""
		}
		clean[id] = verdict
	}
	book, _ := s.storeOf(bookName)
	store := s.deps.Books(book)
	data := []byte("{}\n")
	if len(clean) > 0 {
		ids := make([]string, 0, len(clean))
		for id := range clean {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return invNumber(ids[i]) < invNumber(ids[j]) })
		var root yaml.Node
		root.Kind = yaml.MappingNode
		for _, id := range ids {
			var val yaml.Node
			if err := val.Encode(clean[id]); err != nil {
				return nil, err
			}
			val.Style = yaml.FlowStyle
			root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: id}, &val)
		}
		out, err := yaml.Marshal(&root)
		if err != nil {
			return nil, err
		}
		data = out
	}
	ctx, op, owned := s.begin(ctx, book, "triage", runID, "triaging "+scene+" of run "+runID)
	if err := store.WriteRun(runID, "triage/"+scene+".yml", data); err != nil {
		return nil, op.end(ctx, owned, runID, err, "")
	}
	cfg, err := readRun(store, bookName, runID)
	if err != nil {
		return nil, op.end(ctx, owned, runID, err, "")
	}
	op.say(activity.Entry{Event: activity.Triaged, Run: runID, Scene: scene,
		Text: fmt.Sprintf("Triaged %s: %d of %s have a verdict", scene, len(clean), plural(len(v.Inventions), "invention"))})
	return triage.Check(clean, v.Inventions, v.Latitude, s.descends(ctx, bookName, cfg.Canon.Commit)), op.end(ctx, owned, runID, nil, "")
}

func invNumber(id string) int {
	var n int
	fmt.Sscanf(strings.TrimPrefix(id, "inv-"), "%d", &n)
	return n
}

// ReportView counts a run, and another to compare with, without writing
// report.md.
func (s *Service) ReportView(ctx context.Context, bookName, runID, against string) (report.Report, *report.Report, error) {
	r, err := s.build(ctx, bookName, runID)
	if err != nil {
		return report.Report{}, nil, err
	}
	if against == "" {
		return r, nil, nil
	}
	o, err := s.build(ctx, bookName, against)
	if err != nil {
		return report.Report{}, nil, err
	}
	return r, &o, nil
}
