package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Dsh runs DeepSeek Harness's `dsh --profile headless --json` in an empty
// directory, read-only and never asking for approval, with the message on
// stdin. dsh has no model or system prompt flags, so the runner writes a
// profile patch for the call that sets the model, makes the role's prompt the
// whole system prompt (dsh's own identity, runtime context and workspace
// instructions off), switches off every tool and session persistence, and
// turns on dsh's local credentials store, which the headless profile leaves
// off, so the DeepSeek key saved through dsh web is found. Settings:
// provider (default deepseek-official), reasoning_effort; and price_in,
// price_cached_in and price_out in US dollars per million tokens, since dsh
// reports tokens but not cost.
type Dsh struct {
	Exec    Exec
	Command string // default "dsh"
}

// dshTools are the headless profile's tool plugins, all switched off.
var dshTools = []string{
	"tool-bash", "tool-pwsh", "tool-fs", "tool-fs-search", "tool-web", "tool-jobs",
	"tool-skill", "tool-todo", "tool-goal", "tool-agent-team", "tool-subagent",
	"tool-subagent-fork", "tool-subagent-control", "tool-workflow",
}

// Run makes one call.
func (d Dsh) Run(ctx context.Context, req Request) (Response, error) {
	if err := checkSettings("dsh", req.Settings, append([]string{"provider", "reasoning_effort", "mode"}, priceSettings...)...); err != nil {
		return Response{}, err
	}
	if err := checkMode("dsh", req.Settings); err != nil {
		return Response{}, err
	}
	patch, err := dshPatch(req)
	if err != nil {
		return Response{}, err
	}
	name := d.Command
	if name == "" {
		name = "dsh"
	}
	permMode := "read-only"
	if req.WorkspaceDir != "" {
		permMode = "workspace-write"
	}
	var out []byte
	err = inDir(req.WorkspaceDir, func(dir string) error {
		// The patch sits beside the working directory, not in it.
		patchDir, err := os.MkdirTemp("", "novelist-dsh-patch-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(patchDir)
		file := filepath.Join(patchDir, "patch.json")
		if err := os.WriteFile(file, patch, 0o600); err != nil {
			return err
		}
		args := []string{"--profile", "headless", "--patch", file, "--json",
			"--permission-mode", permMode, "--approval-policy", "never", "-"}
		out, err = d.Exec(ctx, Cmd{Name: name, Args: args, Stdin: req.Prompt, Dir: dir})
		return err
	})
	if err != nil {
		return Response{}, err
	}
	resp, err := parseDsh(out)
	resp.Usage.Model = req.Model
	if err == nil {
		resp.Usage.CostUSD, err = priceCost("dsh", resp.Usage, req.Settings)
	}
	return resp, err
}

// dshPatch is the profile patch for one call: a list of entries, each
// replacing one plugin's config or switching it on or off.
func dshPatch(req Request) ([]byte, error) {
	// dsh reads {{name}} in its system prompt as a variable and fails on
	// one it does not know; a lone {{ is literal.
	if i := strings.Index(req.System, "{{"); i >= 0 && strings.Contains(req.System[i:], "}}") {
		return nil, errors.New(`dsh runner: the system prompt contains "{{" … "}}", which dsh reads as a template variable`)
	}
	entries := []map[string]any{
		{"id": "credentials", "disabled": false},
		{"id": "session-persistence-jsonl", "disabled": true},
		{"id": "agent-instructions", "disabled": true},
		{"id": "system-prompt", "config": map[string]any{
			"includeHarnessIdentity": false,
			"includeRuntimeContext":  false,
			"personaPrefix":          req.System,
		}},
	}
	for _, t := range dshTools {
		if req.WorkspaceDir != "" && (t == "tool-bash" || t == "tool-fs" || t == "tool-fs-search") {
			continue
		}
		entries = append(entries, map[string]any{"id": t, "disabled": true})
	}
	provider, effort := req.Settings["provider"], req.Settings["reasoning_effort"]
	if req.Model == "" && (provider != "" || effort != "") {
		return nil, errors.New("dsh runner: provider and reasoning_effort need a model")
	}
	if req.Model != "" {
		if provider == "" {
			provider = "deepseek-official"
		}
		cfg := map[string]any{"provider": provider, "model": req.Model}
		if effort != "" {
			cfg["reasoningEffort"] = effort
		}
		entries = append(entries, map[string]any{"id": "agent-default-model", "config": cfg})
	}
	return json.MarshalIndent(entries, "", " ")
}

// parseDsh reads dsh's run events. The final event carries the answer and
// how the run ended; usage comes per step, with cache reads and writes
// counted apart from input tokens.
func parseDsh(out []byte) (Response, error) {
	var resp Response
	var failure string
	final := false
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var ev struct {
			Type  string `json:"type"`
			Phase string `json:"phase"`
			Text  string `json:"text"`
			Usage *struct {
				InputTokens      int `json:"inputTokens"`
				OutputTokens     int `json:"outputTokens"`
				CacheReadTokens  int `json:"cacheReadTokens"`
				CacheWriteTokens int `json:"cacheWriteTokens"`
			} `json:"usage"`
			Reason struct {
				Kind  string `json:"kind"`
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"reason"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		switch {
		case ev.Type == "status" && ev.Phase == "step_end" && ev.Usage != nil:
			u := ev.Usage
			resp.Usage.InputTokens += u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
			resp.Usage.OutputTokens += u.OutputTokens
			resp.Usage.CacheReadTokens += u.CacheReadTokens
			resp.Usage.CacheWriteTokens += u.CacheWriteTokens
		case ev.Type == "final":
			final = true
			resp.Text = ev.Text
			if ev.Reason.Kind != "completed" {
				failure = ev.Reason.Kind
				if ev.Reason.Error.Message != "" {
					failure += ": " + ev.Reason.Error.Message
				}
			}
		case ev.Type == "error":
			failure = ev.Message
		}
	}
	switch {
	case failure != "":
		return Response{Usage: resp.Usage}, fmt.Errorf("dsh runner: call failed: %s", failure)
	case !final:
		return resp, errors.New("dsh runner: no final event in the output")
	}
	return resp, nil
}
