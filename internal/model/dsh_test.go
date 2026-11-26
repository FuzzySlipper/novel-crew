package model

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

// dshEntry is one profile patch entry.
type dshEntry struct {
	ID       string         `json:"id"`
	Disabled *bool          `json:"disabled"`
	Config   map[string]any `json:"config"`
}

func TestDsh(t *testing.T) {
	var cmd Cmd
	var patch []dshEntry
	inner := fakeExec(t, "dsh.jsonl", &cmd)
	exec := func(ctx context.Context, c Cmd) ([]byte, error) {
		i := slices.Index(c.Args, "--patch")
		if i < 0 {
			t.Fatalf("no --patch in %q", c.Args)
		}
		data, err := os.ReadFile(c.Args[i+1])
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &patch); err != nil {
			t.Fatal(err)
		}
		if entries, _ := os.ReadDir(c.Dir); len(entries) != 0 {
			t.Errorf("working directory is not empty: %v", entries)
		}
		return inner(ctx, c)
	}
	resp, err := Dsh{Exec: exec}.Run(context.Background(), Request{System: "SYS", Prompt: "MSG", Model: "deepseek-flash", Settings: map[string]string{
		"reasoning_effort": "high", "price_in": "0.5", "price_cached_in": "0.05", "price_out": "2",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "<prose>Hi.</prose><inventions>[]</inventions>" {
		t.Errorf("text = %q", resp.Text)
	}
	u := resp.Usage
	if u.InputTokens != 441 || u.OutputTokens != 55 || u.Model != "deepseek-flash" {
		t.Errorf("usage = %+v", u)
	}
	want := (441*0.5 + 55*2) / 1e6
	if u.CostUSD == nil || math.Abs(*u.CostUSD-want) > 1e-12 {
		t.Errorf("cost = %v, want %v", u.CostUSD, want)
	}
	if cmd.Name != "dsh" || cmd.Stdin != "MSG" || cmd.Args[len(cmd.Args)-1] != "-" {
		t.Errorf("cmd = %+v", cmd)
	}
	for _, want := range [][]string{{"--profile", "headless"}, {"--permission-mode", "read-only"}, {"--approval-policy", "never"}} {
		i := slices.Index(cmd.Args, want[0])
		if i < 0 || i+1 >= len(cmd.Args) || cmd.Args[i+1] != want[1] {
			t.Errorf("args lack %v: %q", want, cmd.Args)
		}
	}
	if _, err := os.Stat(cmd.Args[slices.Index(cmd.Args, "--patch")+1]); err == nil {
		t.Error("patch file was not removed")
	}
	byID := map[string]dshEntry{}
	for _, e := range patch {
		byID[e.ID] = e
	}
	off := func(id string) bool { e, ok := byID[id]; return ok && e.Disabled != nil && *e.Disabled }
	for _, id := range append([]string{"session-persistence-jsonl", "agent-instructions"}, dshTools...) {
		if !off(id) {
			t.Errorf("%s is not switched off", id)
		}
	}
	if e := byID["credentials"]; e.Disabled == nil || *e.Disabled {
		t.Error("credentials is not switched on")
	}
	if c := byID["system-prompt"].Config; c["personaPrefix"] != "SYS" || c["includeHarnessIdentity"] != false || c["includeRuntimeContext"] != false {
		t.Errorf("system-prompt config = %v", c)
	}
	if c := byID["agent-default-model"].Config; c["provider"] != "deepseek-official" || c["model"] != "deepseek-flash" || c["reasoningEffort"] != "high" {
		t.Errorf("agent-default-model config = %v", c)
	}
}

func TestDshPatchWithoutModelKeepsDefault(t *testing.T) {
	data, err := dshPatch(Request{System: "a lone {{ is fine"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "agent-default-model") {
		t.Errorf("patch sets a model: %s", data)
	}
	if _, err := dshPatch(Request{Settings: map[string]string{"provider": "x"}}); err == nil {
		t.Error("provider without a model should fail")
	}
	if _, err := dshPatch(Request{System: "use {{name}} here"}); err == nil {
		t.Error("a {{variable}} in the system prompt should fail")
	}
}

func TestDshFailure(t *testing.T) {
	for name, out := range map[string]string{
		"run error": `{"type":"status","phase":"step_end","usage":{"inputTokens":7,"outputTokens":0}}
{"type":"final","reason":{"kind":"error","error":{"message":"no API key","code":"MISSING_CREDENTIAL"}},"text":""}`,
		"usage error": `{"type":"error","message":"bad flag"}`,
		"no final":    `{"type":"status","phase":"turn_start","turn":1}`,
	} {
		exec := func(context.Context, Cmd) ([]byte, error) { return []byte(out), nil }
		resp, err := (Dsh{Exec: exec}).Run(context.Background(), Request{})
		if err == nil {
			t.Errorf("%s: want an error", name)
		}
		if name == "run error" && (!strings.Contains(err.Error(), "no API key") || resp.Usage.InputTokens != 7) {
			t.Errorf("%s: err = %v, usage %+v", name, err, resp.Usage)
		}
	}
}

func TestDshCountsCacheInInput(t *testing.T) {
	out := `{"type":"status","phase":"step_end","usage":{"inputTokens":10,"outputTokens":5,"cacheReadTokens":100,"cacheWriteTokens":20}}
{"type":"status","phase":"step_end","usage":{"inputTokens":1,"outputTokens":2,"cacheReadTokens":130}}
{"type":"final","reason":{"kind":"completed"},"text":"ok"}`
	resp, err := parseDsh([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if u := resp.Usage; u.InputTokens != 261 || u.CacheReadTokens != 230 || u.CacheWriteTokens != 20 || u.OutputTokens != 7 {
		t.Errorf("usage = %+v", u)
	}
}
