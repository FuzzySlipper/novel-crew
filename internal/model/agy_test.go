package model

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestAgy(t *testing.T) {
	var cmd Cmd
	r := Agy{Exec: fakeExec(t, "agy.jsonl", &cmd)}
	resp, err := r.Run(context.Background(), Request{System: "SYS", Prompt: "MSG", Model: "gemini-4-hydrogen", Settings: map[string]string{
		"effort": "low", "price_in": "1", "price_out": "10",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "<prose>Hi.</prose><inventions>[]</inventions>\n" {
		t.Errorf("text = %q", resp.Text)
	}
	u := resp.Usage
	if u.InputTokens != 11706 || u.OutputTokens != 18 || u.CacheReadTokens != 0 || u.Model != "gemini-4-hydrogen-low" {
		t.Errorf("usage = %+v", u)
	}
	want := (11706*1 + 18*10) / 1e6
	if u.CostUSD == nil || math.Abs(*u.CostUSD-want) > 1e-12 {
		t.Errorf("cost = %v, want %v", u.CostUSD, want)
	}
	if cmd.Name != "agy" || !slices.Contains(cmd.Args, "--sandbox") || slices.Contains(cmd.Args, "--dangerously-skip-permissions") {
		t.Errorf("cmd = %+v", cmd)
	}
	for _, want := range [][]string{{"--model", "gemini-4-hydrogen"}, {"--effort", "low"}, {"--input-format", "stream-json"}, {"-p", ""}} {
		i := slices.Index(cmd.Args, want[0])
		if i < 0 || i+1 >= len(cmd.Args) || cmd.Args[i+1] != want[1] {
			t.Errorf("args lack %v: %q", want, cmd.Args)
		}
	}
	var msg struct {
		Event   string `json:"event"`
		Message struct {
			Role, Content string
		} `json:"message"`
	}
	if !strings.HasSuffix(cmd.Stdin, "}\n") || strings.Count(cmd.Stdin, "\n") != 1 {
		t.Errorf("stdin is not one NDJSON line: %q", cmd.Stdin)
	}
	if err := json.Unmarshal([]byte(cmd.Stdin), &msg); err != nil || msg.Event != "user" || msg.Message.Role != "user" || msg.Message.Content != "SYS\n\n---\n\nMSG" {
		t.Errorf("stdin = %q (%v)", cmd.Stdin, err)
	}
}

func TestAgyFailure(t *testing.T) {
	for name, out := range map[string]string{
		"error status": `{"event":"result","result":{"status":"ERROR","response":"","error":"quota exhausted","usage":{"input_tokens":3}}}`,
		"no result":    "error: something went wrong\n",
	} {
		exec := func(context.Context, Cmd) ([]byte, error) { return []byte(out), nil }
		if _, err := (Agy{Exec: exec}).Run(context.Background(), Request{}); err == nil {
			t.Errorf("%s: want an error", name)
		} else if name == "error status" && !strings.Contains(err.Error(), "quota exhausted") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	exec := func(context.Context, Cmd) ([]byte, error) { return nil, nil }
	if _, err := (Agy{Exec: exec}).Run(context.Background(), Request{Settings: map[string]string{"reasoning_effort": "low"}}); err == nil || !strings.Contains(err.Error(), "unknown settings reasoning_effort") {
		t.Errorf("unknown setting: err = %v", err)
	}
}
