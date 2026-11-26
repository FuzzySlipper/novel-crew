// Command novelist is novel-crew's one command. See docs/spec.md.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"novel-crew/internal/bookstore"
	"novel-crew/internal/canon"
	"novel-crew/internal/config"
	"novel-crew/internal/diag"
	"novel-crew/internal/service"
)

const usage = `usage: novelist COMMAND ...

  lint    BOOK [--canon REV | --worktree] [--format text|json] [--fail-on SEVERITY]
          canon checks: references, order, changes against derived state
  compile BOOK [--canon REV] [--scenes RANGE] [--format text|json]
          build packets into the book store's packet cache
  state   BOOK CHARACTER --at SCENE|EVENT [--canon REV | --worktree] [--format text|json]
          a character's derived state at the start of a scene or event

Not built yet: write, check, trim, run, report, route.

BOOK names a book in the configuration ($NOVELIST_CONFIG, else
~/.config/novelist/books.yml). --canon defaults to the canon repository's HEAD;
--worktree reads its working tree instead (lint and state only). RANGE is a
comma-separated list of scene IDs and ranges in reading order: s01,s03..s07.

Exit codes: 0 ran, 1 a lint finding at or above --fail-on, or compile refused
the canon or failed a scene, 2 usage error, 3 the configuration or canon could
not be read.
`

// Exit codes, as den-wiki lint uses them.
const (
	exitOK       = 0
	exitFindings = 1
	exitUsage    = 2
	exitRead     = 3
)

var planned = map[string]bool{"write": true, "check": true, "trim": true, "run": true, "report": true, "route": true}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], env{
		getenv: os.Getenv, stdout: os.Stdout, stderr: os.Stderr,
		open: service.GitStores, packets: service.DirPackets,
	}))
}

// env is what the command needs from outside: the environment, output, and
// how to open each book's canon and packet cache.
type env struct {
	getenv  func(string) string
	stdout  io.Writer
	stderr  io.Writer
	open    service.StoreOpener
	packets service.PacketsOpener
}

func run(ctx context.Context, args []string, e env) int {
	stdout, stderr := e.stdout, e.stderr
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(stdout, usage)
		return exitOK
	}
	switch cmd := args[0]; {
	case cmd == "lint":
		return e.lint(ctx, args[1:])
	case cmd == "state":
		return e.state(ctx, args[1:])
	case cmd == "compile":
		return e.compile(ctx, args[1:])
	case planned[cmd]:
		fmt.Fprintf(stderr, "novelist: %s is not built yet\n", cmd)
		return exitUsage
	default:
		fmt.Fprintf(stderr, "novelist: unknown command %q\n\n%s", cmd, usage)
		return exitUsage
	}
}

// canonFlags are the flags every canon-reading command takes.
type canonFlags struct {
	rev      string
	worktree bool
	format   string
}

func (c *canonFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&c.rev, "canon", "", "canon revision (default HEAD)")
	fs.BoolVar(&c.worktree, "worktree", false, "read the canon's working tree instead of a commit")
	fs.StringVar(&c.format, "format", "text", "output format: text or json")
}

func (c *canonFlags) revision() (string, error) {
	if c.worktree && c.rev != "" {
		return "", errors.New("--canon and --worktree cannot both be given")
	}
	if c.format != "text" && c.format != "json" {
		return "", fmt.Errorf("--format must be text or json, not %q", c.format)
	}
	if c.worktree {
		return canon.Worktree, nil
	}
	return c.rev, nil
}

// parse reads flags given before, between or after positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

func (e env) service() (*service.Service, int) {
	path, err := config.Path(e.getenv)
	if err != nil {
		fmt.Fprintln(e.stderr, "novelist:", err)
		return nil, exitRead
	}
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(e.stderr, "novelist:", err)
		return nil, exitRead
	}
	return service.New(cfg, e.open, e.packets), exitOK
}

func (e env) fail(err error) int {
	fmt.Fprintln(e.stderr, "novelist:", err)
	if canon.IsReadError(err) {
		return exitRead
	}
	return exitUsage
}

func (e env) flagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("novelist "+name, flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	return fs
}

func (e env) lint(ctx context.Context, args []string) int {
	fs := e.flagSet("lint")
	var cf canonFlags
	cf.register(fs)
	failOn := fs.String("fail-on", "error", "exit 1 on a finding at or above this severity: info, warning or error")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(positional) != 1 {
		fmt.Fprintln(e.stderr, "novelist lint: want exactly one BOOK")
		return exitUsage
	}
	rev, err := cf.revision()
	if err != nil {
		fmt.Fprintln(e.stderr, "novelist lint:", err)
		return exitUsage
	}
	threshold, err := diag.ParseSeverity(*failOn)
	if err != nil {
		fmt.Fprintln(e.stderr, "novelist lint:", err)
		return exitUsage
	}
	svc, code := e.service()
	if svc == nil {
		return code
	}
	report, err := svc.Lint(ctx, positional[0], rev)
	if err != nil {
		return e.fail(err)
	}
	if cf.format == "json" {
		writeJSON(e.stdout, report)
	} else {
		for _, f := range report.Findings {
			fmt.Fprintln(e.stdout, f)
		}
		fmt.Fprintf(e.stdout, "%s at %s: %d errors, %d warnings, %d info\n",
			report.Book, short(report.Canon), report.Counts["error"], report.Counts["warning"], report.Counts["info"])
	}
	if worst, any := diag.Worst(report.Findings); any && worst >= threshold {
		return exitFindings
	}
	return exitOK
}

func (e env) state(ctx context.Context, args []string) int {
	fs := e.flagSet("state")
	var cf canonFlags
	cf.register(fs)
	at := fs.String("at", "", "the scene or event to give state at the start of")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(positional) != 2 || *at == "" {
		fmt.Fprintln(e.stderr, "novelist state: want BOOK CHARACTER --at SCENE|EVENT")
		return exitUsage
	}
	rev, err := cf.revision()
	if err != nil {
		fmt.Fprintln(e.stderr, "novelist state:", err)
		return exitUsage
	}
	svc, code := e.service()
	if svc == nil {
		return code
	}
	r, err := svc.State(ctx, positional[0], rev, positional[1], *at)
	if err != nil {
		return e.fail(err)
	}
	if r.LintErrors > 0 {
		fmt.Fprintf(e.stderr, "novelist: the canon has %d lint errors, so this state may be wrong; run novelist lint\n", r.LintErrors)
	}
	if cf.format == "json" {
		writeJSON(e.stdout, r)
		return exitOK
	}
	writeState(e.stdout, r)
	return exitOK
}

func (e env) compile(ctx context.Context, args []string) int {
	fs := e.flagSet("compile")
	rev := fs.String("canon", "", "canon commit (default HEAD)")
	scenes := fs.String("scenes", "", "scenes to compile, e.g. s01,s03..s07 (default all)")
	format := fs.String("format", "text", "output format: text or json")
	worktree := fs.Bool("worktree", false, "not accepted: compile pins a canon commit")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if *worktree {
		fmt.Fprintln(e.stderr, "novelist compile: packets are built from a commit, never the working tree; commit the canon and compile that")
		return exitUsage
	}
	if len(positional) != 1 {
		fmt.Fprintln(e.stderr, "novelist compile: want exactly one BOOK")
		return exitUsage
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(e.stderr, "novelist compile: --format must be text or json, not %q\n", *format)
		return exitUsage
	}
	svc, code := e.service()
	if svc == nil {
		return code
	}
	report, err := svc.Compile(ctx, positional[0], *rev, *scenes)
	if err != nil {
		return e.fail(err)
	}
	if *format == "json" {
		writeJSON(e.stdout, report)
	} else {
		writeCompile(e.stdout, report)
	}
	if report.Failed() {
		return exitFindings
	}
	return exitOK
}

func writeCompile(w io.Writer, r service.CompileReport) {
	fmt.Fprintf(w, "%s at %s, packet format %d\n", r.Book, short(r.Canon), r.Format)
	if len(r.LintErrors) > 0 {
		for _, f := range r.LintErrors {
			fmt.Fprintln(w, f)
		}
		fmt.Fprintf(w, "compile refused: the canon has %d lint errors\n", len(r.LintErrors))
		return
	}
	counts := map[string]int{}
	for _, s := range r.Scenes {
		counts[s.Status]++
		detail := s.Path
		if s.Error != "" {
			detail = s.Error
		}
		fmt.Fprintf(w, "  %-8s %6d tokens  %-11s %s\n", s.Scene, s.Tokens, strings.ReplaceAll(s.Status, "_", " "), detail)
	}
	fmt.Fprintf(w, "%d packets: %d written, %d unchanged, %d over budget, %d failed\n", len(r.Scenes),
		counts[bookstore.Written], counts[bookstore.Unchanged], counts[service.OverBudget], counts[service.Failed])
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func short(rev string) string {
	if len(rev) > 12 && rev != canon.Worktree {
		return rev[:12]
	}
	return rev
}

func since(s string) string { return "since " + s }

func writeState(w io.Writer, r service.StateReport) {
	fmt.Fprintf(w, "%s at the start of %s, canon %s\n", r.Character, r.At, short(r.Canon))
	if r.Position != nil {
		fmt.Fprintf(w, "  %-14s %s\n", "reading order", r.Position)
	}
	story := fmt.Sprintf("%d of %d", r.TimelineIndex, r.TimelineLength)
	if r.Event != r.At {
		story = "event " + r.Event + ", " + story
	}
	if r.Period != "" {
		story += ", " + r.Period
	}
	fmt.Fprintf(w, "  %-14s %s\n", "timeline", story)
	if r.DiedIn != "" {
		fmt.Fprintf(w, "  dead, %s\n", since(r.DiedIn))
	}
	line := func(label string, e *service.Entry) {
		if e == nil {
			fmt.Fprintf(w, "  %-14s -\n", label)
			return
		}
		text := e.Says
		if e.ID != "" && text != "" {
			text = e.ID + " (" + text + ")"
		} else if e.ID != "" {
			text = e.ID
		}
		fmt.Fprintf(w, "  %-14s %s, %s\n", label, text, since(e.Since))
	}
	list := func(label string, entries []service.Entry, sep string) {
		if len(entries) == 0 {
			fmt.Fprintf(w, "  %-14s -\n", label)
			return
		}
		for i, e := range entries {
			name := label
			if i > 0 {
				name = ""
			}
			text := e.ID
			if e.Says != "" {
				text += sep + e.Says
			}
			fmt.Fprintf(w, "  %-14s %s, %s\n", name, text, since(e.Since))
		}
	}
	line("at", r.Place)
	list("knows", r.Knows, ": ")
	list("believes", r.Believes, ": ")
	list("carries", r.Carries, ": ")
	list("injuries", r.Injuries, ": ")
	list("relationships", r.Relationships, " → ")
	line("wants", r.Wants)
	line("feels", r.Feels)
}
