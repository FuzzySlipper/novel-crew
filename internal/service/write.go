package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"novel-crew/internal/activity"
	"novel-crew/internal/bookstore"
	"novel-crew/internal/canon"
	"novel-crew/internal/config"
	"novel-crew/internal/model"
	"novel-crew/internal/packet"
	"novel-crew/internal/runconfig"
	"novel-crew/internal/writer"
	"novel-crew/prompts"
)

// Write outcomes per scene.
const (
	Skipped = "skipped" // already written in this run
	Wrote   = "written"
)

// WriteResult is one scene's write outcome.
type WriteResult struct {
	Scene      string   `json:"scene"`
	Status     string   `json:"status"`
	Attempts   int      `json:"attempts"`
	Words      int      `json:"words"`
	Inventions int      `json:"inventions"`
	Unanchored int      `json:"unanchored"`
	Input      int      `json:"input_tokens"`
	Output     int      `json:"output_tokens"`
	CostUSD    *float64 `json:"cost_usd"`
	Error      string   `json:"error,omitempty"`
}

// WriteReport is the outcome of novelist write.
type WriteReport struct {
	Book   string        `json:"book"`
	Run    string        `json:"run"`
	Scenes []WriteResult `json:"scenes"`
	// CostUSD sums the calls' costs; nil when any call's cost is unknown.
	CostUSD *float64 `json:"cost_usd"`
	// Stopped says why the run stopped before its last scene, if it did.
	Stopped string `json:"stopped,omitempty"`
}

// Failed reports whether a scene failed.
func (r WriteReport) Failed() bool { return r.Stopped != "" }

// RunReport is the outcome of novelist run.
type RunReport struct {
	Compile CompileReport `json:"compile"`
	// Write is empty when compile failed and no run was made.
	Write *WriteReport `json:"write,omitempty"`
	// Check is empty when writing stopped early.
	Check *CheckReport `json:"check,omitempty"`
}

// Failed reports whether compile, write or check failed.
func (r RunReport) Failed() bool {
	return r.Compile.Failed() || r.Write == nil || r.Write.Failed() || r.Check == nil || r.Check.Failed()
}

// usageLine is one line of usage.jsonl.
type usageLine struct {
	Time    string `json:"time"`
	Role    string `json:"role"`
	Scene   string `json:"scene"`
	Attempt int    `json:"attempt"`
	Runner  string `json:"runner"`
	model.Usage
	DurationMS int64  `json:"duration_ms"`
	OK         bool   `json:"ok"`
	Error      string `json:"error,omitempty"`
}

// Run creates a run from a run config and writes it: it compiles the
// scenes, records run.yml, then writes every scene in reading order.
// rangeSpec, when set, replaces the config's scenes.
func (s *Service) Run(ctx context.Context, bookName string, configData []byte, rangeSpec string) (RunReport, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return RunReport{}, err
	}
	ctx, op, owned := s.begin(ctx, book, "run", "", "making a run")
	r, err := s.run(ctx, op, bookName, configData, rangeSpec)
	run, failure := "", ""
	if r.Write != nil {
		run = r.Write.Run
	}
	switch {
	case r.Compile.Failed():
		failure = "the scenes did not compile"
	case r.Write != nil && r.Write.Failed():
		failure = r.Write.Stopped
	case r.Check != nil && r.Check.Failed():
		failure = "a checker failed"
	}
	return r, op.end(ctx, owned, run, err, failure)
}

func (s *Service) run(ctx context.Context, op *operation, bookName string, configData []byte, rangeSpec string) (RunReport, error) {
	cfg, err := runconfig.Parse(configData)
	if err != nil {
		return RunReport{}, &UsageError{fmt.Sprintf("run config: %v", err)}
	}
	if cfg.ID != "" || cfg.Created != "" || cfg.Compiler != 0 {
		return RunReport{}, &UsageError{"run config: id, created and compiler are filled in by novelist; leave them out"}
	}
	if cfg.Book != "" && cfg.Book != bookName {
		return RunReport{}, &UsageError{fmt.Sprintf("run config is for book %s, not %s", cfg.Book, bookName)}
	}
	_, sum, err := prompts.Get(cfg.Roles.Writer.Prompt)
	if err != nil {
		return RunReport{}, &UsageError{fmt.Sprintf("roles.writer: %v", err)}
	}
	if _, err := s.deps.Runners(cfg.Roles.Writer.Runner); err != nil {
		return RunReport{}, err
	}
	for name, role := range cfg.Roles.Checkers {
		if !modelCheckers[name] {
			return RunReport{}, &UsageError{fmt.Sprintf("roles.checkers: %q is not a checker that takes a model (polish, spec, continuity)", name)}
		}
		_, csum, err := prompts.Get(role.Prompt)
		if err != nil {
			return RunReport{}, &UsageError{fmt.Sprintf("roles.checkers.%s: %v", name, err)}
		}
		role.PromptSHA256 = csum
		cfg.Roles.Checkers[name] = role
	}
	if rangeSpec == "" {
		rangeSpec = strings.Join(cfg.Scenes, ",")
	}
	c, err := s.compile(ctx, bookName, cfg.Canon.Commit, rangeSpec)
	if err != nil {
		return RunReport{}, err
	}
	report := RunReport{Compile: c.report}
	op.say(compiledEntry(c.report))
	if c.report.Failed() {
		return report, nil
	}
	now := s.deps.Clock().UTC()
	cfg.Book = bookName
	cfg.Canon.Commit = c.report.Canon
	cfg.Compiler = packet.Format
	cfg.Scenes = nil
	for _, r := range c.report.Scenes {
		cfg.Scenes = append(cfg.Scenes, r.Scene)
	}
	cfg.Roles.Writer.PromptSHA256 = sum
	cfg.Created = now.Format(time.RFC3339)
	id, err := s.deps.Books(c.book).CreateRun(now.Format("20060102"), func(id string) []byte {
		cfg.ID = id
		return cfg.Marshal()
	})
	if err != nil {
		return report, err
	}
	op.say(activity.Entry{Event: activity.RunMade, Run: id, Text: fmt.Sprintf("Made run %s: %s at canon %s, written by %s %s", id, plural(len(cfg.Scenes), "scene"), shortRev(cfg.Canon.Commit), cfg.Roles.Writer.Runner, cfg.Roles.Writer.Model)})
	w, err := s.Write(ctx, bookName, id, "")
	report.Write = &w
	if err != nil || w.Failed() {
		return report, err
	}
	chk, err := s.Check(ctx, bookName, id, nil, "", nil)
	report.Check = &chk
	return report, err
}

// Write writes a run's scenes that are not written yet, in reading order,
// stopping at the first that fails. rangeSpec limits it to some of the
// run's scenes.
func (s *Service) Write(ctx context.Context, bookName, runID, rangeSpec string) (WriteReport, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return WriteReport{}, err
	}
	ctx, op, owned := s.begin(ctx, book, "write", runID, "writing run "+runID)
	r, err := s.write(ctx, op, book, bookName, runID, rangeSpec)
	return r, op.end(ctx, owned, runID, err, r.Stopped)
}

func (s *Service) write(ctx context.Context, op *operation, book config.Book, bookName, runID, rangeSpec string) (WriteReport, error) {
	store := s.deps.Books(book)
	cfg, err := readRun(store, bookName, runID)
	if err != nil {
		return WriteReport{}, err
	}
	role := cfg.Roles.Writer
	system, sum, err := prompts.Get(role.Prompt)
	if err != nil {
		return WriteReport{}, err
	}
	if sum != role.PromptSHA256 {
		return WriteReport{}, &UsageError{fmt.Sprintf("prompt %s has changed since run %s was made; prompts are never edited once used, so add a new version and start a new run", role.Prompt, runID)}
	}
	if cfg.Compiler != packet.Format {
		return WriteReport{}, &UsageError{fmt.Sprintf("run %s was made with packet format %d and this novelist builds format %d; start a new run", runID, cfg.Compiler, packet.Format)}
	}
	runner, err := s.deps.Runners(role.Runner)
	if err != nil {
		return WriteReport{}, err
	}
	targets, err := ParseRange(rangeSpec, cfg.Scenes)
	if err != nil {
		return WriteReport{}, err
	}
	// Recompiling at the run's commit gives the packets (from cache when
	// they are there) and the book's reading order.
	c, err := s.compile(ctx, bookName, cfg.Canon.Commit, strings.Join(cfg.Scenes, ","))
	if err != nil {
		return WriteReport{}, err
	}
	report := WriteReport{Book: bookName, Run: runID, Scenes: []WriteResult{}}
	if c.report.Failed() {
		report.Stopped = "the run's packets no longer compile: run novelist compile at " + cfg.Canon.Commit
		return report, nil
	}
	if c.report.Canon != cfg.Canon.Commit {
		return WriteReport{}, fmt.Errorf("run %s is pinned to %s but compiled %s", runID, cfg.Canon.Commit, c.report.Canon)
	}

	inRun := map[string]bool{}
	for _, id := range cfg.Scenes {
		inRun[id] = true
	}
	previous := map[string]string{}
	order := c.res.Book.ReadingOrder
	for i := 1; i < len(order); i++ {
		previous[order[i]] = order[i-1]
	}
	if err := resume(op, store, runID); err != nil {
		return WriteReport{}, err
	}
	w := sceneWriter{s: s, op: op, store: store, cfg: cfg, runner: runner, system: system, scenes: c.res.Book.Scenes}
	allCosts := true
	var total float64
	for _, scene := range targets {
		if why, stop := op.shouldStop(ctx, store, runID); stop {
			report.Stopped = fmt.Sprintf("stopped before %s: %s", scene, why)
			break
		}
		result := WriteResult{Scene: scene}
		if _, err := store.ReadRun(runID, "prose/"+scene+".md"); err == nil {
			result.Status = Skipped
			report.Scenes = append(report.Scenes, result)
			continue
		}
		op.say(activity.Entry{Event: activity.Writing, Run: runID, Scene: scene, Text: "Writing " + scene})
		tail, err := w.tail(scene, previous[scene], inRun)
		if err == nil {
			err = w.write(ctx, scene, packet.Body(c.packets[scene].Text), tail, &result)
		}
		if result.CostUSD != nil {
			total += *result.CostUSD
		} else if result.Attempts > 0 {
			allCosts = false
		}
		report.Scenes = append(report.Scenes, result)
		if err != nil {
			result.Status, result.Error = Failed, err.Error()
			report.Scenes[len(report.Scenes)-1] = result
			report.Stopped = fmt.Sprintf("%s failed, so the scenes after it were not written: %v", scene, err)
			break
		}
		op.say(activity.Entry{Event: activity.Written, Run: runID, Scene: scene,
			Text:  fmt.Sprintf("Wrote %s: %s, %s (%s)", scene, plural(result.Words, "word"), plural(result.Inventions, "invention"), costText(result.CostUSD)),
			Words: activity.Int(result.Words), Inventions: activity.Int(result.Inventions), Cost: activity.Cost(result.CostUSD)})
	}
	if allCosts {
		report.CostUSD = &total
	}
	return report, nil
}

type sceneWriter struct {
	s      *Service
	op     *operation
	store  bookstore.Store
	cfg    runconfig.Config
	runner model.Runner
	system string
	scenes map[string]*canon.Scene
}

// tail cuts the continuity tail from the previous scene in reading order.
func (w sceneWriter) tail(scene, prev string, inRun map[string]bool) (writer.Tail, error) {
	switch {
	case prev == "":
		return writer.Tail{None: "None: this is the book's first scene."}, nil
	case !inRun[prev]:
		return writer.Tail{None: fmt.Sprintf("None: the previous scene, %s, is not part of this run.", prev)}, nil
	}
	prose, err := w.store.ReadRun(w.cfg.ID, "prose/"+prev+".md")
	if errors.Is(err, os.ErrNotExist) {
		return writer.Tail{}, fmt.Errorf("%s comes before %s and is not written in this run yet", prev, scene)
	}
	if err != nil {
		return writer.Tail{}, err
	}
	return writer.Tail{Text: writer.CutTail(string(prose), w.cfg.TailWords), Scene: prev, Run: w.cfg.ID}, nil
}

// write writes one scene, with one retry for an unusable answer.
func (w sceneWriter) write(ctx context.Context, scene, body string, tail writer.Tail, result *WriteResult) error {
	id := w.cfg.ID
	message := writer.Message(body, tail)
	if err := w.store.WriteRun(id, "packets/"+scene+".md", []byte(message)); err != nil {
		return err
	}
	workspaceMode := w.cfg.Roles.Writer.Settings["mode"] == "workspace"
	var workDir string
	if workspaceMode {
		var err error
		workDir, err = w.prepareWorkspace(scene, message)
		if err != nil {
			return err
		}
		defer os.RemoveAll(workDir)
	}
	prompt := message
	if workspaceMode {
		prompt = workspacePrompt(nil)
	}
	var cost float64
	costKnown := true
	for attempt := 1; attempt <= 2; attempt++ {
		if why, stop := w.op.shouldStop(ctx, w.store, id); stop && attempt > 1 {
			return errors.New("stopped before asking again: " + why)
		}
		result.Attempts = attempt
		start := w.s.deps.Clock()
		live := w.live(scene)
		resp, err := w.runner.Run(ctx, model.Request{
			System: w.system, Prompt: prompt, Model: w.cfg.Roles.Writer.Model,
			Settings: w.cfg.Roles.Writer.Settings, WorkspaceDir: workDir, Partial: live,
		})
		if rerr := w.store.RemoveRun(id, LivePath(scene)); rerr != nil && err == nil {
			err = rerr
		}
		line := usageLine{
			Time: start.UTC().Format(time.RFC3339), Role: "writer", Scene: scene, Attempt: attempt,
			Runner: w.cfg.Roles.Writer.Runner, Usage: resp.Usage,
			DurationMS: w.s.deps.Clock().Sub(start).Milliseconds(), OK: err == nil,
		}
		if err != nil {
			line.Error = err.Error()
		}
		if line.Usage.Model == "" {
			line.Usage.Model = w.cfg.Roles.Writer.Model
		}
		encoded, _ := json.Marshal(line)
		if aerr := w.store.AppendRun(id, "usage.jsonl", append(encoded, '\n')); aerr != nil {
			return aerr
		}
		result.Input += resp.Usage.InputTokens
		result.Output += resp.Usage.OutputTokens
		if resp.Usage.CostUSD != nil {
			cost += *resp.Usage.CostUSD
		} else {
			costKnown = false
		}
		if costKnown {
			c := cost
			result.CostUSD = &c
		} else {
			result.CostUSD = nil
		}
		if err != nil {
			return err
		}
		answer := resp.Text
		if workspaceMode {
			if notes, nerr := os.ReadFile(filepath.Join(workDir, "notes.md")); nerr == nil && len(notes) > 0 {
				_ = w.store.WriteRun(id, fmt.Sprintf("attempts/%s-%d-notes.md", scene, attempt), notes)
			}
			answer = readWorkspaceAnswer(workDir)
		}
		if err := w.store.WriteRun(id, fmt.Sprintf("attempts/%s-%d.txt", scene, attempt), []byte(answer)); err != nil {
			return err
		}
		out, problems := writer.Parse(answer)
		if problems != nil {
			if attempt == 1 {
				w.op.say(activity.Entry{Event: activity.Retrying, Run: id, Scene: scene, Text: "The answer for " + scene + " could not be used (" + strings.Join(problems, "; ") + "), so asking once more"})
			}
			if attempt == 2 {
				return fmt.Errorf("the answer was unusable twice: %s", strings.Join(problems, "; "))
			}
			if workspaceMode {
				prompt = workspacePrompt(problems)
			} else {
				prompt = writer.Retry(message, problems)
			}
			continue
		}
		if err := w.store.WriteRun(id, "prose/"+scene+".md", []byte(out.Prose+"\n")); err != nil {
			return err
		}
		if err := w.store.WriteRun(id, "inventions/"+scene+".yml", writer.Ledger(out.Inventions)); err != nil {
			return err
		}
		result.Status = Wrote
		result.Words = len(strings.Fields(out.Prose))
		result.Inventions = len(out.Inventions)
		result.Unanchored = out.Unanchored()
		return nil
	}
	return nil
}

func (w sceneWriter) prepareWorkspace(scene, message string) (string, error) {
	dir, err := os.MkdirTemp("", "novelist-work-*")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "packet.md"), []byte(message), 0o644); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	bin := "novelist"
	if exe, err := os.Executable(); err == nil && exe != "" {
		bin = exe
	}
	var args []string
	if sc := w.scenes[scene]; sc != nil && sc.Length != nil {
		args = append(args, fmt.Sprintf("--target %d --tolerance %d", sc.Length.Words, sc.Length.Tolerance))
	}
	script := fmt.Sprintf("#!/bin/sh\nexec %q check-draft --prose prose.md --inventions inventions.json %s\n", bin, strings.Join(args, " "))
	if err := os.WriteFile(filepath.Join(dir, "check.sh"), []byte(script), 0o755); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func readWorkspaceAnswer(dir string) string {
	prose, perr := os.ReadFile(filepath.Join(dir, "prose.md"))
	inv, ierr := os.ReadFile(filepath.Join(dir, "inventions.json"))
	if perr != nil && ierr != nil {
		return ""
	}
	var b strings.Builder
	if perr == nil {
		b.WriteString("<prose>\n")
		b.Write(prose)
		b.WriteString("\n</prose>\n")
	}
	if ierr == nil {
		b.WriteString("<inventions>\n")
		b.Write(inv)
		b.WriteString("\n</inventions>\n")
	}
	return b.String()
}

func workspacePrompt(problems []string) string {
	if len(problems) == 0 {
		return "Your scratch workspace contains `packet.md` (this scene's packet and continuity tail) and `./check.sh` (a draft checker).\n\n" +
			"1. Read `packet.md`.\n" +
			"2. Optionally jot a short working `notes.md` for yourself (beats, props, facts to track).\n" +
			"3. Write the scene's prose to `prose.md` (plain paragraphs, no title or headings) and the invention ledger JSON array to `inventions.json`.\n" +
			"4. Run `./check.sh` to check formatting, word count against target, countable polish tics, and anchored passages. Revise `prose.md` and `inventions.json` until you are satisfied and `./check.sh` passes.\n" +
			"5. Reply with a brief confirmation when finished.\n"
	}
	var b strings.Builder
	b.WriteString("Your previous files in this workspace could not be used:\n")
	for _, p := range problems {
		b.WriteString("- " + p + "\n")
	}
	b.WriteString("\nFix `prose.md` and `inventions.json`, run `./check.sh` to verify, and reply when finished.\n")
	return b.String()
}

// LiveProse is the prose part of an answer still arriving: what follows
// <prose>, up to </prose> if it has come.
func LiveProse(sofar string) string {
	_, after, ok := strings.Cut(sofar, "<prose>")
	if !ok {
		return ""
	}
	prose, _, _ := strings.Cut(after, "</prose>")
	return strings.TrimSpace(prose)
}

// LivePath is where a scene's answer so far is kept while it is written.
func LivePath(scene string) string { return "live/" + scene + ".txt" }

// liveEvery is how often the answer so far is saved while it streams.
const liveEvery = 700 * time.Millisecond

// live returns the Partial callback for writing a scene: it keeps the
// answer so far in the run's live file, at most every liveEvery, for the
// pages to follow. A failure to save it never stops the writing.
func (w sceneWriter) live(scene string) func(string) {
	var last time.Time
	var mu sync.Mutex
	return func(sofar string) {
		mu.Lock()
		defer mu.Unlock()
		now := w.s.deps.Clock()
		if !last.IsZero() && now.Sub(last) < liveEvery {
			return
		}
		last = now
		_ = w.store.WriteRun(w.cfg.ID, LivePath(scene), []byte(sofar))
	}
}

func shortRev(rev string) string {
	if len(rev) > 12 {
		return rev[:12]
	}
	return rev
}

func costText(c *float64) string {
	if c == nil {
		return "cost unknown"
	}
	return fmt.Sprintf("$%.4f", *c)
}
