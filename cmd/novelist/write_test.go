package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"novel-crew/internal/model"
)

// fakeWriter answers writer calls: prose naming the scene, with one anchored
// invention. bad maps a scene to how many answers for it are unusable.
type fakeWriter struct {
	mu     sync.Mutex // checkers call concurrently
	calls  []model.Request
	checks []string
	bad    map[string]int
	// during, when set, runs while the writer writes a scene, as another
	// process could.
	during func(scene string)
}

var sceneTitle = regexp.MustCompile(`(?m)^# (s[0-9]+):`)

func (f *fakeWriter) run(_ context.Context, req model.Request) (model.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	scene := sceneTitle.FindStringSubmatch(req.Prompt)[1]
	cost := 0.01
	usage := model.Usage{InputTokens: 1000, OutputTokens: 500, CostUSD: &cost}
	switch {
	case strings.HasPrefix(req.System, "You check one scene of a novel against its plan"):
		f.checks = append(f.checks, "spec "+scene)
		return model.Response{Text: fmt.Sprintf(`<findings>[{"severity": "error", "passage": "First paragraph of %s.", "rule": "Beat 1", "detail": "d"}, {"severity": "warning", "passage": "Not in the prose.", "rule": "Beat 2"}]</findings>`, scene), Usage: usage}, nil
	case strings.HasPrefix(req.System, "You check one scene of a novel for continuity"):
		f.checks = append(f.checks, "continuity "+scene)
		return model.Response{Text: "<findings>[]</findings>", Usage: usage}, nil
	case strings.HasPrefix(req.System, "You mark three habits"):
		f.checks = append(f.checks, "polish "+scene)
		return model.Response{Text: fmt.Sprintf(`<marks>[{"tic": "figure", "passage": "The closing lines of %s, where a gull called Wim lands."}]</marks>`, scene), Usage: usage}, nil
	}
	f.calls = append(f.calls, req)
	if req.Partial != nil {
		req.Partial("<prose>\nFirst paragraph of " + scene)
	}
	if f.during != nil {
		f.during(scene)
	}
	if f.bad[scene] > 0 {
		f.bad[scene]--
		return model.Response{Text: "Sure! Here is the scene.", Usage: usage}, nil
	}
	text := fmt.Sprintf("<prose>\nFirst paragraph of %s.\n\nThe closing lines of %s, where a gull called Wim lands.\n</prose>\n<inventions>\n- what: \"A gull named Wim.\"\n  kind: name\n  passage: \"a gull called Wim\"\n  why: \"Nothing named the gull.\"\n</inventions>\n", scene, scene)
	return model.Response{Text: text, Usage: usage}, nil
}

const runConfig = `roles:
  writer:
    runner: claude
    model: haiku
    settings: {effort: low}
    prompt: writer/v1
`

func (h *harness) runFile(t *testing.T, id, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(h.store, "runs", id, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (h *harness) config(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "run.yml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunWritesEveryScene(t *testing.T) {
	h := newHarness(t)
	code, out, errOut := h.run("run", "salt-git", "--config", h.config(t, runConfig))
	if code != exitOK {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out, "salt-git run 20261126-1") || strings.Count(out, " written ") != 6 || !strings.Contains(out, "writer cost this time: $0.0600") {
		t.Errorf("output:\n%s", out)
	}
	runYML := h.runFile(t, "20261126-1", "run.yml")
	for _, want := range []string{"id: 20261126-1", "book: salt-git", "compiler: 2", "prompt_sha256: ", "created: \"2026-11-26T12:00:00Z\"", "tail_words: 400", "- s06"} {
		if !strings.Contains(runYML, want) {
			t.Errorf("run.yml lacks %q:\n%s", want, runYML)
		}
	}
	// The writer got the prompt as its system prompt, and the packet plus
	// tail as its message, exactly as stored.
	call := h.writer.calls[1]
	if !strings.HasPrefix(call.System, "You are the prose writer") || call.Model != "haiku" || call.Settings["effort"] != "low" {
		t.Errorf("call = %+v", call)
	}
	if stored := h.runFile(t, "20261126-1", "packets/s02.md"); stored != call.Prompt {
		t.Error("the stored packet is not what the writer received")
	}
	if first := h.runFile(t, "20261126-1", "packets/s01.md"); !strings.Contains(first, "None: this is the book's first scene.") || strings.Contains(first, "\ncanon: ") {
		t.Errorf("s01 message:\n%s", first)
	}
	if !strings.Contains(call.Prompt, "The last paragraphs of s01, as written in run 20261126-1.") || !strings.Contains(call.Prompt, "The closing lines of s01") {
		t.Errorf("s02 tail missing:\n%s", call.Prompt)
	}
	if prose := h.runFile(t, "20261126-1", "prose/s03.md"); !strings.HasPrefix(prose, "First paragraph of s03.") {
		t.Errorf("prose = %q", prose)
	}
	if inv := h.runFile(t, "20261126-1", "inventions/s03.yml"); !strings.Contains(inv, "id: inv-1") || strings.Contains(inv, "unanchored") {
		t.Errorf("inventions:\n%s", inv)
	}
	if usage := h.runFile(t, "20261126-1", "usage.jsonl"); strings.Count(usage, "\n") != 6 || !strings.Contains(usage, `"role":"writer","scene":"s01","attempt":1,"runner":"claude","input_tokens":1000`) {
		t.Errorf("usage:\n%s", usage)
	}

	// Writing again finds everything written.
	code, out, _ = h.run("write", "salt-git", "20261126-1")
	if code != exitOK || strings.Count(out, "already written") != 6 || len(h.writer.calls) != 6 {
		t.Errorf("rewrite: code %d, %d calls\n%s", code, len(h.writer.calls), out)
	}
	// A second run the same day gets the next ID.
	if code, out, _ = h.run("run", "salt-git", "--config", h.config(t, runConfig), "--scenes", "s01"); code != exitOK || !strings.Contains(out, "run 20261126-2") {
		t.Errorf("second run: code %d\n%s", code, out)
	}
}

func TestRetryThenStopThenResume(t *testing.T) {
	h := newHarness(t)
	h.writer.bad = map[string]int{"s02": 1, "s03": 2}
	code, out, _ := h.run("run", "salt-git", "--config", h.config(t, runConfig))
	if code != exitFindings {
		t.Fatalf("code %d\n%s", code, out)
	}
	if !strings.Contains(out, "s02      written") || !strings.Contains(out, "2 attempt(s)") || !strings.Contains(out, "stopped: s03 failed") || strings.Contains(out, "s04") {
		t.Errorf("output:\n%s", out)
	}
	retry := h.writer.calls[2].Prompt
	if !strings.Contains(retry, "## Your previous answer could not be used") || !strings.Contains(retry, "the answer must contain <prose> exactly once (found 0)") {
		t.Errorf("retry message:\n%s", retry)
	}
	if got := h.runFile(t, "20261126-1", "attempts/s03-2.txt"); got != "Sure! Here is the scene." {
		t.Errorf("attempt kept = %q", got)
	}
	// Resuming writes s03 onwards.
	code, out, _ = h.run("write", "salt-git", "20261126-1")
	if code != exitOK || strings.Count(out, "already written") != 2 || strings.Count(out, " written ") != 4 {
		t.Errorf("resume: code %d\n%s", code, out)
	}
}

func TestPartialRunsAndOrder(t *testing.T) {
	h := newHarness(t)
	code, out, _ := h.run("run", "salt-git", "--config", h.config(t, runConfig+"scenes: s03..s05\n"))
	if code != exitOK || strings.Count(out, " written ") != 3 {
		t.Fatalf("code %d\n%s", code, out)
	}
	if first := h.runFile(t, "20261126-1", "packets/s03.md"); !strings.Contains(first, "None: the previous scene, s02, is not part of this run.") {
		t.Errorf("s03 message:\n%s", first)
	}
	// In a run stopped at s04, s05 cannot be written before it.
	h.writer.bad = map[string]int{"s04": 2}
	if code, _, _ = h.run("run", "salt-git", "--config", h.config(t, runConfig+"scenes: s03..s05\n")); code != exitFindings {
		t.Fatalf("second run should stop at s04: code %d", code)
	}
	code, out, _ = h.run("write", "salt-git", "20261126-2", "--scenes", "s05")
	if code != exitFindings || !strings.Contains(out, "s04 comes before s05 and is not written in this run yet") {
		t.Errorf("order: code %d\n%s", code, out)
	}
}

func TestWriteRefusals(t *testing.T) {
	h := newHarness(t)
	if code, _, _ := h.run("run", "salt-git", "--config", h.config(t, runConfig), "--scenes", "s01"); code != exitOK {
		t.Fatal("setup run failed")
	}
	runYML := filepath.Join(h.store, "runs", "20261126-1", "run.yml")
	data, _ := os.ReadFile(runYML)
	edited := regexp.MustCompile(`prompt_sha256: [0-9a-f]+`).ReplaceAll(data, []byte("prompt_sha256: 00"))
	os.WriteFile(runYML, edited, 0o644)
	if code, _, errOut := h.run("write", "salt-git", "20261126-1"); code != exitUsage || !strings.Contains(errOut, "has changed since run 20261126-1 was made") {
		t.Errorf("changed prompt: code %d, %s", code, errOut)
	}
	for name, args := range map[string][]string{
		"unknown run":    {"write", "salt-git", "20261126-9"},
		"bad run id":     {"write", "salt-git", "../etc"},
		"write no run":   {"write", "salt-git"},
		"run no config":  {"run", "salt-git"},
		"unknown runner": {"run", "salt-git", "--config", h.config(t, strings.Replace(runConfig, "runner: claude", "runner: gpt", 1))},
		"other book":     {"run", "salt-git", "--config", h.config(t, "book: other\n"+runConfig)},
		"id given":       {"run", "salt-git", "--config", h.config(t, "id: 20261126-5\n"+runConfig)},
		"unknown field":  {"run", "salt-git", "--config", h.config(t, runConfig+"temperature: 0\n")},
		"unknown prompt": {"run", "salt-git", "--config", h.config(t, strings.Replace(runConfig, "writer/v1", "writer/v7", 1))},
		"no store":       {"run", "salt-ledger", "--config", h.config(t, runConfig)},
	} {
		if code, _, _ := h.run(args...); code != exitUsage {
			t.Errorf("%s: code %d, want %d", name, code, exitUsage)
		}
	}
	if code, _, _ := h.run("run", "salt-git", "--config", filepath.Join(t.TempDir(), "absent.yml")); code != exitRead {
		t.Errorf("missing config file: code %d", code)
	}
}
