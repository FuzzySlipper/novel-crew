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
	"novel-crew/internal/bookstore"
	"novel-crew/internal/canon"
	"novel-crew/internal/check"
	"novel-crew/internal/diag"
	"novel-crew/internal/lint"
	"novel-crew/internal/packet"
	"novel-crew/internal/runconfig"
	"novel-crew/internal/triage"
	"novel-crew/internal/writer"
)

// Stages of a scene's pipeline, in order.
const (
	StagePlan    = "plan"
	StagePacket  = "packet"
	StageWritten = "written"
	StageChecked = "checked"
	StageTriaged = "triaged"
	StageSettled = "settled"
)

// Stages lists them in order.
var Stages = []string{StagePlan, StagePacket, StageWritten, StageChecked, StageTriaged, StageSettled}

// Cell states.
const (
	CellDone    = "done"
	CellWaiting = "waiting" // not reached: an earlier stage is not done
	CellOpen    = "open"    // reached and not done
	CellWorking = "working" // being done now
	CellProblem = "problem" // something is wrong
	CellStale   = "stale"   // done, but from a plan that has changed since
)

// Cell is one stage of one scene: its state and what it says, in words.
type Cell struct {
	Stage string `json:"stage"`
	State string `json:"state"`
	Says  string `json:"says"`
	// Details are the specifics behind Says: lint messages, changed pages,
	// open items.
	Details []string `json:"details,omitempty"`
	// Link is where to look, if anywhere.
	Link string `json:"link,omitempty"`
}

// PipelineRow is one scene's pipeline.
type PipelineRow struct {
	Scene  Ref `json:"scene"`
	Number int `json:"number"` // place in reading order, from 1
	// Story is the place of its first event in story order, from 1; 0 when
	// it has none on the timeline.
	Story int    `json:"story"`
	POV   string `json:"pov,omitempty"`
	// Run is the latest run that includes the scene, if any.
	Run   string `json:"run,omitempty"`
	Cells []Cell `json:"cells"`
	// Status is the row's state in words: what the scene needs next.
	Status string `json:"status"`
	// Stale is set when the scene's plan changed since its prose was
	// written, so the later cells describe prose from an older plan.
	Stale bool `json:"stale"`
}

// PipelineView is a book's pipeline board.
type PipelineView struct {
	Book  string        `json:"book"`
	Canon string        `json:"canon"`
	Rows  []PipelineRow `json:"rows"`
	// Counts is how many scenes have each stage done (stale ones not
	// counted).
	Counts map[string]int `json:"counts"`
	// LintErrors are canon-wide: compile refuses the canon while there are
	// any.
	LintErrors int `json:"lint_errors"`
	// Outside counts inventions outside latitude per run, oldest run first:
	// the measure that says when a build is ready.
	Outside []RunOutside `json:"outside"`
}

// RunOutside is one run's count of inventions outside latitude.
type RunOutside struct {
	Run       string `json:"run"`
	Writer    string `json:"writer"`
	Outside   int    `json:"outside"`
	Untriaged int    `json:"untriaged"`
	Scenes    int    `json:"scenes"`
}

// pipelineRun is what the board needs from one run.
type pipelineRun struct {
	id  string
	cfg runconfig.Config
}

// Pipeline works out each scene's stage, from canon at HEAD, the runs, and
// the activity log. Nothing in it is reported by hand.
func (s *Service) Pipeline(ctx context.Context, bookName string) (PipelineView, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return PipelineView{}, err
	}
	store := s.deps.Books(book)
	head, err := s.lint(ctx, bookName, "")
	if err != nil {
		return PipelineView{}, err
	}
	b := head.Book
	v := PipelineView{Book: bookName, Canon: b.Rev, Counts: map[string]int{}, Rows: []PipelineRow{}, Outside: []RunOutside{}}
	v.LintErrors = diag.Count(head.Findings)["error"]

	ids, err := store.ListRuns()
	if err != nil {
		return PipelineView{}, err
	}
	var runs []pipelineRun
	for _, id := range ids {
		cfg, err := readRun(store, bookName, id)
		if err != nil {
			continue // a broken run shows on its own page
		}
		runs = append(runs, pipelineRun{id: id, cfg: cfg})
	}
	data, err := store.ReadFile(activity.File)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return PipelineView{}, err
	}
	entries, _, _ := activity.Parse(data)
	acts := readActivity(entries, s.alive)

	// Lint results at each run's commit, for comparing packets.
	atCommit := map[string]*lint.Result{b.Rev: &head}
	lintAt := func(commit string) (*lint.Result, error) {
		if r, ok := atCommit[commit]; ok {
			return r, nil
		}
		r, err := s.lint(ctx, bookName, commit)
		if err != nil {
			return nil, err
		}
		atCommit[commit] = &r
		return &r, nil
	}

	lintByPath := map[string][]diag.Finding{}
	for _, f := range head.Findings {
		lintByPath[f.Path] = append(lintByPath[f.Path], f)
	}

	for i, scene := range b.ReadingOrder {
		sc := b.Scenes[scene]
		row := PipelineRow{Scene: Ref{ID: scene, Title: title(b, scene)}, Number: i + 1}
		if sc != nil {
			row.POV = title(b, sc.POV.ID)
			if evs := sc.EventIDs(); len(evs) > 0 {
				if i, ok := head.Derivation.Index(evs[0]); ok {
					row.Story = i + 1
				}
			}
		}
		var latest *pipelineRun
		for j := len(runs) - 1; j >= 0; j-- {
			if contains(runs[j].cfg.Scenes, scene) {
				latest = &runs[j]
				break
			}
		}
		if latest != nil {
			row.Run = latest.id
		}
		cells := map[string]Cell{}

		// Plan: the scene's spec and its events lint clean.
		plan := Cell{Stage: StagePlan, State: CellDone, Says: "Planned", Link: "/b/" + bookName + "/packet/" + scene + "?rev=HEAD"}
		paths := map[string]bool{}
		if sc != nil {
			paths[sc.Path] = true
			for _, ev := range sc.EventIDs() {
				if e, ok := b.Events[ev]; ok {
					paths[e.Path] = true
				}
			}
		}
		var lintErrs, lintWarns []string
		for p := range paths {
			for _, f := range lintByPath[p] {
				switch f.Severity {
				case diag.Error:
					lintErrs = append(lintErrs, f.Message)
				case diag.Warning:
					lintWarns = append(lintWarns, f.Message)
				}
			}
		}
		sort.Strings(lintErrs)
		sort.Strings(lintWarns)
		switch {
		case sc == nil:
			plan.State, plan.Says = CellProblem, "In the outline but has no scene page"
		case len(lintErrs) > 0:
			plan.State, plan.Says, plan.Details = CellProblem, countWords(len(lintErrs), "problem")+" in the plan", lintErrs
		case len(lintWarns) > 0:
			plan.Says, plan.Details = "Planned, with "+countWords(len(lintWarns), "warning"), lintWarns
		}
		cells[StagePlan] = plan

		// Packet: compiles at HEAD, and matches what the latest run was
		// written from.
		pc := Cell{Stage: StagePacket, Link: plan.Link}
		var now *packet.Packet
		if sc != nil {
			now, err = packet.Compile(b, head.Derivation, bookName, scene)
		}
		var over *packet.BudgetError
		switch {
		case sc == nil:
			pc.State, pc.Says = CellWaiting, ""
		case err != nil && !errors.As(err, &over):
			pc.State, pc.Says, pc.Details = CellProblem, "Does not compile", []string{err.Error()}
		case err != nil:
			pc.State, pc.Says = CellProblem, fmt.Sprintf("Too long for the writer: %d of %d tokens", now.Tokens, now.Budget)
		case latest == nil:
			pc.State, pc.Says = CellOpen, "Ready, not written yet"
		case latest.cfg.Canon.Commit == b.Rev:
			pc.State, pc.Says = CellDone, "Written from the current plan"
		default:
			then, lerr := lintAt(latest.cfg.Canon.Commit)
			var old *packet.Packet
			if lerr == nil {
				old, _ = packet.Compile(then.Book, then.Derivation, bookName, scene)
			}
			changed := changedInputs(old, now, b)
			if old != nil && len(changed) == 0 {
				pc.State, pc.Says = CellDone, "Written from the current plan"
			} else {
				pc.State, pc.Says, pc.Details = CellStale, "The plan changed since it was written", changed
				row.Stale = true
			}
		}
		cells[StagePacket] = pc

		// Written, checked, triaged and settled read the latest run.
		if latest == nil {
			for _, st := range []string{StageWritten, StageChecked, StageTriaged, StageSettled} {
				cells[st] = Cell{Stage: st, State: CellWaiting}
			}
		} else {
			runCells(store, bookName, latest, scene, acts, cells)
		}
		for _, st := range Stages {
			c := cells[st]
			if row.Stale && c.State == CellDone && st != StagePlan {
				c.State = CellStale
			}
			row.Cells = append(row.Cells, c)
			if c.State == CellDone {
				v.Counts[st]++
			}
		}
		row.Status = rowStatus(row, cells)
		v.Rows = append(v.Rows, row)
	}
	for _, r := range runs {
		v.Outside = append(v.Outside, runOutside(store, r))
	}
	return v, nil
}

// runCells fills the written, checked, triaged and settled cells from a
// scene's latest run.
func runCells(store bookstore.Store, bookName string, r *pipelineRun, scene string, acts activityIndex, cells map[string]Cell) {
	runLink := "/b/" + bookName + "/run/" + r.id
	sceneLink := runLink + "/scene/" + scene
	read := func(rel string) ([]byte, bool) {
		data, err := store.ReadRun(r.id, rel)
		return data, err == nil
	}
	_, written := read("prose/" + scene + ".md")
	w := Cell{Stage: StageWritten, Link: sceneLink}
	key := r.id + "/" + scene
	switch {
	case written:
		w.State, w.Says = CellDone, "Written in run "+r.id
		if e, ok := acts.written[key]; ok && e.Words != nil {
			w.Says = fmt.Sprintf("%d words in run %s", *e.Words, r.id)
		}
	case acts.writing[key]:
		w.State, w.Says = CellWorking, "Being written now"
		if data, ok := read(LivePath(scene)); ok {
			if n := len(strings.Fields(LiveProse(string(data)))); n > 0 {
				w.Says = fmt.Sprintf("Being written now: %d words so far", n)
			}
		}
	case acts.failed[key] != "":
		w.State, w.Says, w.Details = CellProblem, "Writing failed", []string{acts.failed[key]}
	default:
		w.State, w.Says, w.Link = CellOpen, "Not written yet in run "+r.id, runLink
		if req, ok := stopAsked(store, r.id); ok {
			w.Says = "Run " + r.id + " was stopped by " + req.By
		}
	}
	cells[StageWritten] = w
	if !written {
		for _, st := range []string{StageChecked, StageTriaged, StageSettled} {
			cells[st] = Cell{Stage: st, State: CellWaiting}
		}
		return
	}

	// Checked: each checker the run has has checked the scene.
	expected := []string{CheckLength, CheckPolish}
	for _, n := range []string{CheckSpec, CheckContinuity} {
		if _, ok := r.cfg.Roles.Checkers[n]; ok {
			expected = append(expected, n)
		}
	}
	findingsData, checkedAny := read("findings/" + scene + ".yml")
	ran := acts.checked[key]
	var missing []string
	for _, n := range expected {
		if !ran[n] {
			missing = append(missing, n)
		}
	}
	c := Cell{Stage: StageChecked, Link: sceneLink}
	switch {
	case acts.checking[r.id]:
		c.State, c.Says = CellWorking, "Being checked now"
	case !checkedAny:
		c.State, c.Says = CellOpen, "Not checked yet"
	case len(ran) == 0:
		// Checked before the activity log said which checkers ran.
		c.State, c.Says = CellDone, "Checked"
	case len(missing) > 0:
		c.State, c.Says, c.Details = CellOpen, "Not checked for "+strings.Join(missing, ", "), nil
	default:
		c.State, c.Says = CellDone, "Checked by "+strings.Join(expected, ", ")
	}
	var findings []check.Finding
	if checkedAny {
		findings, _ = check.ParseFindings(findingsData)
	}
	errorsOpen := 0
	for _, f := range findings {
		if !f.Dropped && f.Severity == "error" {
			errorsOpen++
		}
	}
	if c.State == CellDone && errorsOpen > 0 {
		c.Says += "; " + countWords(errorsOpen, "error") + " found"
	}
	cells[StageChecked] = c

	// Triaged: every invention has a verdict.
	var inventions []writer.Invention
	if data, ok := read("inventions/" + scene + ".yml"); ok {
		_ = yaml.Unmarshal(data, &inventions)
	}
	tf := triage.File{}
	if data, ok := read("triage/" + scene + ".yml"); ok {
		if f, err := triage.Parse(data); err == nil {
			tf = f
		}
	}
	untriaged, outside := 0, []string{}
	for _, inv := range inventions {
		v, ok := tf[inv.ID]
		switch {
		case !ok || v.Verdict == "":
			untriaged++
		case v.Verdict == triage.CanonFix && v.Commit != "":
			// answered by the canon commit
		case v.Verdict != triage.Latitude:
			outside = append(outside, fmt.Sprintf("%s (%s): %s", inv.ID, v.Verdict, inv.What))
		}
	}
	t := Cell{Stage: StageTriaged, Link: sceneLink + "#inventions"}
	switch {
	case len(inventions) == 0:
		t.State, t.Says = CellDone, "No inventions"
	case untriaged > 0:
		t.State, t.Says = CellOpen, fmt.Sprintf("%s of %d waiting for a verdict", countWords(untriaged, "invention"), len(inventions))
	default:
		t.State, t.Says = CellDone, fmt.Sprintf("All %d inventions have a verdict", len(inventions))
	}
	cells[StageTriaged] = t

	// Settled: nothing outside latitude or in error is left unanswered.
	st := Cell{Stage: StageSettled, Link: sceneLink}
	var open []string
	open = append(open, outside...)
	for _, f := range findings {
		if !f.Dropped && f.Severity == "error" {
			open = append(open, fmt.Sprintf("%s: %s", f.ID, f.Rule))
		}
	}
	switch {
	case t.State != CellDone || c.State != CellDone:
		st.State = CellWaiting
	case len(open) > 0:
		st.State, st.Says, st.Details = CellOpen, countWords(len(open), "thing")+" still open", open
	default:
		st.State, st.Says = CellDone, "Settled"
	}
	cells[StageSettled] = st
}

// runOutside counts a run's inventions outside latitude.
func runOutside(store bookstore.Store, r pipelineRun) RunOutside {
	out := RunOutside{Run: r.id, Writer: r.cfg.Roles.Writer.Runner + " " + r.cfg.Roles.Writer.Model}
	for _, scene := range r.cfg.Scenes {
		data, err := store.ReadRun(r.id, "inventions/"+scene+".yml")
		if err != nil {
			continue
		}
		out.Scenes++
		var inventions []writer.Invention
		_ = yaml.Unmarshal(data, &inventions)
		tf := triage.File{}
		if data, err := store.ReadRun(r.id, "triage/"+scene+".yml"); err == nil {
			if f, err := triage.Parse(data); err == nil {
				tf = f
			}
		}
		for _, inv := range inventions {
			v, ok := tf[inv.ID]
			switch {
			case !ok || v.Verdict == "":
				out.Untriaged++
			case v.Verdict != triage.Latitude:
				out.Outside++
			}
		}
	}
	return out
}

// rowStatus says what a scene needs next, in words.
func rowStatus(row PipelineRow, cells map[string]Cell) string {
	if row.Stale {
		return "Needs rewriting: the plan changed"
	}
	for _, st := range Stages {
		c := cells[st]
		switch c.State {
		case CellProblem:
			return c.Says
		case CellWorking:
			return c.Says
		case CellOpen:
			switch st {
			case StagePacket:
				return "Ready to write"
			case StageWritten:
				return "Waiting to be written"
			case StageChecked:
				return "Waiting to be checked"
			case StageTriaged:
				return "Waiting for verdicts"
			case StageSettled:
				return "Needs a fix: " + c.Says
			}
		}
	}
	return "Settled"
}

// changedInputs names the pages whose content differs between the packet
// a scene was written from and its packet now, by title.
func changedInputs(old, now *packet.Packet, b *canon.Book) []string {
	if old == nil {
		return []string{"The scene could not be compiled from the plan it was written from."}
	}
	before := map[string]string{}
	for _, in := range old.Inputs {
		before[in.Path] = in.Blob
	}
	name := func(in packet.Input) string {
		if t := title(b, in.ID); t != "" {
			return t
		}
		return in.Path
	}
	var out []string
	seen := map[string]bool{}
	for _, in := range now.Inputs {
		seen[in.Path] = true
		blob, ok := before[in.Path]
		switch {
		case !ok:
			out = append(out, name(in)+" now bears on it")
		case blob != in.Blob:
			out = append(out, name(in)+" changed")
		}
	}
	for _, in := range old.Inputs {
		if !seen[in.Path] {
			out = append(out, name(in)+" no longer bears on it")
		}
	}
	sort.Strings(out)
	return out
}

func countWords(n int, word string) string { return plural(n, word) }

// activityIndex is what the board reads from the activity log. Keys are
// run/scene.
type activityIndex struct {
	written  map[string]activity.Entry  // its last written event
	writing  map[string]bool            // being written by a running operation
	failed   map[string]string          // writing failed, and why
	checked  map[string]map[string]bool // checkers that checked it
	checking map[string]bool            // runs being checked by a running operation
}

func readActivity(entries []activity.Entry, alive activity.Alive) activityIndex {
	ix := activityIndex{written: map[string]activity.Entry{}, writing: map[string]bool{}, failed: map[string]string{},
		checked: map[string]map[string]bool{}, checking: map[string]bool{}}
	ops := map[string]activity.Op{}
	for _, o := range activity.Ops(entries, alive) {
		ops[o.ID] = o
	}
	inFlight := map[string]string{} // run/scene -> op writing it, not yet written
	for _, e := range entries {
		key := e.Run + "/" + e.Scene
		switch e.Event {
		case activity.Writing:
			inFlight[key] = e.Op
		case activity.Written:
			ix.written[key] = e
			delete(inFlight, key)
			delete(ix.failed, key)
		case activity.Checked:
			if e.Findings != nil {
				if ix.checked[key] == nil {
					ix.checked[key] = map[string]bool{}
				}
				ix.checked[key][e.Checker] = true
			}
		case activity.Checking:
			if ops[e.Op].State == activity.Running {
				ix.checking[e.Run] = true
			}
		}
	}
	for key, op := range inFlight {
		switch o := ops[op]; o.State {
		case activity.Running:
			ix.writing[key] = true
		case activity.Failed:
			ix.failed[key] = o.Last.Text
		}
	}
	return ix
}
