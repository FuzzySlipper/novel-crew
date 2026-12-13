package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Pi runs pi's headless mode (`pi -p --mode json`) in an empty directory with
// tools, MCP servers, skills, prompt templates, themes, context files and
// session persistence switched off, keeping extensions enabled so local
// provider extensions (such as Lemonade) still register their models. The
// role's prompt is the system prompt and the message goes on stdin. Settings:
// provider, thinking; and price_in, price_cached_in and price_out in US
// dollars per million tokens.
type Pi struct {
	Exec    Exec
	Command string // default "pi"
}

// Run makes one call.
func (p Pi) Run(ctx context.Context, req Request) (Response, error) {
	if err := checkSettings("pi", req.Settings, append([]string{"provider", "thinking", "mode"}, priceSettings...)...); err != nil {
		return Response{}, err
	}
	if err := checkMode("pi", req.Settings); err != nil {
		return Response{}, err
	}
	provider := req.Settings["provider"]
	if provider != "" && req.Model == "" {
		return Response{}, errors.New("pi runner: provider needs a model")
	}
	name := p.Command
	if name == "" {
		name = "pi"
	}
	args := []string{
		"-p", "--mode", "json",
		"--no-session", "--no-mcp", "--no-skills",
		"--no-prompt-templates", "--no-themes", "--no-context-files",
		"--system-prompt", req.System,
	}
	if req.WorkspaceDir != "" {
		args = append(args, "--tools", "read,write,edit,bash")
	} else {
		args = append(args, "--no-tools")
	}
	if provider != "" {
		args = append(args, "--provider", provider)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if th := req.Settings["thinking"]; th != "" {
		args = append(args, "--thinking", th)
	}
	cmd := Cmd{Name: name, Args: args, Stdin: req.Prompt}
	if req.Partial != nil {
		var sofar strings.Builder
		cmd.Lines = func(line []byte) {
			var ev struct {
				Type    string `json:"type"`
				Message struct {
					Role string `json:"role"`
				} `json:"message"`
				AssistantEvent struct {
					Type  string `json:"type"`
					Delta string `json:"delta"`
				} `json:"assistantMessageEvent"`
			}
			if json.Unmarshal(line, &ev) != nil {
				return
			}
			switch {
			case ev.Type == "message_start" && ev.Message.Role == "assistant":
				sofar.Reset()
			case ev.Type == "message_update" && ev.AssistantEvent.Type == "text_delta" && ev.AssistantEvent.Delta != "":
				sofar.WriteString(ev.AssistantEvent.Delta)
				req.Partial(sofar.String())
			}
		}
	}
	var out []byte
	err := inDir(req.WorkspaceDir, func(dir string) error {
		var err error
		cmd.Dir = dir
		out, err = p.Exec(ctx, cmd)
		return err
	})
	if err != nil {
		return Response{}, err
	}
	resp, err := parsePi(out)
	if resp.Usage.Model == "" {
		resp.Usage.Model = req.Model
	}
	if err == nil {
		resp.Usage.CostUSD, err = priceCost("pi", resp.Usage, req.Settings)
	}
	return resp, err
}

// parsePi reads pi's JSONL event stream. Assistant message_end events carry
// the response text, model name, stop reason and token usage.
func parsePi(out []byte) (Response, error) {
	var resp Response
	var failure string
	seenAssistant := false
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var ev struct {
			Type    string `json:"type"`
			Message struct {
				Role    string `json:"role"`
				Model   string `json:"model"`
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
				Usage struct {
					Input      int `json:"input"`
					Output     int `json:"output"`
					CacheRead  int `json:"cacheRead"`
					CacheWrite int `json:"cacheWrite"`
				} `json:"usage"`
				StopReason   string `json:"stopReason"`
				ErrorMessage string `json:"errorMessage"`
			} `json:"message"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(line, &ev); err != nil {
			continue // ignore non-JSON stderr/startup lines if any
		}
		switch ev.Type {
		case "message_end":
			if ev.Message.Role != "assistant" {
				continue
			}
			seenAssistant = true
			if ev.Message.Model != "" {
				resp.Usage.Model = ev.Message.Model
			}
			u := ev.Message.Usage
			resp.Usage.InputTokens += u.Input + u.CacheRead + u.CacheWrite
			resp.Usage.OutputTokens += u.Output
			resp.Usage.CacheReadTokens += u.CacheRead
			resp.Usage.CacheWriteTokens += u.CacheWrite
			var text strings.Builder
			for _, block := range ev.Message.Content {
				if block.Type == "text" {
					text.WriteString(block.Text)
				}
			}
			resp.Text = text.String()
			if ev.Message.StopReason == "error" || ev.Message.StopReason == "aborted" {
				if ev.Message.ErrorMessage != "" {
					failure = ev.Message.StopReason + ": " + ev.Message.ErrorMessage
				} else {
					failure = ev.Message.StopReason
				}
			}
		case "error":
			if ev.Error != "" {
				failure = ev.Error
			} else {
				failure = "error"
			}
		}
	}
	switch {
	case failure != "":
		return Response{Usage: resp.Usage}, fmt.Errorf("pi runner: call failed: %s", failure)
	case !seenAssistant:
		return resp, errors.New("pi runner: no assistant message in the output")
	}
	return resp, nil
}
