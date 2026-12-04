package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/activity"
	"novel-crew/internal/bookstore"
	"novel-crew/internal/check"
	"novel-crew/internal/config"
	"novel-crew/internal/model"
	"novel-crew/internal/runconfig"
	"novel-crew/internal/writer"
	"novel-crew/prompts"
)

// Checker names. length and the code half of polish need no model; spec,
// continuity and the figurative half of polish need a role in run.yml.
const (
	CheckLength     = "length"
	CheckPolish     = "polish"
	CheckSpec       = "spec"
	CheckContinuity = "continuity"
)

// modelCheckers are the checkers a role may be given.
var modelCheckers = map[string]bool{CheckPolish: true, CheckSpec: true, CheckContinuity: true}

// checkParallel is how many checker calls run at once.
const checkParallel = 4

// CheckResult is one checker's outcome on one scene.
type CheckResult struct {
	Scene    string   `json:"scene"`
	Checker  string   `json:"checker"`
	Status   string   `json:"status"` // checked or failed
	Errors   int      `json:"errors"`
	Warnings int      `json:"warnings"`
	Notes    int      `json:"notes"`
	Dropped  int      `json:"dropped"`
	CostUSD  *float64 `json:"cost_usd"`
	Error    string   `json:"error,omitempty"`
}

// CheckReport is the outcome of novelist check.
type CheckReport struct {
	Book     string        `json:"book"`
	Run      string        `json:"run"`
	Checkers []string      `json:"checkers"`
	Results  []CheckResult `json:"results"`
	// Unwritten are scenes in range that have no prose yet, so were not
	// checked.
	Unwritten []string `json:"unwritten,omitempty"`
	CostUSD   *float64 `json:"cost_usd"`
}

// Failed reports whether any checker failed on any scene.
func (r CheckReport) Failed() bool {
	for _, res := range r.Results {
		if res.Status == Failed {
			return true
		}
	}
	return false
}

// rolesFile is the file `check --roles` takes: checker roles to add to a run.
type rolesFile struct {
	Checkers map[string]runconfig.Role `yaml:"checkers"`
}

// addRoles adds checker roles to a run's config, refusing to change one it
// already has. It reports whether anything was added.
func addRoles(cfg *runconfig.Config, data []byte) (bool, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var rf rolesFile
	if err := dec.Decode(&rf); err != nil {
		return false, &UsageError{fmt.Sprintf("roles file: %v", err)}
	}
	added := false
	for _, name := range sortedNames(rf.Checkers) {
		role := rf.Checkers[name]
		if !modelCheckers[name] {
			return false, &UsageError{fmt.Sprintf("roles file: %q is not a checker that takes a model (polish, spec, continuity)", name)}
		}
		if !runconfig.Runners[role.Runner] {
			return false, &UsageError{fmt.Sprintf("roles file: checkers.%s runner %q is not known", name, role.Runner)}
		}
		_, sum, err := prompts.Get(role.Prompt)
		if err != nil {
			return false, &UsageError{fmt.Sprintf("roles file: checkers.%s: %v", name, err)}
		}
		role.PromptSHA256 = sum
		if old, ok := cfg.Roles.Checkers[name]; ok {
			if !reflect.DeepEqual(old, role) {
				return false, &UsageError{fmt.Sprintf("run %s already has a %s checker with different settings; a run's roles never change, so start a new run", cfg.ID, name)}
			}
			continue
		}
		if cfg.Roles.Checkers == nil {
			cfg.Roles.Checkers = map[string]runconfig.Role{}
		}
		cfg.Roles.Checkers[name] = role
		added = true
	}
	return added, nil
}

func sortedNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Check runs checkers over a run's written scenes. names picks checkers
// (default: length, polish, and every checker the run has a role for);
// rangeSpec limits the scenes; rolesData, if given, adds checker roles to
// the run first.
func (s *Service) Check(ctx context.Context, bookName, runID string, names []string, rangeSpec string, rolesData []byte) (CheckReport, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return CheckReport{}, err
	}
	ctx, op, owned := s.begin(ctx, book, "check", runID, "checking run "+runID)
	r, err := s.check(ctx, op, book, bookName, runID, names, rangeSpec, rolesData)
	failure := ""
	if r.Failed() {
		failure = "a checker failed"
	}
	return r, op.end(ctx, owned, runID, err, failure)
}

func (s *Service) check(ctx context.Context, op *operation, book config.Book, bookName, runID string, names []string, rangeSpec string, rolesData []byte) (CheckReport, error) {
	store := s.deps.Books(book)
	cfg, err := readRun(store, bookName, runID)
	if err != nil {
		return CheckReport{}, err
	}
	if rolesData != nil {
		added, err := addRoles(&cfg, rolesData)
		if err != nil {
			return CheckReport{}, err
		}
		if added {
			if err := store.WriteRun(runID, "run.yml", cfg.Marshal()); err != nil {
				return CheckReport{}, err
			}
		}
	}
	for name := range cfg.Roles.Checkers {
		if !modelCheckers[name] {
			return CheckReport{}, &UsageError{fmt.Sprintf("run %s has a role for %q, which is not a checker", runID, name)}
		}
	}

	available := []string{CheckLength, CheckPolish}
	for _, n := range []string{CheckSpec, CheckContinuity} {
		if _, ok := cfg.Roles.Checkers[n]; ok {
			available = append(available, n)
		}
	}
	if len(names) == 0 {
		names = available
	}
	roles := map[string]check.Role{}
	for _, n := range names {
		if !contains(available, n) {
			return CheckReport{}, &UsageError{fmt.Sprintf("run %s has no %s checker; add its role with --roles", runID, n)}
		}
		rc, ok := cfg.Roles.Checkers[n]
		if !ok {
			continue
		}
		system, sum, err := prompts.Get(rc.Prompt)
		if err != nil {
			return CheckReport{}, err
		}
		if sum != rc.PromptSHA256 {
			return CheckReport{}, &UsageError{fmt.Sprintf("prompt %s has changed since run %s recorded it; prompts are never edited once used, so add a new version and start a new run", rc.Prompt, runID)}
		}
		runner, err := s.deps.Runners(rc.Runner)
		if err != nil {
			return CheckReport{}, err
		}
		roles[n] = check.Role{Name: n, Prompt: rc.Prompt, System: system, Runner: runner, Model: rc.Model, Settings: rc.Settings}
	}

	targets, err := ParseRange(rangeSpec, cfg.Scenes)
	if err != nil {
		return CheckReport{}, err
	}
	// Checkers judge the prose against the packet the writer was given, as
	// the run stored it; canon gives the scene specs and budgets.
	res, err := s.lint(ctx, bookName, cfg.Canon.Commit)
	if err != nil {
		return CheckReport{}, err
	}

	report := CheckReport{Book: bookName, Run: runID, Checkers: names, Results: []CheckResult{}}
	var scenes []check.Scene
	for _, id := range targets {
		prose, err := store.ReadRun(runID, "prose/"+id+".md")
		if errors.Is(err, os.ErrNotExist) {
			report.Unwritten = append(report.Unwritten, id)
			continue
		}
		if err != nil {
			return CheckReport{}, err
		}
		message, err := store.ReadRun(runID, "packets/"+id+".md")
		if err != nil {
			return CheckReport{}, fmt.Errorf("%s has prose but no stored packet: %w", id, err)
		}
		scenes = append(scenes, check.Scene{
			ID: id, Prose: string(prose), Packet: writer.PacketOf(string(message)),
			Spec: res.Book.Scenes[id], Style: res.Book.Style,
		})
	}

	type task struct {
		scene   check.Scene
		checker string
	}
	type outcome struct {
		task
		findings []check.Finding
		polish   *check.PolishStats
		dropped  int
		cost     *float64
		err      error
	}
	var tasks []task
	for _, sc := range scenes {
		for _, n := range names {
			tasks = append(tasks, task{sc, n})
		}
	}
	if err := resume(op, store, runID); err != nil {
		return report, err
	}
	op.say(activity.Entry{Event: activity.Checking, Run: runID, Text: fmt.Sprintf("Checking %s with %s", plural(len(scenes), "scene"), strings.Join(names, ", "))})
	outcomes := make([]outcome, len(tasks))
	var mu sync.Mutex // serialises usage.jsonl appends
	sem := make(chan struct{}, checkParallel)
	var wg sync.WaitGroup
	for i, t := range tasks {
		wg.Add(1)
		go func(i int, t task) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			o := outcome{task: t}
			defer func() {
				e := activity.Entry{Event: activity.Checked, Run: runID, Scene: t.scene.ID, Checker: t.checker, Cost: activity.Cost(o.cost)}
				if o.err != nil {
					e.Text = fmt.Sprintf("The %s check of %s failed: %v", t.checker, t.scene.ID, o.err)
				} else {
					kept := 0
					for _, f := range o.findings {
						if !f.Dropped {
							kept++
						}
					}
					e.Findings = activity.Int(kept)
					e.Text = fmt.Sprintf("Checked %s for %s: %s", t.scene.ID, t.checker, plural(kept, "finding"))
				}
				op.say(e)
			}()
			if why, stop := op.shouldStop(ctx, store, runID); stop {
				o.err = errors.New("not checked: " + why)
				outcomes[i] = o
				return
			}
			costKnown, total := true, 0.0
			onCall := func(role check.Role) check.OnCall {
				return func(attempt int, resp model.Response, err error) {
					if resp.Usage.CostUSD != nil {
						total += *resp.Usage.CostUSD
					} else {
						costKnown = false
					}
					line := usageLine{
						Time: s.deps.Clock().UTC().Format(time.RFC3339), Role: "check/" + role.Name, Scene: t.scene.ID,
						Attempt: attempt, Runner: cfg.Roles.Checkers[role.Name].Runner, Usage: resp.Usage, OK: err == nil,
					}
					if line.Usage.Model == "" {
						line.Usage.Model = role.Model
					}
					if err != nil {
						line.Error = err.Error()
					}
					encoded, _ := json.Marshal(line)
					mu.Lock()
					defer mu.Unlock()
					if aerr := store.AppendRun(runID, "usage.jsonl", append(encoded, '\n')); aerr != nil && o.err == nil {
						o.err = aerr
					}
				}
			}
			calls := false
			switch t.checker {
			case CheckLength:
				o.findings = check.Length(t.scene)
			case CheckPolish:
				marks, dialogue := check.CodeMarks(t.scene.Prose)
				role, withModel := roles[CheckPolish]
				if withModel {
					calls = true
					more, dropped, err := check.ModelMarks(ctx, role, t.scene, onCall(role))
					if err != nil {
						o.err = err
						break
					}
					marks, o.dropped = append(marks, more...), dropped
				}
				stats, findings := check.Polish(t.scene, marks, dialogue, withModel)
				check.Number(CheckPolish, findings)
				o.findings, o.polish = findings, &stats
			default:
				calls = true
				role := roles[t.checker]
				findings, err := check.ModelFindings(ctx, role, t.scene, onCall(role))
				if err != nil {
					o.err = err
					break
				}
				o.findings = findings
			}
			if calls && costKnown {
				o.cost = &total
			} else if !calls {
				zero := 0.0
				o.cost = &zero
			}
			outcomes[i] = o
		}(i, t)
	}
	wg.Wait()

	allCosts, total := true, 0.0
	byScene := map[string][]outcome{}
	for _, o := range outcomes {
		byScene[o.scene.ID] = append(byScene[o.scene.ID], o)
		r := CheckResult{Scene: o.scene.ID, Checker: o.checker, Status: "checked", Dropped: o.dropped, CostUSD: o.cost}
		if o.cost != nil {
			total += *o.cost
		} else {
			allCosts = false
		}
		if o.err != nil {
			r.Status, r.Error = Failed, o.err.Error()
		}
		for _, f := range o.findings {
			switch {
			case f.Dropped:
				r.Dropped++
			case f.Severity == "error":
				r.Errors++
			case f.Severity == "warning":
				r.Warnings++
			default:
				r.Notes++
			}
		}
		report.Results = append(report.Results, r)
	}
	if allCosts {
		report.CostUSD = &total
	}
	for _, sc := range scenes {
		var replaced []string
		var fresh []check.Finding
		for _, o := range byScene[sc.ID] {
			if o.err != nil {
				continue // keep that checker's earlier findings
			}
			replaced = append(replaced, o.checker)
			fresh = append(fresh, o.findings...)
			if o.polish != nil {
				data, _ := yaml.Marshal(o.polish)
				if err := store.WriteRun(runID, "polish/"+sc.ID+".yml", data); err != nil {
					return report, err
				}
			}
		}
		existing, err := store.ReadRun(runID, "findings/"+sc.ID+".yml")
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return report, err
		}
		merged, err := check.Merge(existing, replaced, fresh)
		if err != nil {
			return report, fmt.Errorf("%s: %w", sc.ID, err)
		}
		if err := store.WriteRun(runID, "findings/"+sc.ID+".yml", merged); err != nil {
			return report, err
		}
	}
	return report, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// readRun reads and parses a run's run.yml.
func readRun(store bookstore.Store, bookName, runID string) (runconfig.Config, error) {
	data, err := store.ReadRun(runID, "run.yml")
	if errors.Is(err, os.ErrNotExist) {
		return runconfig.Config{}, &UsageError{fmt.Sprintf("book %s has no run %s", bookName, runID)}
	}
	if err != nil {
		return runconfig.Config{}, err
	}
	cfg, err := runconfig.Parse(data)
	if err != nil {
		return runconfig.Config{}, fmt.Errorf("run %s: run.yml: %w", runID, err)
	}
	return cfg, nil
}
