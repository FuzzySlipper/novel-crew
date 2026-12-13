package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Agy runs Antigravity's `agy -p` in an empty directory with its terminal
// sandbox on and no permission bypass, so a tool that needs approval is
// refused. agy has no system prompt flag and no way to switch its built-in
// tools off, so the role's prompt and the message go together, as one
// stream-json message on stdin (an argument would cap the packet's size).
// Settings: effort (low … max, for models named without one); and price_in,
// price_cached_in and price_out in US dollars per million tokens, since agy
// reports tokens but not cost.
type Agy struct {
	Exec    Exec
	Command string // default "agy"
}

// Run makes one call.
func (a Agy) Run(ctx context.Context, req Request) (Response, error) {
	if err := checkSettings("agy", req.Settings, append([]string{"effort", "mode"}, priceSettings...)...); err != nil {
		return Response{}, err
	}
	if err := checkMode("agy", req.Settings); err != nil {
		return Response{}, err
	}
	name := a.Command
	if name == "" {
		name = "agy"
	}
	args := []string{"--input-format", "stream-json", "--output-format", "stream-json",
		"--disable-slash-commands", "--sandbox"}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if e := req.Settings["effort"]; e != "" {
		args = append(args, "--effort", e)
	}
	// In stream-json mode -p takes no prompt of its own; the turns come from stdin.
	args = append(args, "-p", "")
	msg, err := json.Marshal(map[string]any{
		"event":   "user",
		"message": map[string]string{"role": "user", "content": req.System + "\n\n---\n\n" + req.Prompt},
	})
	if err != nil {
		return Response{}, err
	}
	cmd := Cmd{Name: name, Args: args, Stdin: string(msg) + "\n"}
	if req.Partial != nil {
		var sofar strings.Builder
		step := -1
		cmd.Lines = func(line []byte) {
			var ev struct {
				Event string `json:"event"`
				Step  struct {
					Index int    `json:"step_index"`
					Type  string `json:"step_type"`
					Delta string `json:"text_delta"`
				} `json:"step_update"`
			}
			if json.Unmarshal(line, &ev) != nil || ev.Event != "step_update" || ev.Step.Type != "agent_response" || ev.Step.Delta == "" {
				return
			}
			if ev.Step.Index != step { // a new response replaces the last
				step = ev.Step.Index
				sofar.Reset()
			}
			sofar.WriteString(ev.Step.Delta)
			req.Partial(sofar.String())
		}
	}
	var out []byte
	err = inDir(req.WorkspaceDir, func(dir string) error {
		var err error
		cmd.Dir = dir
		out, err = a.Exec(ctx, cmd)
		return err
	})
	if err != nil {
		return Response{}, err
	}
	resp, err := parseAgy(out)
	if resp.Usage.Model == "" {
		resp.Usage.Model = req.Model
	}
	if err == nil {
		resp.Usage.CostUSD, err = priceCost("agy", resp.Usage, req.Settings)
	}
	return resp, err
}

// parseAgy reads agy's stream-json events. The result event carries the
// answer and the call's usage; input tokens include cache reads.
func parseAgy(out []byte) (Response, error) {
	var resp Response
	var result *agyResult
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var ev struct {
			Event string `json:"event"`
			Init  struct {
				Model string `json:"model"`
			} `json:"init"`
			Result *agyResult `json:"result"`
		}
		if err := json.Unmarshal(line, &ev); err != nil {
			continue // agy prints plain warnings and errors too
		}
		switch ev.Event {
		case "init":
			resp.Usage.Model = ev.Init.Model
		case "result":
			result = ev.Result
		}
	}
	if result == nil {
		return resp, errors.New("agy runner: no result event in the output")
	}
	resp.Usage.InputTokens = result.Usage.InputTokens
	resp.Usage.CacheReadTokens = result.Usage.CacheReadTokens
	resp.Usage.OutputTokens = result.Usage.OutputTokens
	if result.Status != "SUCCESS" {
		return resp, fmt.Errorf("agy runner: call failed (%s): %s", result.Status, result.Error)
	}
	resp.Text = result.Response
	return resp, nil
}

type agyResult struct {
	Status   string `json:"status"`
	Response string `json:"response"`
	Error    string `json:"error"`
	Usage    struct {
		InputTokens     int `json:"input_tokens"`
		OutputTokens    int `json:"output_tokens"`
		CacheReadTokens int `json:"cache_read_tokens"`
	} `json:"usage"`
}
