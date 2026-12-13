package model

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestPi(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"session","version":3,"id":"s1"}`,
		`{"type":"message_start","message":{"role":"assistant","content":[]}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"hmm"}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"<prose>"}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Hi.</prose>"}}`,
		`{"type":"message_end","message":{"role":"assistant","model":"Inkling-2-Mini-UD-Q8_K_XL","content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"<prose>Hi.</prose>"}],"usage":{"input":100,"output":40,"cacheRead":20,"cacheWrite":5},"stopReason":"stop"}}`,
		`{"type":"agent_settled","aborted":false}`,
	}, "\n") + "\n"

	var got Cmd
	var partials []string
	runner := Pi{Exec: func(_ context.Context, cmd Cmd) ([]byte, error) {
		got = cmd
		if cmd.Lines != nil {
			for _, line := range strings.Split(strings.TrimSpace(stream), "\n") {
				cmd.Lines([]byte(line))
			}
		}
		return []byte(stream), nil
	}}
	resp, err := runner.Run(context.Background(), Request{
		System: "sys prompt",
		Prompt: "user packet",
		Model:  "Inkling-2-Mini-UD-Q8_K_XL",
		Settings: map[string]string{
			"provider":        "lemonade-24",
			"thinking":        "low",
			"price_in":        "1.0",
			"price_cached_in": "0.1",
			"price_out":       "2.0",
		},
		Partial: func(s string) { partials = append(partials, s) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "pi" || got.Stdin != "user packet" || got.Dir == "" {
		t.Fatalf("cmd = %+v", got)
	}
	for _, want := range []string{"-p", "--mode", "json", "--no-session", "--no-tools", "--no-mcp", "--no-context-files", "--system-prompt", "sys prompt", "--provider", "lemonade-24", "--model", "Inkling-2-Mini-UD-Q8_K_XL", "--thinking", "low"} {
		if !slices.Contains(got.Args, want) {
			t.Errorf("args %v lack %q", got.Args, want)
		}
	}
	if resp.Text != "<prose>Hi.</prose>" {
		t.Errorf("text = %q", resp.Text)
	}
	if resp.Usage.Model != "Inkling-2-Mini-UD-Q8_K_XL" || resp.Usage.InputTokens != 125 || resp.Usage.OutputTokens != 40 || resp.Usage.CacheReadTokens != 20 || resp.Usage.CacheWriteTokens != 5 {
		t.Errorf("usage = %+v", resp.Usage)
	}
	if resp.Usage.CostUSD == nil {
		t.Fatalf("expected cost")
	}
	// fresh = 125 - 20 = 105 @ $1/M; cached = 20 @ $0.1/M; output = 40 @ $2/M
	wantCost := (105*1.0 + 20*0.1 + 40*2.0) / 1e6
	if diff := *resp.Usage.CostUSD - wantCost; diff < -1e-12 || diff > 1e-12 {
		t.Errorf("cost = %v, want %v", *resp.Usage.CostUSD, wantCost)
	}
	if !slices.Equal(partials, []string{"<prose>", "<prose>Hi.</prose>"}) {
		t.Errorf("partials = %v", partials)
	}
}

func TestPiErrors(t *testing.T) {
	if _, err := (Pi{}).Run(context.Background(), Request{Settings: map[string]string{"bogus": "1"}}); err == nil {
		t.Error("expected unknown setting error")
	}
	if _, err := (Pi{}).Run(context.Background(), Request{Settings: map[string]string{"provider": "lemonade-24"}}); err == nil {
		t.Error("expected provider-without-model error")
	}
	errStream := `{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"backend down"}}` + "\n"
	runner := Pi{Exec: func(_ context.Context, _ Cmd) ([]byte, error) { return []byte(errStream), nil }}
	if _, err := runner.Run(context.Background(), Request{Model: "m"}); err == nil || !strings.Contains(err.Error(), "backend down") {
		t.Errorf("expected error with backend down, got %v", err)
	}
	emptyRunner := Pi{Exec: func(_ context.Context, _ Cmd) ([]byte, error) { return []byte(`{"type":"agent_settled"}` + "\n"), nil }}
	if _, err := emptyRunner.Run(context.Background(), Request{Model: "m"}); err == nil {
		t.Error("expected missing assistant message error")
	}
	if _, err := (Pi{}).Run(context.Background(), Request{Settings: map[string]string{"mode": "bogus"}}); err == nil {
		t.Error("expected invalid mode error")
	}
}

func TestPiWorkspaceMode(t *testing.T) {
	dir := t.TempDir()
	var got Cmd
	runner := Pi{Exec: func(_ context.Context, cmd Cmd) ([]byte, error) {
		got = cmd
		return []byte(`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"done"}],"stopReason":"stop"}}` + "\n"), nil
	}}
	_, err := runner.Run(context.Background(), Request{
		System:       "sys",
		Prompt:       "work",
		Model:        "m",
		Settings:     map[string]string{"mode": "workspace"},
		WorkspaceDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Dir != dir {
		t.Errorf("dir = %q, want %q", got.Dir, dir)
	}
	if slices.Contains(got.Args, "--no-tools") || !slices.Contains(got.Args, "read,write,edit,bash") {
		t.Errorf("expected workspace tools enabled in args: %v", got.Args)
	}
}
