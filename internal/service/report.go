package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/activity"
	"novel-crew/internal/canon"
	"novel-crew/internal/check"
	"novel-crew/internal/report"
	"novel-crew/internal/triage"
)

// ReportResult is the outcome of novelist report.
type ReportResult struct {
	Report   report.Report   `json:"report"`
	Against  []report.Report `json:"against,omitempty"`
	Markdown string          `json:"-"`
	// Path is where report.md was written.
	Path string `json:"path"`
}

// Report counts a run, compares it with other runs when against is given, and
// writes report.md into the run.
func (s *Service) Report(ctx context.Context, bookName, runID string, against ...string) (ReportResult, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return ReportResult{}, err
	}
	var others []string
	for _, a := range against {
		if a != "" {
			others = append(others, a)
		}
	}
	ctx, op, owned := s.begin(ctx, book, "report", runID, "reporting on run "+runID)
	res, err := s.report(ctx, bookName, runID, others)
	if err == nil {
		text := "Wrote the report for run " + runID
		if len(others) == 1 {
			text += ", compared with run " + others[0]
		} else if len(others) > 1 {
			text += fmt.Sprintf(", compared with %d runs", len(others))
		}
		op.say(activity.Entry{Event: activity.Reported, Run: runID, Text: text})
	}
	return res, op.end(ctx, owned, runID, err, "")
}

func (s *Service) report(ctx context.Context, bookName, runID string, against []string) (ReportResult, error) {
	r, err := s.build(ctx, bookName, runID)
	if err != nil {
		return ReportResult{}, err
	}
	res := ReportResult{Report: r}
	for _, other := range against {
		o, err := s.build(ctx, bookName, other)
		if err != nil {
			return ReportResult{}, err
		}
		res.Against = append(res.Against, o)
	}
	res.Markdown = r.Markdown(res.Against...)
	book, _ := s.storeOf(bookName)
	store := s.deps.Books(book)
	if err := store.WriteRun(runID, "report.md", []byte(res.Markdown)); err != nil {
		return ReportResult{}, err
	}
	res.Path = store.RunPath(runID, "report.md")
	return res, nil
}

func (s *Service) build(ctx context.Context, bookName, runID string) (report.Report, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return report.Report{}, err
	}
	store := s.deps.Books(book)
	cfg, err := readRun(store, bookName, runID)
	if err != nil {
		return report.Report{}, err
	}
	res, err := s.lint(ctx, bookName, cfg.Canon.Commit)
	if err != nil {
		return report.Report{}, err
	}
	var descends triage.Descends
	if h, ok := s.deps.Canon(book).(canon.History); ok {
		descends = func(commit string) (bool, error) { return h.Descends(ctx, commit, cfg.Canon.Commit) }
	}
	d := report.RunData{Book: bookName, Run: runID, Canon: cfg.Canon.Commit, Created: cfg.Created, Format: cfg.Compiler}
	w := cfg.Roles.Writer
	d.Writer = fmt.Sprintf("%s %s (%s)", w.Runner, w.Model, w.Prompt)
	for _, n := range sortedNames(cfg.Roles.Checkers) {
		c := cfg.Roles.Checkers[n]
		d.Checkers = append(d.Checkers, fmt.Sprintf("%s: %s %s (%s)", n, c.Runner, c.Model, c.Prompt))
		d.CheckerNames = append(d.CheckerNames, n)
	}
	read := func(rel string) ([]byte, bool, error) {
		data, err := store.ReadRun(runID, rel)
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return data, err == nil, err
	}
	for _, id := range cfg.Scenes {
		sd := report.SceneData{ID: id, Triaged: map[string]string{}}
		if sc, ok := res.Book.Scenes[id]; ok {
			sd.Length = sc.Length
		}
		prose, ok, err := read("prose/" + id + ".md")
		if err != nil {
			return report.Report{}, err
		}
		sd.Written, sd.Words = ok, check.Words(string(prose))
		if data, ok, err := read("inventions/" + id + ".yml"); err != nil {
			return report.Report{}, err
		} else if ok {
			if err := yaml.Unmarshal(data, &sd.Inventions); err != nil {
				return report.Report{}, fmt.Errorf("%s inventions: %w", id, err)
			}
		}
		if data, ok, err := read("triage/" + id + ".yml"); err != nil {
			return report.Report{}, err
		} else if ok {
			f, err := triage.Parse(data)
			if err != nil {
				sd.TriageProblems = []string{"the triage file does not parse: " + err.Error()}
			} else {
				var latitude []string
				if sc, ok := res.Book.Scenes[id]; ok {
					latitude = sc.Latitude
				}
				sd.TriageProblems = triage.Check(f, sd.Inventions, latitude, descends)
				for inv, v := range f {
					sd.Triaged[inv] = v.Verdict
				}
			}
		}
		if data, ok, err := read("findings/" + id + ".yml"); err != nil {
			return report.Report{}, err
		} else if ok {
			if sd.Findings, err = check.ParseFindings(data); err != nil {
				return report.Report{}, fmt.Errorf("%s findings: %w", id, err)
			}
		}
		if data, ok, err := read("polish/" + id + ".yml"); err != nil {
			return report.Report{}, err
		} else if ok {
			var st check.PolishStats
			if err := yaml.Unmarshal(data, &st); err != nil {
				return report.Report{}, fmt.Errorf("%s polish: %w", id, err)
			}
			sd.Polish = &st
		}
		d.Scenes = append(d.Scenes, sd)
	}
	if data, ok, err := read("usage.jsonl"); err != nil {
		return report.Report{}, err
	} else if ok {
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			var c report.Call
			if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
				return report.Report{}, fmt.Errorf("usage.jsonl: %w", err)
			}
			d.Calls = append(d.Calls, c)
		}
	}
	sort.SliceStable(d.Calls, func(i, j int) bool { return d.Calls[i].Role < d.Calls[j].Role })
	return report.Build(d), nil
}
