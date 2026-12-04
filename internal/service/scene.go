package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/canon"
	"novel-crew/internal/check"
	"novel-crew/internal/packet"
	"novel-crew/internal/triage"
	"novel-crew/internal/writer"
)

// SceneSpec is a scene's plan in words.
type SceneSpec struct {
	POV      string   `json:"pov,omitempty"`
	Place    string   `json:"place,omitempty"`
	Time     string   `json:"time,omitempty"`
	Period   string   `json:"period,omitempty"`
	Present  []string `json:"present,omitempty"`
	Changes  []string `json:"changes,omitempty"`
	Shows    []string `json:"shows,omitempty"`
	Recalls  []string `json:"recalls,omitempty"`
	Register string   `json:"register,omitempty"`
	Latitude []string `json:"latitude,omitempty"`
	Length   string   `json:"length,omitempty"`
	// Body is the page's text: the beats and notes.
	Body string `json:"body"`
}

// HistoryInvention is one invention a run raised, with its verdict.
type HistoryInvention struct {
	writer.Invention
	Verdict triage.Verdict `json:"verdict"`
	// Returned names an invention in an earlier run that looks like this
	// one and was fixed in canon before this run's canon commit: the fix
	// did not reach the packet, or the writer ignored it.
	Returned string `json:"returned,omitempty"`
}

// SceneRun is one run's take on a scene.
type SceneRun struct {
	Run        string             `json:"run"`
	Writer     string             `json:"writer"`
	Canon      string             `json:"canon"`
	Created    time.Time          `json:"created"`
	Written    bool               `json:"written"`
	Words      int                `json:"words"`
	Opening    string             `json:"opening,omitempty"`
	Inventions []HistoryInvention `json:"inventions"`
	Findings   []check.Finding    `json:"findings"`
	Errors     int                `json:"errors"`
	Warnings   int                `json:"warnings"`
}

// SceneEvent is one step of a scene's history: a canon commit that changed
// what its brief reads, or a run that wrote it.
type SceneEvent struct {
	Time   time.Time   `json:"time"`
	Commit *CommitView `json:"commit,omitempty"`
	Run    *SceneRun   `json:"run,omitempty"`
	// Fixes lists the inventions a commit was named as the canon fix for.
	Fixes []string `json:"fixes,omitempty"`
}

// SceneView is a scene's page: its plan, its pipeline row, and its history.
type SceneView struct {
	Book    string       `json:"book"`
	Canon   string       `json:"canon"`
	Scene   Ref          `json:"scene"`
	Number  int          `json:"number"`
	Spec    SceneSpec    `json:"spec"`
	Row     *PipelineRow `json:"row,omitempty"`
	History []SceneEvent `json:"history"`
	// Inputs are the canon pages its brief reads now, by title.
	Inputs []Ref `json:"inputs"`
	// Notes are the notes on the scene or its prose in any run.
	Notes []Note `json:"notes"`
}

// sceneCommits is how far back a scene's history looks in canon.
const sceneCommits = 200

// SceneView builds a scene's page from canon at HEAD, its runs and canon's
// history.
func (s *Service) SceneView(ctx context.Context, bookName, scene string) (SceneView, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return SceneView{}, err
	}
	head, err := s.lint(ctx, bookName, "")
	if err != nil {
		return SceneView{}, err
	}
	b := head.Book
	sc, ok := b.Scenes[scene]
	if !ok {
		return SceneView{}, &UsageError{fmt.Sprintf("canon has no scene %s", scene)}
	}
	v := SceneView{Book: bookName, Canon: b.Rev, Scene: Ref{ID: scene, Title: sc.Title}, Spec: specOf(b, sc), History: []SceneEvent{}, Inputs: []Ref{}}
	for i, id := range b.ReadingOrder {
		if id == scene {
			v.Number = i + 1
		}
	}
	if pv, err := s.Pipeline(ctx, bookName); err == nil {
		for i := range pv.Rows {
			if pv.Rows[i].Scene.ID == scene {
				v.Row = &pv.Rows[i]
			}
		}
	}

	// The pages its brief reads, now and in every run, are the ones whose
	// commits belong in its history.
	paths := map[string]bool{}
	if pk, err := packet.Compile(b, head.Derivation, bookName, scene); pk != nil {
		for _, in := range pk.Inputs {
			paths[in.Path] = true
			v.Inputs = append(v.Inputs, Ref{ID: in.ID, Title: titleOr(b, in.ID, in.Path)})
		}
	} else if err != nil {
		paths[sc.Path] = true
	}

	store := s.deps.Books(book)
	ids, err := store.ListRuns()
	if err != nil {
		return SceneView{}, err
	}
	fixedBy := map[string][]string{} // commit -> inventions it fixed
	type fixed struct {
		ref    string // run/inv
		commit string
		words  map[string]bool
		kind   string
	}
	var fixes []fixed
	var runEvents []SceneEvent
	for _, id := range ids {
		cfg, err := readRun(store, bookName, id)
		if err != nil || !contains(cfg.Scenes, scene) {
			continue
		}
		created, _ := time.Parse(time.RFC3339, cfg.Created)
		r := SceneRun{Run: id, Writer: cfg.Roles.Writer.Runner + " " + cfg.Roles.Writer.Model, Canon: cfg.Canon.Commit, Created: created, Inventions: []HistoryInvention{}, Findings: []check.Finding{}}
		if then, err := s.lint(ctx, bookName, cfg.Canon.Commit); err == nil {
			if pk, _ := packet.Compile(then.Book, then.Derivation, bookName, scene); pk != nil {
				for _, in := range pk.Inputs {
					paths[in.Path] = true
				}
			}
		}
		if data, err := store.ReadRun(id, "prose/"+scene+".md"); err == nil {
			r.Written, r.Words, r.Opening = true, len(strings.Fields(string(data))), opening(string(data), 40)
		}
		var inventions []writer.Invention
		if data, err := store.ReadRun(id, "inventions/"+scene+".yml"); err == nil {
			_ = yaml.Unmarshal(data, &inventions)
		}
		tf := triage.File{}
		if data, err := store.ReadRun(id, "triage/"+scene+".yml"); err == nil {
			if f, err := triage.Parse(data); err == nil {
				tf = f
			}
		}
		for _, inv := range inventions {
			hi := HistoryInvention{Invention: inv, Verdict: tf[inv.ID]}
			words := wordSet(inv.What)
			for _, f := range fixes {
				if f.kind == inv.Kind && overlap(f.words, words) >= 0.5 && s.isAncestor(ctx, bookName, f.commit, cfg.Canon.Commit) {
					hi.Returned = f.ref
				}
			}
			if hi.Verdict.Verdict == triage.CanonFix && hi.Verdict.Commit != "" {
				fixes = append(fixes, fixed{ref: id + " " + inv.ID, commit: hi.Verdict.Commit, words: words, kind: inv.Kind})
				fixedBy[hi.Verdict.Commit] = append(fixedBy[hi.Verdict.Commit], fmt.Sprintf("%s in run %s: %s", inv.ID, id, inv.What))
			}
			r.Inventions = append(r.Inventions, hi)
		}
		if data, err := store.ReadRun(id, "findings/"+scene+".yml"); err == nil {
			if fs, err := check.ParseFindings(data); err == nil {
				for _, f := range fs {
					if f.Dropped {
						continue
					}
					r.Findings = append(r.Findings, f)
					switch f.Severity {
					case "error":
						r.Errors++
					case "warning":
						r.Warnings++
					}
				}
			}
		}
		run := r
		runEvents = append(runEvents, SceneEvent{Time: created, Run: &run})
	}
	// Newest first, so runs made at the same moment still read in order.
	for i := len(runEvents) - 1; i >= 0; i-- {
		v.History = append(v.History, runEvents[i])
	}

	commits, err := s.Commits(ctx, bookName, sceneCommits)
	if err != nil && !errors.Is(err, errNoHistory) {
		return SceneView{}, err
	}
	for i := range commits {
		c := &commits[i]
		touches := false
		for _, f := range c.Files {
			touches = touches || paths[f]
		}
		var fx []string
		for commit, list := range fixedBy {
			if strings.HasPrefix(c.Hash, commit) {
				fx = append(fx, list...)
			}
		}
		if touches || len(fx) > 0 {
			sort.Strings(fx)
			v.History = append(v.History, SceneEvent{Time: c.Time, Commit: c, Fixes: fx})
		}
	}
	sort.SliceStable(v.History, func(i, j int) bool { return v.History[i].Time.After(v.History[j].Time) })
	if v.Notes, err = s.Notes(bookName, NoteFilter{On: scene}); err != nil {
		return SceneView{}, err
	}
	return v, nil
}

func (s *Service) isAncestor(ctx context.Context, bookName, ancestor, commit string) bool {
	d := s.descends(ctx, bookName, ancestor)
	if d == nil {
		return false
	}
	ok, err := d(commit)
	return err == nil && ok
}

func specOf(b *canon.Book, sc *canon.Scene) SceneSpec {
	sp := SceneSpec{POV: titleOr(b, sc.POV.ID, sc.POV.ID), Register: sc.Register, Latitude: sc.Latitude, Body: strings.TrimSpace(sc.Body)}
	if sc.Length != nil {
		sp.Length = fmt.Sprintf("about %d words, give or take %d", sc.Length.Words, sc.Length.Tolerance)
	}
	if e := sc.Own; e != nil {
		sp.Place, sp.Time, sp.Period = titleOr(b, e.Place.ID, e.Place.ID), e.Time, b.Period[e.ID]
		for _, p := range e.Present {
			sp.Present = append(sp.Present, titleOr(b, p.ID, p.ID))
		}
		for _, ch := range e.Changes {
			sp.Changes = append(sp.Changes, packet.Describe(b, ch))
		}
	}
	for _, r := range sc.Shows {
		sp.Shows = append(sp.Shows, titleOr(b, r.ID, r.ID))
	}
	for _, r := range sc.Recalls {
		sp.Recalls = append(sp.Recalls, titleOr(b, r.ID, r.ID))
	}
	return sp
}

func titleOr(b *canon.Book, id, fallback string) string {
	if t := title(b, id); t != "" {
		return t
	}
	return fallback
}

// opening is the first n words of prose.
func opening(prose string, n int) string {
	words := strings.Fields(prose)
	if len(words) <= n {
		return strings.Join(words, " ")
	}
	return strings.Join(words[:n], " ") + " …"
}

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
		if len(w) >= 4 {
			out[w] = true
		}
	}
	return out
}

// overlap is the Jaccard similarity of two word sets.
func overlap(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	both := 0
	for w := range a {
		if b[w] {
			both++
		}
	}
	return float64(both) / float64(len(a)+len(b)-both)
}
