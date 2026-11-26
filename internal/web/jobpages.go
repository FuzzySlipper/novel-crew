package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"novel-crew/internal/runconfig"
	"novel-crew/internal/service"
)

// Preset is a writer the new-run page offers.
type Preset struct {
	Key   string
	Label string
	Role  runconfig.Role
}

// Presets are the writers Patch named for cheap runs and for trying other
// harnesses.
var Presets = []Preset{
	{"claude-haiku", "claude · haiku", runconfig.Role{Runner: "claude", Model: "haiku", Settings: map[string]string{"effort": "low"}, Prompt: "writer/v1"}},
	{"claude-sonnet", "claude · sonnet", runconfig.Role{Runner: "claude", Model: "sonnet", Settings: map[string]string{"effort": "low"}, Prompt: "writer/v1"}},
	{"codex-terra", "codex · gpt-6.1-terra", runconfig.Role{Runner: "codex", Model: "gpt-6.1-terra", Settings: map[string]string{"reasoning_effort": "low"}, Prompt: "writer/v1"}},
	{"agy-hydrogen", "agy · gemini-4-hydrogen", runconfig.Role{Runner: "agy", Model: "gemini-4-hydrogen", Settings: map[string]string{"effort": "low"}, Prompt: "writer/v1"}},
	{"dsh-flash", "dsh · deepseek-flash", runconfig.Role{Runner: "dsh", Model: "deepseek-flash", Prompt: "writer/v1"}},
}

// checkerRoles are the checkers the new-run page can add: haiku, cheap and
// tried on the fixture.
func checkerRoles() map[string]runconfig.Role {
	out := map[string]runconfig.Role{}
	for _, name := range []string{"spec", "continuity", "polish"} {
		out[name] = runconfig.Role{Runner: "claude", Model: "haiku", Settings: map[string]string{"effort": "low"}, Prompt: "check/" + name + "/v1"}
	}
	return out
}

type newRunPage struct {
	Presets []Preset
	Scenes  []string
	Busy    bool
}

func (s *Server) newRun(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w)
	if svc == nil {
		return
	}
	book := r.PathValue("book")
	v, err := svc.CanonView(r.Context(), book, "HEAD")
	if err != nil {
		s.fail(w, err)
		return
	}
	var scenes []string
	for _, ch := range v.Chapters {
		for _, sc := range ch.Scenes {
			scenes = append(scenes, sc.ID)
		}
	}
	busy := false
	for _, j := range s.jobs.List(book) {
		busy = busy || j.State == Running
	}
	s.render(w, "newrun", page{Title: "New runs", Book: book, Crumbs: bookCrumbs(book, Crumb{Text: "new runs"}), Data: newRunPage{Presets: Presets, Scenes: scenes, Busy: busy}})
}

// runConfig is one run to make: a label for the log and its run config.
type runConfig struct {
	label string
	data  []byte
}

func (s *Server) startRuns(w http.ResponseWriter, r *http.Request) {
	if !s.posted(w, r) {
		return
	}
	svc := s.svc(w)
	if svc == nil {
		return
	}
	book := r.PathValue("book")
	scenes := strings.TrimSpace(r.PostForm.Get("scenes"))
	canonRev := strings.TrimSpace(r.PostForm.Get("canon"))
	var configs []runConfig
	for _, key := range r.PostForm["writer"] {
		for _, p := range Presets {
			if p.Key != key {
				continue
			}
			cfg := runconfig.Config{Canon: runconfig.Canon{Commit: canonRev}, Roles: runconfig.Roles{Writer: p.Role}}
			if r.PostForm.Get("checkers") != "" {
				cfg.Roles.Checkers = checkerRoles()
			}
			configs = append(configs, runConfig{label: p.Label, data: cfg.Marshal()})
		}
	}
	if custom := strings.TrimSpace(r.PostForm.Get("custom")); custom != "" {
		configs = append(configs, runConfig{label: "custom run config", data: []byte(custom)})
	}
	if len(configs) == 0 {
		s.fail(w, &service.UsageError{Msg: "pick at least one writer, or give a run config"})
		return
	}
	var labels []string
	for _, c := range configs {
		labels = append(labels, c.label)
	}
	title := "New runs: " + strings.Join(labels, ", ")
	if scenes != "" {
		title += " (" + scenes + ")"
	}
	s.start(w, r, book, title, svc, func(ctx context.Context, svc *service.Service, log *JobLog) error {
		var failed []string
		for _, c := range configs {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Say("starting a run with %s", c.label)
			rep, err := svc.Run(ctx, book, c.data, scenes)
			switch {
			case err != nil:
				log.Say("%s: %v", c.label, err)
				failed = append(failed, c.label)
				continue
			case rep.Write == nil:
				log.Say("%s: compile failed, so no run was made", c.label)
				failed = append(failed, c.label)
				continue
			case rep.Failed():
				failed = append(failed, c.label)
				if rep.Write.Stopped != "" {
					log.Say("%s: run %s stopped: %s", c.label, rep.Write.Run, rep.Write.Stopped)
				}
			}
			if _, err := svc.Report(ctx, book, rep.Write.Run, ""); err == nil {
				log.Say("report.md written for run %s", rep.Write.Run)
			}
		}
		if len(failed) > 0 {
			return fmt.Errorf("not every run finished cleanly: %s", strings.Join(failed, ", "))
		}
		return nil
	})
}

func (s *Server) writeRun(w http.ResponseWriter, r *http.Request) {
	if !s.posted(w, r) {
		return
	}
	svc := s.svc(w)
	if svc == nil {
		return
	}
	book, run := r.PathValue("book"), r.PathValue("run")
	s.start(w, r, book, "Write the rest of run "+run, svc, func(ctx context.Context, svc *service.Service, log *JobLog) error {
		rep, err := svc.Write(ctx, book, run, "")
		if err != nil {
			return err
		}
		if _, err := svc.Report(ctx, book, run, ""); err == nil {
			log.Say("report.md written")
		}
		if rep.Stopped != "" {
			return errors.New(rep.Stopped)
		}
		return nil
	})
}

func (s *Server) checkRun(w http.ResponseWriter, r *http.Request) {
	if !s.posted(w, r) {
		return
	}
	svc := s.svc(w)
	if svc == nil {
		return
	}
	book, run := r.PathValue("book"), r.PathValue("run")
	var roles []byte
	if r.PostForm.Get("add_checkers") != "" {
		roles = runconfig.Config{Roles: runconfig.Roles{Checkers: checkerRoles()}}.CheckersYAML()
	}
	s.start(w, r, book, "Check run "+run, svc, func(ctx context.Context, svc *service.Service, log *JobLog) error {
		rep, err := svc.Check(ctx, book, run, nil, "", roles)
		if err != nil {
			return err
		}
		if _, err := svc.Report(ctx, book, run, ""); err == nil {
			log.Say("report.md written")
		}
		if rep.Failed() {
			return errors.New("a checker failed on at least one scene")
		}
		return nil
	})
}

// posted parses a form and refuses one posted from another site.
func (s *Server) posted(w http.ResponseWriter, r *http.Request) bool {
	if !sameOrigin(r) {
		http.Error(w, "this can only be done from novelist's own pages", http.StatusForbidden)
		return false
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func (s *Server) start(w http.ResponseWriter, r *http.Request, book, title string, svc *service.Service, work Work) {
	if _, err := svc.CanonView(r.Context(), book, "HEAD"); err != nil {
		s.fail(w, err)
		return
	}
	id, err := s.jobs.Start(book, title, svc, work)
	if errors.Is(err, ErrBusy) {
		w.WriteHeader(http.StatusConflict)
		s.render(w, "error", page{Title: "Busy", Data: err.Error()})
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/jobs/%d", id), http.StatusSeeOther)
}

func (s *Server) jobID(w http.ResponseWriter, r *http.Request) (Job, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	job, ok := s.jobs.Get(id)
	if err != nil || !ok {
		s.fail(w, &service.UsageError{Msg: "no job " + r.PathValue("id") + " (jobs are forgotten when the server restarts)"})
		return Job{}, false
	}
	return job, true
}

func (s *Server) job(w http.ResponseWriter, r *http.Request) {
	job, ok := s.jobID(w, r)
	if !ok {
		return
	}
	s.render(w, "job", page{Title: job.Title, Book: job.Book, Crumbs: bookCrumbs(job.Book, Crumb{Text: "jobs", URL: "/jobs"}, Crumb{Text: fmt.Sprintf("job %d", job.ID)}), Data: job})
}

func (s *Server) jobStatus(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	job, ok := s.jobs.Get(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(job)
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	if !s.posted(w, r) {
		return
	}
	job, ok := s.jobID(w, r)
	if !ok {
		return
	}
	s.jobs.Cancel(job.ID)
	http.Redirect(w, r, fmt.Sprintf("/jobs/%d", job.ID), http.StatusSeeOther)
}

func (s *Server) jobList(w http.ResponseWriter, r *http.Request) {
	s.render(w, "jobs", page{Title: "Jobs", Crumbs: []Crumb{{Text: "jobs"}}, Data: s.jobs.List("")})
}
