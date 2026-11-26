package model

import (
	"context"
	"errors"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

// fakeExec returns canned output and records the command.
func fakeExec(t *testing.T, file string, got *Cmd) Exec {
	t.Helper()
	data, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	return func(_ context.Context, c Cmd) ([]byte, error) {
		*got = c
		if _, err := os.Stat(c.Dir); err != nil {
			t.Errorf("working directory %s does not exist during the call", c.Dir)
		}
		return data, nil
	}
}

func TestClaude(t *testing.T) {
	var cmd Cmd
	r := Claude{Exec: fakeExec(t, "claude.json", &cmd)}
	resp, err := r.Run(context.Background(), Request{System: "SYS", Prompt: "MSG", Model: "haiku", Settings: map[string]string{"effort": "low"}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "<prose>Hi.</prose><inventions>[]</inventions>" {
		t.Errorf("text = %q", resp.Text)
	}
	u := resp.Usage
	if u.InputTokens != 1523 || u.OutputTokens != 25 || u.CacheWriteTokens != 1521 || u.CostUSD == nil || *u.CostUSD != 0.0003169 || u.Model != "claude-haiku-5-5" {
		t.Errorf("usage = %+v", u)
	}
	if cmd.Name != "claude" || cmd.Stdin != "MSG" {
		t.Errorf("cmd = %+v", cmd)
	}
	for _, want := range [][]string{{"--system-prompt", "SYS"}, {"--model", "haiku"}, {"--effort", "low"}, {"--tools", ""}} {
		i := slices.Index(cmd.Args, want[0])
		if i < 0 || i+1 >= len(cmd.Args) || cmd.Args[i+1] != want[1] {
			t.Errorf("args lack %v: %q", want, cmd.Args)
		}
	}
	if _, err := os.Stat(cmd.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("empty working directory %s was not removed", cmd.Dir)
	}
}

func TestClaudeFailure(t *testing.T) {
	exec := func(context.Context, Cmd) ([]byte, error) {
		return []byte(`{"type":"result","subtype":"error_max_turns","is_error":true,"result":"stopped","usage":{"input_tokens":5,"output_tokens":1}}`), nil
	}
	resp, err := Claude{Exec: exec}.Run(context.Background(), Request{})
	if err == nil || !strings.Contains(err.Error(), "error_max_turns") || resp.Usage.InputTokens != 5 {
		t.Errorf("err = %v, usage %+v", err, resp.Usage)
	}
	if _, err := (Claude{Exec: exec}).Run(context.Background(), Request{Settings: map[string]string{"temperature": "0"}}); err == nil || !strings.Contains(err.Error(), "unknown settings temperature") {
		t.Errorf("unknown setting: err = %v", err)
	}
}

func TestCodex(t *testing.T) {
	var cmd Cmd
	r := Codex{Exec: fakeExec(t, "codex.jsonl", &cmd)}
	resp, err := r.Run(context.Background(), Request{System: "SYS", Prompt: "MSG", Model: "gpt-x", Settings: map[string]string{
		"reasoning_effort": "low", "price_in": "1", "price_cached_in": "0.1", "price_out": "10",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "<prose>Hi.</prose><inventions>[]</inventions>" || resp.Usage.InputTokens != 20974 || resp.Usage.CacheReadTokens != 8064 || resp.Usage.Model != "gpt-x" {
		t.Errorf("resp = %+v", resp)
	}
	want := (float64(20974-8064)*1 + 8064*0.1 + 20*10) / 1e6
	if resp.Usage.CostUSD == nil || math.Abs(*resp.Usage.CostUSD-want) > 1e-12 {
		t.Errorf("cost = %v, want %v", resp.Usage.CostUSD, want)
	}
	if cmd.Stdin != "SYS\n\n---\n\nMSG" || cmd.Args[len(cmd.Args)-1] != "-" || !slices.Contains(cmd.Args, `model_reasoning_effort="low"`) || !slices.Contains(cmd.Args, "read-only") {
		t.Errorf("cmd = %+v", cmd)
	}
}

func TestCodexWithoutPricesHasNoCost(t *testing.T) {
	var cmd Cmd
	resp, err := Codex{Exec: fakeExec(t, "codex.jsonl", &cmd)}.Run(context.Background(), Request{})
	if err != nil || resp.Usage.CostUSD != nil {
		t.Errorf("err %v, cost %v", err, resp.Usage.CostUSD)
	}
	if _, err := (Codex{Exec: fakeExec(t, "codex.jsonl", &cmd)}).Run(context.Background(), Request{Settings: map[string]string{"price_in": "1"}}); err == nil {
		t.Error("price_in without price_out should fail")
	}
}

func TestCodexFailure(t *testing.T) {
	for name, out := range map[string]string{
		"turn failed":   `{"type":"turn.failed","error":{"message":"rate limited"}}`,
		"no completion": `{"type":"turn.started"}`,
	} {
		exec := func(context.Context, Cmd) ([]byte, error) { return []byte(out), nil }
		if _, err := (Codex{Exec: exec}).Run(context.Background(), Request{}); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestScript(t *testing.T) {
	s := &Script{Replies: []Reply{{Text: "a"}, {Err: errors.New("boom")}}}
	if r, err := s.Run(context.Background(), Request{Prompt: "1"}); err != nil || r.Text != "a" {
		t.Errorf("first = %v, %v", r, err)
	}
	if _, err := s.Run(context.Background(), Request{Prompt: "2"}); err == nil {
		t.Error("second should fail")
	}
	if _, err := s.Run(context.Background(), Request{}); err == nil {
		t.Error("third should fail: no replies left")
	}
	if len(s.Requests) != 3 || s.Requests[1].Prompt != "2" {
		t.Errorf("requests = %+v", s.Requests)
	}
}

// Codex prints configuration warnings as error items before the turn; they
// are not failures.
func TestCodexIgnoresWarningItems(t *testing.T) {
	var cmd Cmd
	resp, err := Codex{Exec: fakeExec(t, "codex-terra.jsonl", &cmd)}.Run(context.Background(), Request{Model: "gpt-6.1-terra"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "<prose>Hi.</prose><inventions>[]</inventions>" || resp.Usage.InputTokens != 20943 || resp.Usage.OutputTokens != 20 {
		t.Errorf("resp = %+v", resp)
	}
}
