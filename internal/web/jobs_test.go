package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"novel-crew/internal/model"
)

// postForm posts like the pages do and returns the response, not following
// redirects.
func postForm(t *testing.T, ts *httptest.Server, path string, form url.Values) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", ts.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", ts.URL)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func status(t *testing.T, ts *httptest.Server, jobPath string) Job {
	t.Helper()
	resp, err := http.Get(ts.URL + jobPath + "/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var j Job
	if err := json.NewDecoder(resp.Body).Decode(&j); err != nil {
		t.Fatal(err)
	}
	return j
}

func TestBakeOffJob(t *testing.T) {
	ts, store, jobs := setupWith(t, fake)
	get(t, ts, "/b/salt/new-runs", 200, "claude · haiku", "codex · gpt-6.1-terra", "agy · gemini-4-hydrogen", "dsh · deepseek-flash")
	resp := postForm(t, ts, "/b/salt/runs", url.Values{"writer": {"claude-haiku", "codex-terra"}, "checkers": {"1"}, "scenes": {"s01..s02"}})
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "/jobs/") {
		t.Fatalf("start: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	jobs.Wait()
	j := status(t, ts, resp.Header.Get("Location"))
	if j.State != Done || len(j.Runs) != 2 || !strings.Contains(j.Title, "claude · haiku, codex · gpt-6.1-terra (s01..s02)") {
		t.Fatalf("job = %+v", j)
	}
	var lines []string
	for _, l := range j.Lines {
		lines = append(lines, l.Text)
	}
	log := strings.Join(lines, "\n")
	for _, want := range []string{"starting a run with codex · gpt-6.1-terra", "made run 20261126-3", "writing s01", "s01 written: 15 words, 1 inventions", "checking 2 scenes with length, polish, spec, continuity", "s02 spec: 1 findings", "report.md written for run 20261126-4", "done"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	for _, run := range j.Runs {
		if _, err := os.Stat(filepath.Join(store, "runs", run, "report.md")); err != nil {
			t.Errorf("run %s has no report.md", run)
		}
	}
	runYML, _ := os.ReadFile(filepath.Join(store, "runs", "20261126-4", "run.yml"))
	if !strings.Contains(string(runYML), "runner: codex") || !strings.Contains(string(runYML), "prompt: check/continuity/v1") {
		t.Errorf("run.yml:\n%s", runYML)
	}
	get(t, ts, resp.Header.Get("Location"), 200, "badge state-done", `href="/b/salt/run/20261126-3"`)
	get(t, ts, "/jobs", 200, "New runs: claude · haiku")
	get(t, ts, "/b/salt/run/20261126-4", 200, "job <a href=")
}

// blocker answers like fake until armed; then it blocks writing s02 until
// its context ends.
func blocker(started chan<- struct{}, armed *atomic.Bool) func() model.Runner {
	var once sync.Once
	return func() model.Runner {
		inner := fake()
		return model.Func(func(ctx context.Context, req model.Request) (model.Response, error) {
			if armed.Load() && strings.Contains(req.Prompt, "# s02:") && strings.HasPrefix(req.System, "You are the prose writer") {
				once.Do(func() { close(started) })
				<-ctx.Done()
				return model.Response{}, ctx.Err()
			}
			return inner.Run(ctx, req)
		})
	}
}

func TestCancelAndResume(t *testing.T) {
	started := make(chan struct{})
	var armed atomic.Bool
	ts, store, jobs := setupWith(t, blocker(started, &armed))
	armed.Store(true)
	resp := postForm(t, ts, "/b/salt/runs", url.Values{"writer": {"claude-haiku"}, "scenes": {"s01..s02"}})
	job := resp.Header.Get("Location")
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the job never reached s02")
	}
	// One job per book.
	if busy := postForm(t, ts, "/b/salt/runs", url.Values{"writer": {"claude-haiku"}}); busy.StatusCode != http.StatusConflict {
		t.Errorf("second job: status %d", busy.StatusCode)
	}
	get(t, ts, "/b/salt", 200, "Running: <a href=\""+job+"\">")
	if c := postForm(t, ts, job+"/cancel", nil); c.StatusCode != http.StatusSeeOther {
		t.Errorf("cancel: status %d", c.StatusCode)
	}
	jobs.Wait()
	if j := status(t, ts, job); j.State != Cancelled {
		t.Fatalf("state = %s, lines %+v", j.State, j.Lines)
	}
	if _, err := os.Stat(filepath.Join(store, "runs", "20261126-3", "prose", "s01.md")); err != nil {
		t.Error("s01 should stay written after cancelling")
	}
	get(t, ts, "/b/salt/run/20261126-3", 200, "Write the 1 unwritten scene(s)", `name="add_checkers"`)
}

func TestWriteAndCheckButtons(t *testing.T) {
	ts, store, jobs := setupWith(t, fake)
	// Make a run with only s01 written, by asking for both and removing s02.
	postForm(t, ts, "/b/salt/runs", url.Values{"writer": {"claude-haiku"}, "scenes": {"s01..s02"}})
	jobs.Wait()
	os.Remove(filepath.Join(store, "runs", "20261126-3", "prose", "s02.md"))
	resp := postForm(t, ts, "/b/salt/run/20261126-3/write", nil)
	jobs.Wait()
	if j := status(t, ts, resp.Header.Get("Location")); j.State != Done || !strings.Contains(j.Lines[0].Text, "s01 is already written") {
		t.Errorf("write job = %+v", j)
	}
	if _, err := os.Stat(filepath.Join(store, "runs", "20261126-3", "prose", "s02.md")); err != nil {
		t.Error("s02 was not written")
	}
	resp = postForm(t, ts, "/b/salt/run/20261126-3/check", url.Values{"add_checkers": {"1"}})
	jobs.Wait()
	if j := status(t, ts, resp.Header.Get("Location")); j.State != Done {
		t.Errorf("check job = %+v", j)
	}
	if runYML, _ := os.ReadFile(filepath.Join(store, "runs", "20261126-3", "run.yml")); !strings.Contains(string(runYML), "prompt: check/spec/v1") {
		t.Errorf("checkers were not added:\n%s", runYML)
	}
	if f, _ := os.ReadFile(filepath.Join(store, "runs", "20261126-3", "findings", "s02.yml")); !strings.Contains(string(f), "id: spec-1") {
		t.Errorf("findings:\n%s", f)
	}
}

func TestJobRefusals(t *testing.T) {
	ts, _, _ := setupWith(t, fake)
	if r := postForm(t, ts, "/b/salt/runs", url.Values{}); r.StatusCode != http.StatusNotFound {
		t.Errorf("no writer: status %d", r.StatusCode)
	}
	if r := postForm(t, ts, "/b/nobody/runs", url.Values{"writer": {"claude-haiku"}}); r.StatusCode != http.StatusNotFound {
		t.Errorf("unknown book: status %d", r.StatusCode)
	}
	req, _ := http.NewRequest("POST", ts.URL+"/b/salt/runs", strings.NewReader("writer=claude-haiku"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://elsewhere.example")
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site: status %d", resp.StatusCode)
	}
	get(t, ts, "/jobs/99", 404, "forgotten when the server restarts")
}
