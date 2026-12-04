package web

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"novel-crew/internal/bookstore"
	"novel-crew/internal/canon"
	"novel-crew/internal/canontest"
	"novel-crew/internal/config"
	"novel-crew/internal/model"
	"novel-crew/internal/service"
)

var sceneTitle = regexp.MustCompile(`(?m)^# (s[0-9]+):`)

// fake answers as the writer and the checkers.
func fake() model.Runner {
	var mu sync.Mutex
	return model.Func(func(_ context.Context, req model.Request) (model.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		scene := sceneTitle.FindStringSubmatch(req.Prompt)[1]
		switch {
		case strings.HasPrefix(req.System, "You check one scene of a novel against its plan"):
			return model.Response{Text: fmt.Sprintf(`<findings>[{"severity": "error", "passage": "First paragraph of %s.", "rule": "Beat 1 & <the rest>"}]</findings>`, scene)}, nil
		case strings.HasPrefix(req.System, "You check one scene"):
			return model.Response{Text: "<findings>[]</findings>"}, nil
		case strings.HasPrefix(req.System, "You mark three habits"):
			return model.Response{Text: "<marks>[]</marks>"}, nil
		}
		return model.Response{Text: fmt.Sprintf("<prose>\nFirst paragraph of %s.\n\nThe closing lines of %s, where a gull called Wim lands.\n</prose>\n<inventions>[{\"what\": \"A gull named Wim.\", \"kind\": \"name\", \"passage\": \"a gull called Wim\", \"why\": \"Unnamed gull.\"}]</inventions>", scene, scene)}, nil
	})
}

func setup(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	f := setupWith(t, fake)
	return f.ts, f.store
}

type fixture struct {
	ts    *httptest.Server
	store string
	repo  string // the canon repository
	svc   *service.Service
}

func setupWith(t *testing.T, runner func() model.Runner) fixture {
	t.Helper()
	repo, store := canontest.GitRepo(t), t.TempDir()
	cfg := config.Config{Books: map[string]config.Book{"salt": {Name: "salt", Canon: repo, Store: store}}}
	svc := service.New(cfg, service.Deps{
		Canon:   func(b config.Book) canon.Store { return canon.GitStore{Dir: b.Canon} },
		Books:   func(b config.Book) bookstore.Store { return bookstore.Dir{Root: b.Store} },
		Runners: func(string) (model.Runner, error) { return runner(), nil },
		Clock:   func() time.Time { return time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC) },
	})
	runCfg := "roles:\n  writer: {runner: claude, model: haiku, prompt: writer/v1}\n  checkers:\n    spec: {runner: codex, model: terra, prompt: check/spec/v1}\n"
	for i := 0; i < 2; i++ {
		if r, err := svc.Run(context.Background(), "salt", []byte(runCfg), "s01..s02"); err != nil || r.Failed() {
			t.Fatalf("run: %v %+v", err, r)
		}
	}
	srv, err := New(func() (*service.Service, error) { return svc, nil }, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	srv.poll = 20 * time.Millisecond
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return fixture{ts: ts, store: store, repo: repo, svc: svc}
}

func get(t *testing.T, ts *httptest.Server, path string, status int, wants ...string) string {
	t.Helper()
	resp, err := http.Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != status {
		t.Errorf("GET %s: status %d, want %d\n%s", path, resp.StatusCode, status, body)
	}
	for _, w := range wants {
		if !strings.Contains(string(body), w) {
			t.Errorf("GET %s lacks %q", path, w)
		}
	}
	return string(body)
}

func TestPages(t *testing.T) {
	ts, _ := setup(t)
	if page := get(t, ts, "/", 200, `<a class="book-card" href="/b/salt">`, "0</strong> of 6 scenes settled", "Last: Finished making a run"); t.Failed() {
		t.Log(page)
	}
	get(t, ts, "/b/salt", 200, "Where each scene stands", `<span class="good">consistent</span>`, `href="/b/salt/run/20261126-2"`, `href="/b/salt/story"`)
	get(t, ts, "/b/salt/story", 200, "Reading order", "Story order", "Nine years before", "offstage", `read in <a href="/b/salt/scene/s05">s05</a>, <a href="/b/salt/scene/s06">s06</a>`,
		"None: the plan is consistent", "Who is where, as it happens", `<a class="dot"`)
	get(t, ts, "/b/salt/story?rev=HEAD", 200, `class="on">HEAD`)
	get(t, ts, "/b/salt/character/mara?at=s05", 200, "mara-sent-to-kell", "Mara gives Sela", "The key to the customs-house strongroom.", "since s02", `class="selected"`)
	get(t, ts, "/b/salt/packet/s05", 200, "# s05: The gate at dusk", "tokens of a 6000 budget", "kell-harbour")
	get(t, ts, "/b/salt/run/20261126-1", 200, `href="/b/salt/run/20261126-1/scene/s01"`, "Cost by role")
	get(t, ts, "/b/salt/run/20261126-2?against=20261126-1", 200, "side by side")
	page := get(t, ts, "/b/salt/run/20261126-1/scene/s01", 200,
		`<mark class="f-error" title="spec-1: Beat 1 &amp; &lt;the rest&gt;" data-targets="spec-1">First paragraph of s01.</mark>`,
		`<mark class="inv"`, `name="verdict.inv-1"`, "the weather", "What the writer was sent")
	if strings.Contains(page, "<the rest>") {
		t.Error("a finding's rule was not escaped")
	}
	get(t, ts, "/b/salt/compare/s01?a=20261126-1&b=20261126-2", 200, "First paragraph of s01.")
	get(t, ts, "/healthz", 200, "ok")
	get(t, ts, "/static/style.css", 200, ".prose")
	get(t, ts, "/b/nobody", 404, "no book named")
	get(t, ts, "/b/salt/packet/s99", 404)
	get(t, ts, "/b/salt/run/20261126-1/scene/s05", 404, "has no scene s05")
}

func TestTriage(t *testing.T) {
	ts, store := setup(t)
	path := "/b/salt/run/20261126-1/scene/s01/triage"
	form := url.Values{"by": {"patch"}, "verdict.inv-1": {"latitude"}, "latitude.inv-1": {"the weather"}, "commit.inv-1": {"ignored"}}
	post := func(origin string) *http.Response {
		req, _ := http.NewRequest("POST", ts.URL+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	if resp := post("http://elsewhere.example"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site post: status %d", resp.StatusCode)
	}
	resp := post(ts.URL)
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(resp.Header.Get("Location"), "saved=1") {
		t.Fatalf("post: status %d, location %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	data, err := os.ReadFile(filepath.Join(store, "runs", "20261126-1", "triage", "s01.yml"))
	if err != nil || strings.TrimSpace(string(data)) != "inv-1: {verdict: latitude, latitude: the weather, by: patch}" {
		t.Errorf("triage file = %q, %v", data, err)
	}
	get(t, ts, "/b/salt/run/20261126-1/scene/s01?saved=1", 200, "Saved.", `<option value="latitude" selected>`)
	get(t, ts, "/b/salt/run/20261126-1", 200, "<td class=\"num\">0</td><td class=\"num\">0</td>")

	// A latitude clause the scene does not have is saved, and shown as a problem.
	form = url.Values{"verdict.inv-1": {"latitude"}, "latitude.inv-1": {"the moon"}, "by": {"patch"}}
	post(ts.URL)
	get(t, ts, "/b/salt/run/20261126-1/scene/s01", 200, `is not a clause of the scene`)
	// Clearing the verdict leaves the invention untriaged.
	form = url.Values{"verdict.inv-1": {""}, "by": {"patch"}}
	post(ts.URL)
	if data, _ := os.ReadFile(filepath.Join(store, "runs", "20261126-1", "triage", "s01.yml")); strings.TrimSpace(string(data)) != "{}" {
		t.Errorf("cleared triage file = %q", data)
	}
}
