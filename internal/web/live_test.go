package web

import (
	"bufio"
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func post(t *testing.T, base, path, name string, form url.Values) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", base+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", base)
	if name != "" {
		req.AddCookie(&http.Cookie{Name: nameCookie, Value: url.QueryEscape(name)})
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func TestActivityOnThePages(t *testing.T) {
	ts, _ := setup(t)
	// The runs setup made are in the feed, as the command line's.
	get(t, ts, "/b/salt", 200, "Working now", "Nothing is running.", "What happened", "Wrote s02: 15 words, 1 inventions", "command line", `href="/b/salt/activity"`, `data-live="/b/salt/live"`)
	get(t, ts, "/b/salt/activity", 200, "Made run 20261126-1", "Checked s01 for spec", "changed the plan:", "lint clean")
	page := get(t, ts, "/b/salt/activity?run=20261126-2&event=written", 200, "Wrote s01", "Wrote s02")
	if strings.Contains(page, "Made run") || strings.Contains(page, "changed the plan") {
		t.Error("the filter let other events through")
	}
	get(t, ts, "/b/salt/run/20261126-1", 200, "What happened in this run", "Wrote s01")
}

func TestStopFromThePages(t *testing.T) {
	ts, store := setup(t)
	if resp := post(t, ts.URL, "/name", "", url.Values{"name": {"  Patch  "}, "back": {"/b/salt"}}); resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/b/salt" || !strings.Contains(resp.Header.Get("Set-Cookie"), nameCookie+"=Patch") {
		t.Errorf("name: %d %v", resp.StatusCode, resp.Header)
	}
	resp := post(t, ts.URL, "/b/salt/run/20261126-1/stop", "Patch", nil)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("stop: %d", resp.StatusCode)
	}
	data, err := os.ReadFile(filepath.Join(store, "runs", "20261126-1", "stop"))
	if err != nil || !strings.Contains(string(data), "by: Patch") {
		t.Errorf("stop file = %q, %v", data, err)
	}
	get(t, ts, "/b/salt/run/20261126-1", 200, "Stopped by Patch")
	get(t, ts, "/b/salt/activity?actor=Patch", 200, "Asked run 20261126-1 to stop")
}

func TestLiveStreamSaysWhenSomethingHappens(t *testing.T) {
	f := setupWith(t, fake)
	ts, svc := f.ts, f.svc
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/b/salt/live", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	lines := bufio.NewScanner(resp.Body)
	next := func() string {
		for lines.Scan() {
			if l := lines.Text(); strings.HasPrefix(l, "event: ") {
				return strings.TrimPrefix(l, "event: ")
			}
		}
		return "end: " + lines.Err().Error()
	}
	if e := next(); e != "hello" {
		t.Fatalf("first event %q", e)
	}
	if _, err := svc.Report(context.Background(), "salt", "20261126-1", ""); err != nil {
		t.Fatal(err)
	}
	if e := next(); e != "change" {
		t.Errorf("after a report, event %q", e)
	}
}
