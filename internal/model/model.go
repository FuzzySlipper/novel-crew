// Package model runs a model for one role (writer, checker, trimmer) behind
// one interface. The runners call coding harnesses headlessly (claude -p,
// codex exec, agy -p, dsh headless) and record tokens and, where known, cost.
package model

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

// Request is one call: a system prompt (the role's versioned prompt), the
// user message, the model and the role's settings.
type Request struct {
	System   string
	Prompt   string
	Model    string
	Settings map[string]string
	// WorkspaceDir, when set, runs the harness as an agent loop inside that
	// scratch directory with file and shell tools enabled instead of a
	// tool-less single-shot call in an empty directory.
	WorkspaceDir string
	// Partial, when set, is told the answer so far as it arrives, by
	// runners whose harness streams (claude, agy, pi). Others never call it.
	Partial func(sofar string)
}

// Usage is what one call cost. InputTokens counts every input token, cached
// or not; CacheReadTokens and CacheWriteTokens say how many of them were read
// from or written to a prompt cache.
type Usage struct {
	InputTokens      int `json:"input_tokens"`
	OutputTokens     int `json:"output_tokens"`
	CacheReadTokens  int `json:"cache_read_tokens"`
	CacheWriteTokens int `json:"cache_write_tokens"`
	// CostUSD is nil when the runner cannot know it.
	CostUSD *float64 `json:"cost_usd"`
	// Model is the model the runner reports having used, when it says.
	Model string `json:"model,omitempty"`
}

// Response is a call's answer.
type Response struct {
	Text  string
	Usage Usage
}

// Runner runs one call.
type Runner interface {
	Run(ctx context.Context, req Request) (Response, error)
}

// Cmd is one process to run.
type Cmd struct {
	Name  string
	Args  []string
	Stdin string
	// Dir is the working directory; runners use an empty one so no project
	// context leaks into the call.
	Dir string
	// Lines, when set, is given each line of standard output as it comes.
	Lines func(line []byte)
}

// Exec runs a process and returns its standard output.
type Exec func(ctx context.Context, cmd Cmd) ([]byte, error)

// SystemExec runs a real process. Its error carries the end of stderr.
func SystemExec(ctx context.Context, c Cmd) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Stdin = strings.NewReader(c.Stdin)
	cmd.Dir = c.Dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	var out []byte
	var err error
	if c.Lines == nil {
		out, err = cmd.Output()
	} else {
		out, err = streamLines(cmd, c.Lines)
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 2000 {
			msg = "…" + msg[len(msg)-2000:]
		}
		if msg != "" {
			return out, fmt.Errorf("%s: %w: %s", c.Name, err, msg)
		}
		return out, fmt.Errorf("%s: %w", c.Name, err)
	}
	return out, nil
}

// streamLines runs cmd, handing each line of its output to lines as it
// comes, and returns the whole output.
func streamLines(cmd *exec.Cmd, lines func([]byte)) ([]byte, error) {
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	r := bufio.NewReaderSize(pipe, 64*1024)
	for {
		line, rerr := r.ReadBytes('\n')
		out.Write(line)
		if len(bytes.TrimSpace(line)) > 0 {
			lines(bytes.TrimSpace(line))
		}
		if rerr != nil {
			break
		}
	}
	return out.Bytes(), cmd.Wait()
}

// withEmptyDir runs f in a fresh empty directory, removed afterwards.
func withEmptyDir(f func(dir string) error) error {
	dir, err := os.MkdirTemp("", "novelist-call-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	return f(dir)
}

// inDir runs f in workspace when set, otherwise in a fresh empty directory.
func inDir(workspace string, f func(dir string) error) error {
	if workspace != "" {
		return f(workspace)
	}
	return withEmptyDir(f)
}

// checkMode validates the optional "mode" setting ("single" or "workspace").
func checkMode(runner string, settings map[string]string) error {
	switch m := settings["mode"]; m {
	case "", "single", "workspace":
		return nil
	default:
		return fmt.Errorf("%s runner: mode must be single or workspace, not %q", runner, m)
	}
}

// checkSettings rejects settings a runner does not know, so a typo in a run
// configuration is an error rather than silently ignored.
func checkSettings(runner string, settings map[string]string, known ...string) error {
	allowed := map[string]bool{}
	for _, k := range known {
		allowed[k] = true
	}
	var bad []string
	for k := range settings {
		if !allowed[k] {
			bad = append(bad, k)
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return fmt.Errorf("%s runner: unknown settings %s (known: %s)", runner, strings.Join(bad, ", "), strings.Join(known, ", "))
	}
	return nil
}

// Claude runs `claude -p` with tools, MCP servers, slash commands and
// session persistence off, the role's prompt as the system prompt, and the
// message on stdin. Settings: effort (low … max), and bare ("true") for
// --bare, which needs ANTHROPIC_API_KEY.
type Claude struct {
	Exec    Exec
	Command string // default "claude"
}

// Run makes one call.
func (c Claude) Run(ctx context.Context, req Request) (Response, error) {
	if err := checkSettings("claude", req.Settings, "effort", "bare", "mode"); err != nil {
		return Response{}, err
	}
	if err := checkMode("claude", req.Settings); err != nil {
		return Response{}, err
	}
	name := c.Command
	if name == "" {
		name = "claude"
	}
	format := []string{"--output-format", "json"}
	if req.Partial != nil {
		format = []string{"--output-format", "stream-json", "--verbose", "--include-partial-messages"}
	}
	args := append([]string{"-p"}, format...)
	args = append(args, "--system-prompt", req.System,
		"--strict-mcp-config", "--no-session-persistence", "--disable-slash-commands")
	if req.WorkspaceDir != "" {
		args = append(args, "--tools", "Read,Write,Edit,Bash", "--permission-mode", "bypassPermissions")
	} else {
		args = append(args, "--tools", "")
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if e := req.Settings["effort"]; e != "" {
		args = append(args, "--effort", e)
	}
	if b := req.Settings["bare"]; b != "" {
		on, err := strconv.ParseBool(b)
		if err != nil {
			return Response{}, fmt.Errorf("claude runner: bare must be true or false, not %q", b)
		}
		if on {
			args = append(args, "--bare")
		}
	}
	cmd := Cmd{Name: name, Args: args, Stdin: req.Prompt}
	var result []byte
	if req.Partial != nil {
		var sofar strings.Builder
		cmd.Lines = func(line []byte) {
			var ev struct {
				Type  string `json:"type"`
				Event struct {
					Type  string `json:"type"`
					Delta struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"delta"`
				} `json:"event"`
			}
			if json.Unmarshal(line, &ev) != nil {
				return
			}
			switch {
			case ev.Type == "stream_event" && ev.Event.Type == "content_block_delta" && ev.Event.Delta.Type == "text_delta":
				sofar.WriteString(ev.Event.Delta.Text)
				req.Partial(sofar.String())
			case ev.Type == "result":
				result = append([]byte(nil), line...)
			}
		}
	}
	var out []byte
	err := inDir(req.WorkspaceDir, func(dir string) error {
		var err error
		cmd.Dir = dir
		out, err = c.Exec(ctx, cmd)
		return err
	})
	if err != nil {
		return Response{}, err
	}
	if req.Partial != nil {
		if result == nil {
			result = lastResult(out)
		}
		out = result
	}
	return parseClaude(out)
}

// lastResult finds the result event in claude's stream-json output, for an
// Exec that did not hand over its lines as they came.
func lastResult(out []byte) []byte {
	lines := bytes.Split(out, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		var ev struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(bytes.TrimSpace(lines[i]), &ev) == nil && ev.Type == "result" {
			return lines[i]
		}
	}
	return nil
}

func parseClaude(out []byte) (Response, error) {
	var r struct {
		Type      string   `json:"type"`
		Subtype   string   `json:"subtype"`
		IsError   bool     `json:"is_error"`
		Result    string   `json:"result"`
		TotalCost *float64 `json:"total_cost_usd"`
		Usage     struct {
			InputTokens              int `json:"input_tokens"`
			OutputTokens             int `json:"output_tokens"`
			CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		} `json:"usage"`
		ModelUsage map[string]json.RawMessage `json:"modelUsage"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &r); err != nil {
		return Response{}, fmt.Errorf("claude runner: output is not the expected JSON: %w", err)
	}
	usage := Usage{
		InputTokens:     r.Usage.InputTokens + r.Usage.CacheReadInputTokens + r.Usage.CacheCreationInputTokens,
		OutputTokens:    r.Usage.OutputTokens,
		CacheReadTokens: r.Usage.CacheReadInputTokens, CacheWriteTokens: r.Usage.CacheCreationInputTokens,
		CostUSD: r.TotalCost,
	}
	var models []string
	for m := range r.ModelUsage {
		models = append(models, m)
	}
	sort.Strings(models)
	usage.Model = strings.Join(models, ",")
	if r.IsError || r.Subtype != "success" {
		return Response{Usage: usage}, fmt.Errorf("claude runner: call failed (%s): %s", r.Subtype, r.Result)
	}
	return Response{Text: r.Result, Usage: usage}, nil
}

// Codex runs `codex exec --json` in a read-only sandbox in an empty
// directory, with the role's prompt and the message together on stdin
// (codex has no system prompt flag). Settings: reasoning_effort; and
// price_in, price_cached_in and price_out in US dollars per million tokens,
// since codex reports tokens but not cost.
type Codex struct {
	Exec    Exec
	Command string // default "codex"
}

// Run makes one call.
func (c Codex) Run(ctx context.Context, req Request) (Response, error) {
	if err := checkSettings("codex", req.Settings, append([]string{"reasoning_effort", "mode"}, priceSettings...)...); err != nil {
		return Response{}, err
	}
	if err := checkMode("codex", req.Settings); err != nil {
		return Response{}, err
	}
	name := c.Command
	if name == "" {
		name = "codex"
	}
	sandbox := "read-only"
	if req.WorkspaceDir != "" {
		sandbox = "workspace-write"
	}
	args := []string{"exec", "--json", "--sandbox", sandbox, "--skip-git-repo-check", "--ephemeral", "--color", "never"}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if e := req.Settings["reasoning_effort"]; e != "" {
		args = append(args, "-c", "model_reasoning_effort="+strconv.Quote(e))
	}
	prompt := req.System + "\n\n---\n\n" + req.Prompt
	var out []byte
	err := inDir(req.WorkspaceDir, func(dir string) error {
		var err error
		full := append(append([]string(nil), args...), "--cd", dir, "-")
		out, err = c.Exec(ctx, Cmd{Name: name, Args: full, Stdin: prompt, Dir: dir})
		return err
	})
	if err != nil {
		return Response{}, err
	}
	resp, err := parseCodex(out)
	resp.Usage.Model = req.Model
	if err == nil {
		resp.Usage.CostUSD, err = priceCost("codex", resp.Usage, req.Settings)
	}
	return resp, err
}

func parseCodex(out []byte) (Response, error) {
	var resp Response
	var failure string
	completed := false
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var ev struct {
			Type string `json:"type"`
			Item struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
			Usage struct {
				InputTokens       int `json:"input_tokens"`
				CachedInputTokens int `json:"cached_input_tokens"`
				CacheWriteTokens  int `json:"cache_write_input_tokens"`
				OutputTokens      int `json:"output_tokens"`
			} `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(line, &ev); err != nil {
			continue // codex may print non-event lines; they carry nothing we use
		}
		switch ev.Type {
		case "item.completed":
			if ev.Item.Type == "agent_message" {
				resp.Text = ev.Item.Text // the last message is the answer
			}
		case "turn.completed":
			completed = true
			resp.Usage.InputTokens += ev.Usage.InputTokens
			resp.Usage.CacheReadTokens += ev.Usage.CachedInputTokens
			resp.Usage.CacheWriteTokens += ev.Usage.CacheWriteTokens
			resp.Usage.OutputTokens += ev.Usage.OutputTokens
		case "turn.failed":
			failure = ev.Error.Message
		case "error":
			failure = ev.Message
		}
	}
	switch {
	case failure != "":
		return resp, fmt.Errorf("codex runner: call failed: %s", failure)
	case !completed:
		return resp, errors.New("codex runner: no turn.completed event in the output")
	}
	return resp, nil
}

// priceSettings are the settings priceCost reads.
var priceSettings = []string{"price_in", "price_cached_in", "price_out"}

// priceCost prices a call from the price settings (US dollars per million
// tokens), or returns nil when they are not set, for runners whose harness
// reports tokens but not cost. Input tokens not read from a cache are priced
// at price_in, cache reads at price_cached_in (default price_in).
func priceCost(runner string, u Usage, settings map[string]string) (*float64, error) {
	priceIn, okIn := settings["price_in"]
	priceOut, okOut := settings["price_out"]
	if !okIn && !okOut {
		return nil, nil
	}
	if !okIn || !okOut {
		return nil, fmt.Errorf("%s runner: set both price_in and price_out, or neither", runner)
	}
	parse := func(name, v string) (float64, error) {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 {
			return 0, fmt.Errorf("%s runner: %s must be a price per million tokens, not %q", runner, name, v)
		}
		return f, nil
	}
	in, err := parse("price_in", priceIn)
	if err != nil {
		return nil, err
	}
	outPrice, err := parse("price_out", priceOut)
	if err != nil {
		return nil, err
	}
	cached := in
	if v, ok := settings["price_cached_in"]; ok {
		if cached, err = parse("price_cached_in", v); err != nil {
			return nil, err
		}
	}
	fresh := u.InputTokens - u.CacheReadTokens
	if fresh < 0 {
		fresh = 0
	}
	cost := (float64(fresh)*in + float64(u.CacheReadTokens)*cached + float64(u.OutputTokens)*outPrice) / 1e6
	return &cost, nil
}

// Script is a scripted runner for tests: it answers each call with the next
// reply and records the requests.
type Script struct {
	Replies  []Reply
	Requests []Request
}

// Reply is one scripted answer.
type Reply struct {
	Text  string
	Usage Usage
	Err   error
}

// Run returns the next reply.
func (s *Script) Run(_ context.Context, req Request) (Response, error) {
	s.Requests = append(s.Requests, req)
	if len(s.Replies) == 0 {
		return Response{}, errors.New("script runner: no replies left")
	}
	r := s.Replies[0]
	s.Replies = s.Replies[1:]
	return Response{Text: r.Text, Usage: r.Usage}, r.Err
}

// Func is a runner made from a function, for tests.
type Func func(ctx context.Context, req Request) (Response, error)

// Run calls the function.
func (f Func) Run(ctx context.Context, req Request) (Response, error) { return f(ctx, req) }
