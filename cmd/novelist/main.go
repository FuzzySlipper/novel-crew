// Command novelist is novel-crew's one command. See docs/spec.md.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"novel-crew/internal/activity"
	"novel-crew/internal/bookstore"
	"novel-crew/internal/canon"
	"novel-crew/internal/config"
	"novel-crew/internal/diag"
	"novel-crew/internal/service"
	"novel-crew/internal/web"
)

const usage = `usage: novelist COMMAND ...

  serve   [--listen ADDR | --host HOST --port PORT] [--base-path PATH]
          web pages for canon, runs and triage (default 0.0.0.0:7480, the LAN)
  new     BOOK --canon DIR --store DIR [--title TITLE] [--interview] [--format text|json]
          make a book: a committed canon repository, a store, and its entry
          in the configuration; --interview asks the interview's first round
  lint    BOOK [--canon REV | --worktree] [--format text|json] [--fail-on SEVERITY]
          canon checks: references, order, changes against derived state
  compile BOOK [--canon REV] [--scenes RANGE] [--format text|json]
          build packets into the book store's packet cache
  state   BOOK CHARACTER --at SCENE|EVENT [--canon REV | --worktree] [--format text|json]
          a character's derived state at the start of a scene or event
  run     BOOK --config FILE [--scenes RANGE] [--format text|json]
          make a run from a run config: compile its scenes, then write them
  write   BOOK RUN [--scenes RANGE] [--format text|json]
          write a run's scenes that are not written yet, in reading order
  check   BOOK RUN [--checkers LIST] [--scenes RANGE] [--roles FILE] [--format text|json]
          run checkers over a run's written scenes (default: all it has)
  check-draft [--prose FILE] [--inventions FILE] [--target N] [--tolerance N]
          check a workspace writer's prose.md and inventions.json locally
  report  BOOK RUN [--against RUN]... [--format markdown|json]
          counts, inventions, triage, findings, polish and cost; writes report.md
  council BOOK --config FILE [--scene SCENE] [--runs RUN1,RUN2] [--pages ID1,ID2] [--files F1,F2] [--topic TEXT] [--rounds N] [--format markdown|json]
          run a multi-round editorial council with blind round 1 and a shepherd decision
  notes   BOOK [--open] [--on SCENE|PAGE] [--run RUN] [--format text|json]
          the notes people left on the pages, for agents to answer
  notes   BOOK take NOTE | BOOK close NOTE --said TEXT [--commit REV] [--run RUN]
          mark a note as being worked on, or answer it
  questions BOOK [--waiting | --answered] [--round ROUND] [--format text|json]
          the questions agents asked people, and their answers
  questions BOOK ask --file FILE | --text TEXT [--help-text TEXT] [--choices A,B,… [--many]] [--on SCENE|PAGE] [--run RUN]
          ask a person a round of questions, or one, on the pages
  questions BOOK interview | BOOK wait ROUND [--timeout DURATION] | BOOK use QUESTION --said TEXT [--commit REV]
          ask the interview; wait for a round's answers (exit 4 at the
          timeout); say what came of an answer
  questions BOOK involvement [hands-off | milestones | together]
          how much people want to be asked, and what that asks of agents;
          follow it when deciding whether to ask
  guide   ROLE
          the guide an agent session in that role follows: planner
  stop    BOOK RUN [--format text|json]
          ask a run's work, in any process, to stop before its next model call

Not built yet: trim, route.

BOOK names a book in the configuration ($NOVELIST_CONFIG, else
~/.config/novelist/books.yml). --canon defaults to the canon repository's HEAD;
--worktree reads its working tree instead (lint and state only). RANGE is a
comma-separated list of scene IDs and ranges in reading order: s01,s03..s07.

Commands that do work record it in the book store's activity.jsonl, where
the pages show it. Set $NOVELIST_ACTOR to who is running them (an agent's
seat, such as novel-salt-ledger.planner); without it they are recorded as
the command line's.

Exit codes: 0 ran, 1 a lint finding at or above --fail-on, or compile refused
the canon or failed a scene, 2 usage error, 3 the configuration or canon could
not be read, 4 questions wait timed out before the round was answered.
`

// Exit codes, as den-wiki lint uses them.
const (
	exitOK       = 0
	exitFindings = 1
	exitUsage    = 2
	exitRead     = 3
)

var planned = map[string]bool{"trim": true, "route": true}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], env{
		getenv: os.Getenv, stdout: os.Stdout, stderr: os.Stderr, readFile: os.ReadFile,
		deps: service.Deps{Canon: service.GitCanon, Books: service.DirBookStore, Runners: service.HarnessRunners, Clock: time.Now,
			Host: hostname(), PID: os.Getpid()},
	}))
}

func hostname() string {
	h, _ := os.Hostname()
	return h
}

// env is what the command needs from outside: the environment, output,
// files, and the service's dependencies.
type env struct {
	getenv   func(string) string
	stdout   io.Writer
	stderr   io.Writer
	readFile func(string) ([]byte, error)
	deps     service.Deps
}

func run(ctx context.Context, args []string, e env) int {
	stdout, stderr := e.stdout, e.stderr
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(stdout, usage)
		return exitOK
	}
	switch cmd := args[0]; {
	case cmd == "new":
		return e.newBook(ctx, args[1:])
	case cmd == "serve":
		return e.serve(ctx, args[1:])
	case cmd == "lint":
		return e.lint(ctx, args[1:])
	case cmd == "state":
		return e.state(ctx, args[1:])
	case cmd == "compile":
		return e.compile(ctx, args[1:])
	case cmd == "run":
		return e.runCmd(ctx, args[1:])
	case cmd == "write":
		return e.write(ctx, args[1:])
	case cmd == "check":
		return e.check(ctx, args[1:])
	case cmd == "check-draft":
		return e.checkDraft(args[1:])
	case cmd == "notes":
		return e.notes(ctx, args[1:])
	case cmd == "guide":
		return e.guide(args[1:])
	case cmd == "questions":
		return e.questions(ctx, args[1:])
	case cmd == "stop":
		return e.stop(ctx, args[1:])
	case cmd == "report":
		return e.report(ctx, args[1:])
	case cmd == "council":
		return e.council(ctx, args[1:])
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
	deps := e.deps
	deps.Actor = strings.TrimSpace(e.getenv("NOVELIST_ACTOR"))
	return service.New(cfg, deps), exitOK
}

// DefaultListen is where novelist serve listens: every interface, so the
// pages can be reached from other machines on the network.
const DefaultListen = "0.0.0.0:7480"

// loadConfig reads the configuration, or gives an empty one when the file
// does not exist yet.
func (e env) loadConfig() (config.Config, string, error) {
	path, err := config.Path(e.getenv)
	if err != nil {
		return config.Config{}, "", err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return config.Config{}, path, nil
	}
	cfg, err := config.Load(path)
	return cfg, path, err
}

func (e env) serve(ctx context.Context, args []string) int {
	fs := e.flagSet("serve")
	listen := fs.String("listen", DefaultListen, "address to listen on")
	host := fs.String("host", "", "host to bind (overrides --listen host when set)")
	port := fs.String("port", "", "port to bind (overrides --listen port when set)")
	basePath := fs.String("base-path", "", "URL prefix when mounted behind a reverse proxy (e.g. /api/v1/p/demo/ext/novelist)")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(positional) != 0 {
		fmt.Fprintln(e.stderr, "novelist serve: takes no arguments; books come from the configuration")
		return exitUsage
	}
	addr := *listen
	if *host != "" || *port != "" {
		h, p, err := net.SplitHostPort(addr)
		if err != nil {
			h, p = "0.0.0.0", "7480"
		}
		if *host != "" {
			h = *host
		}
		if *port != "" {
			p = *port
		}
		addr = net.JoinHostPort(h, p)
	}
	if _, path, err := e.loadConfig(); err != nil {
		fmt.Fprintln(e.stderr, "novelist:", err)
		return exitRead
	} else {
		fmt.Fprintf(e.stdout, "books from %s (read again on every request)\n", path)
	}
	srv, err := web.New(func() (*service.Service, error) {
		cfg, _, err := e.loadConfig()
		if err != nil {
			return nil, err
		}
		deps := e.deps
		deps.Actor = activity.Pages
		return service.New(cfg, deps), nil
	}, log.New(e.stderr, "novelist serve: ", log.LstdFlags))
	if err != nil {
		fmt.Fprintln(e.stderr, "novelist serve:", err)
		return exitRead
	}
	srv.BasePath = *basePath
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintln(e.stderr, "novelist serve:", err)
		return exitUsage
	}
	for _, u := range urls(ln.Addr()) {
		fmt.Fprintf(e.stdout, "serving on %s\n", u)
	}
	// Requests share ctx, so live streams end when the server stops.
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan error, 1)
	go func() { done <- hs.Serve(ln) }()
	select {
	case err := <-done:
		fmt.Fprintln(e.stderr, "novelist serve:", err)
		return exitRead
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = hs.Shutdown(shutdown)
	fmt.Fprintln(e.stdout, "stopped")
	return exitOK
}

// urls lists the addresses a listener can be reached at: each IPv4 address
// of this machine when it listens on all of them.
func urls(addr net.Addr) []string {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok {
		return []string{"http://" + addr.String() + "/"}
	}
	if !tcp.IP.IsUnspecified() {
		return []string{fmt.Sprintf("http://%s/", tcp.String())}
	}
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
			out = append(out, fmt.Sprintf("http://%s:%d/", ipn.IP, tcp.Port))
		}
	}
	if len(out) == 0 {
		out = append(out, fmt.Sprintf("http://localhost:%d/", tcp.Port))
	}
	return out
}

func (e env) newBook(ctx context.Context, args []string) int {
	fs := e.flagSet("new")
	canonDir := fs.String("canon", "", "directory for the new canon repository (missing or empty)")
	storeDir := fs.String("store", "", "directory for the book's store (missing or empty)")
	title := fs.String("title", "", "the book's title (default: from its name)")
	interview := fs.Bool("interview", false, "ask the interview's first round, for a person to answer on the pages")
	format := fs.String("format", "text", "output format: text or json")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(positional) != 1 || *canonDir == "" || *storeDir == "" {
		fmt.Fprintln(e.stderr, "novelist new: want BOOK --canon DIR --store DIR")
		return exitUsage
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(e.stderr, "novelist new: --format must be text or json, not %q\n", *format)
		return exitUsage
	}
	cfg, path, err := e.loadConfig()
	if err != nil {
		fmt.Fprintln(e.stderr, "novelist:", err)
		return exitRead
	}
	svc := service.New(cfg, e.deps)
	res, err := svc.NewBook(ctx, path, positional[0], *title, *canonDir, *storeDir)
	if err != nil {
		return e.fail(err)
	}
	if *interview {
		// The configuration now has the book in it.
		svc, code := e.service()
		if svc == nil {
			return code
		}
		r, err := svc.Interview(ctx, res.Book)
		if err != nil {
			return e.fail(err)
		}
		res.Interview = r.ID
	}
	if *format == "json" {
		writeJSON(e.stdout, res)
		return exitOK
	}
	fmt.Fprintf(e.stdout, "made %s (%s)\n", res.Book, res.Title)
	fmt.Fprintf(e.stdout, "  canon   %s, committed as %s\n", res.Canon, short(res.Commit))
	fmt.Fprintf(e.stdout, "  store   %s\n", res.Store)
	fmt.Fprintf(e.stdout, "  config  %s\n", res.Config)
	for _, f := range res.Findings {
		fmt.Fprintln(e.stdout, "  "+f.String())
	}
	if res.Interview != "" {
		fmt.Fprintf(e.stdout, "  asked   the interview, round %s: novelist questions %s wait %s\n", res.Interview, res.Book, res.Interview)
	}
	fmt.Fprintf(e.stdout, "Write pages under %s/wiki, then: novelist lint %s --worktree\n", res.Canon, res.Book)
	return exitOK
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

func (e env) runCmd(ctx context.Context, args []string) int {
	fs := e.flagSet("run")
	configPath := fs.String("config", "", "the run config file")
	scenes := fs.String("scenes", "", "scenes to run, replacing the config's (e.g. s01..s05)")
	format := fs.String("format", "text", "output format: text or json")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(positional) != 1 || *configPath == "" {
		fmt.Fprintln(e.stderr, "novelist run: want BOOK --config FILE")
		return exitUsage
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(e.stderr, "novelist run: --format must be text or json, not %q\n", *format)
		return exitUsage
	}
	data, err := e.readFile(*configPath)
	if err != nil {
		fmt.Fprintln(e.stderr, "novelist run:", err)
		return exitRead
	}
	svc, code := e.service()
	if svc == nil {
		return code
	}
	report, err := svc.Run(ctx, positional[0], data, *scenes)
	if *format == "json" && err == nil {
		writeJSON(e.stdout, report)
	} else {
		if len(report.Compile.LintErrors) > 0 || report.Compile.Failed() {
			writeCompile(e.stdout, report.Compile)
		}
		if report.Write != nil {
			writeWrite(e.stdout, *report.Write)
		}
		if report.Check != nil {
			writeCheck(e.stdout, *report.Check)
		}
	}
	if err != nil {
		return e.fail(err)
	}
	if report.Failed() {
		return exitFindings
	}
	return exitOK
}

func (e env) write(ctx context.Context, args []string) int {
	fs := e.flagSet("write")
	scenes := fs.String("scenes", "", "the run's scenes to write (default all not yet written)")
	format := fs.String("format", "text", "output format: text or json")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(positional) != 2 {
		fmt.Fprintln(e.stderr, "novelist write: want BOOK RUN")
		return exitUsage
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(e.stderr, "novelist write: --format must be text or json, not %q\n", *format)
		return exitUsage
	}
	svc, code := e.service()
	if svc == nil {
		return code
	}
	report, err := svc.Write(ctx, positional[0], positional[1], *scenes)
	if err != nil {
		return e.fail(err)
	}
	if *format == "json" {
		writeJSON(e.stdout, report)
	} else {
		writeWrite(e.stdout, report)
	}
	if report.Failed() {
		return exitFindings
	}
	return exitOK
}

func (e env) checkDraft(args []string) int {
	fs := e.flagSet("check-draft")
	prosePath := fs.String("prose", "prose.md", "path to the prose markdown file")
	invPath := fs.String("inventions", "inventions.json", "path to the inventions JSON file")
	target := fs.Int("target", 0, "target word count")
	tolerance := fs.Int("tolerance", 0, "word count tolerance")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(positional) != 0 {
		fmt.Fprintln(e.stderr, "novelist check-draft: takes no positional arguments")
		return exitUsage
	}
	prose, err := e.readFile(*prosePath)
	if err != nil {
		fmt.Fprintf(e.stderr, "novelist check-draft: %v\n", err)
		return exitFindings
	}
	inv, err := e.readFile(*invPath)
	if err != nil {
		fmt.Fprintf(e.stderr, "novelist check-draft: %v\n", err)
		return exitFindings
	}
	res := service.CheckDraft(string(prose), string(inv), *target, *tolerance)
	fmt.Fprint(e.stdout, res.Text())
	if !res.OK() {
		return exitFindings
	}
	return exitOK
}

func (e env) check(ctx context.Context, args []string) int {
	fs := e.flagSet("check")
	checkers := fs.String("checkers", "", "checkers to run, comma-separated (default: all the run has)")
	scenes := fs.String("scenes", "", "the run's scenes to check (default all written)")
	rolesPath := fs.String("roles", "", "a file of checker roles to add to the run first")
	format := fs.String("format", "text", "output format: text or json")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(positional) != 2 {
		fmt.Fprintln(e.stderr, "novelist check: want BOOK RUN")
		return exitUsage
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(e.stderr, "novelist check: --format must be text or json, not %q\n", *format)
		return exitUsage
	}
	var roles []byte
	if *rolesPath != "" {
		if roles, err = e.readFile(*rolesPath); err != nil {
			fmt.Fprintln(e.stderr, "novelist check:", err)
			return exitRead
		}
	}
	var names []string
	for _, n := range strings.Split(*checkers, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	svc, code := e.service()
	if svc == nil {
		return code
	}
	report, err := svc.Check(ctx, positional[0], positional[1], names, *scenes, roles)
	if err != nil {
		return e.fail(err)
	}
	if *format == "json" {
		writeJSON(e.stdout, report)
	} else {
		writeCheck(e.stdout, report)
	}
	if report.Failed() {
		return exitFindings
	}
	return exitOK
}

func writeCheck(w io.Writer, r service.CheckReport) {
	fmt.Fprintf(w, "%s run %s: checked with %s\n", r.Book, r.Run, strings.Join(r.Checkers, ", "))
	for _, res := range r.Results {
		if res.Status == service.Failed {
			fmt.Fprintf(w, "  %-8s %-11s failed: %s\n", res.Scene, res.Checker, res.Error)
			continue
		}
		fmt.Fprintf(w, "  %-8s %-11s %d errors, %d warnings, %d notes", res.Scene, res.Checker, res.Errors, res.Warnings, res.Notes)
		if res.Dropped > 0 {
			fmt.Fprintf(w, ", %d dropped", res.Dropped)
		}
		fmt.Fprintln(w)
	}
	if len(r.Unwritten) > 0 {
		fmt.Fprintf(w, "not written yet, so not checked: %s\n", strings.Join(r.Unwritten, ", "))
	}
	fmt.Fprintf(w, "checker cost this time: %s\n", money(r.CostUSD))
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			*s = append(*s, part)
		}
	}
	return nil
}

func (e env) council(ctx context.Context, args []string) int {
	fs := e.flagSet("council")
	cfgPath := fs.String("config", "", "council YAML configuration file")
	scene := fs.String("scene", "", "scene ID to review (overrides config)")
	var runs, pages, files stringList
	fs.Var(&runs, "runs", "run IDs to compare, comma-separated or repeated (overrides config)")
	fs.Var(&pages, "pages", "canon page IDs to include in the brief, comma-separated or repeated")
	fs.Var(&files, "files", "markdown/text files to include in the brief, comma-separated or repeated")
	topic := fs.String("topic", "", "topic or question for the council (overrides config)")
	rounds := fs.Int("rounds", 0, "number of member rounds before shepherd (1..3, overrides config)")
	format := fs.String("format", "markdown", "output format: markdown or json")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(positional) != 1 || *cfgPath == "" {
		fmt.Fprintln(e.stderr, "novelist council: want BOOK --config FILE")
		return exitUsage
	}
	if *format != "markdown" && *format != "json" {
		fmt.Fprintf(e.stderr, "novelist council: --format must be markdown or json, not %q\n", *format)
		return exitUsage
	}
	data, err := e.readFile(*cfgPath)
	if err != nil {
		fmt.Fprintf(e.stderr, "novelist council: %v\n", err)
		return exitRead
	}
	cfg, err := service.ParseCouncilConfig(data)
	if err != nil {
		fmt.Fprintf(e.stderr, "novelist council: %v\n", err)
		return exitUsage
	}
	if *scene != "" {
		cfg.Scene = *scene
	}
	if len(runs) > 0 {
		cfg.Runs = runs
	}
	if len(pages) > 0 {
		cfg.Pages = pages
	}
	if len(files) > 0 {
		cfg.Files = files
	}
	if *topic != "" {
		cfg.Topic = *topic
	}
	if *rounds != 0 {
		if *rounds < 1 || *rounds > 3 {
			fmt.Fprintf(e.stderr, "novelist council: --rounds must be between 1 and 3, not %d\n", *rounds)
			return exitUsage
		}
		cfg.Rounds = *rounds
	}
	svc, code := e.service()
	if svc == nil {
		return code
	}
	res, err := svc.Council(ctx, positional[0], cfg)
	if err != nil {
		return e.fail(err)
	}
	if *format == "json" {
		writeJSON(e.stdout, res)
	} else {
		fmt.Fprint(e.stdout, res.Transcript)
		fmt.Fprintf(e.stderr, "written to %s\n", res.Path)
	}
	return exitOK
}

func (e env) report(ctx context.Context, args []string) int {
	fs := e.flagSet("report")
	var against stringList
	fs.Var(&against, "against", "another run of the same book to compare with (may be repeated)")
	format := fs.String("format", "markdown", "output format: markdown or json")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(positional) != 2 {
		fmt.Fprintln(e.stderr, "novelist report: want BOOK RUN")
		return exitUsage
	}
	if *format != "markdown" && *format != "json" {
		fmt.Fprintf(e.stderr, "novelist report: --format must be markdown or json, not %q\n", *format)
		return exitUsage
	}
	svc, code := e.service()
	if svc == nil {
		return code
	}
	res, err := svc.Report(ctx, positional[0], positional[1], against...)
	if err != nil {
		return e.fail(err)
	}
	if *format == "json" {
		writeJSON(e.stdout, res)
	} else {
		fmt.Fprint(e.stdout, res.Markdown)
		fmt.Fprintf(e.stderr, "written to %s\n", res.Path)
	}
	return exitOK
}

func (e env) notes(ctx context.Context, args []string) int {
	fs := e.flagSet("notes")
	open := fs.Bool("open", false, "list only notes not yet closed")
	on := fs.String("on", "", "list only notes on this scene or canon page")
	run := fs.String("run", "", "list only notes on this run's prose; with close, the run that answers the note")
	said := fs.String("said", "", "with close: what was done about the note")
	commit := fs.String("commit", "", "with close: the canon commit that answers the note")
	format := fs.String("format", "text", "output format: text or json")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(e.stderr, "novelist notes: --format must be text or json, not %q\n", *format)
		return exitUsage
	}
	if len(positional) != 1 && len(positional) != 3 {
		fmt.Fprintln(e.stderr, "novelist notes: want BOOK, or BOOK take NOTE, or BOOK close NOTE --said TEXT")
		return exitUsage
	}
	svc, code := e.service()
	if svc == nil {
		return code
	}
	book := positional[0]
	if len(positional) == 1 {
		notes, err := svc.Notes(book, service.NoteFilter{Open: *open, On: *on, Run: *run})
		if err != nil {
			return e.fail(err)
		}
		if *format == "json" {
			writeJSON(e.stdout, notes)
			return exitOK
		}
		if len(notes) == 0 {
			fmt.Fprintln(e.stdout, "no notes")
		}
		for _, n := range notes {
			fmt.Fprintf(e.stdout, "%s  %s  %s on %s, by %s\n    %s\n", n.ID, n.Status, n.Kind, n.About(), n.By, n.Text)
			if n.TakenBy != "" && n.Status == service.NoteTaken {
				fmt.Fprintf(e.stdout, "    taken by %s\n", n.TakenBy)
			}
			if n.Closed != nil {
				fmt.Fprintf(e.stdout, "    closed by %s: %s\n", n.Closed.By, n.Closed.Said)
			}
		}
		return exitOK
	}
	var n service.Note
	switch positional[1] {
	case "take":
		n, err = svc.TakeNote(ctx, book, positional[2])
	case "close":
		n, err = svc.CloseNote(ctx, book, positional[2], service.NoteAnswer{Said: *said, Commit: *commit, Run: *run})
	default:
		fmt.Fprintf(e.stderr, "novelist notes: %q is not take or close\n", positional[1])
		return exitUsage
	}
	if err != nil {
		return e.fail(err)
	}
	if *format == "json" {
		writeJSON(e.stdout, n)
	} else {
		fmt.Fprintf(e.stdout, "note %s is %s\n", n.ID, n.Status)
	}
	return exitOK
}

func (e env) stop(ctx context.Context, args []string) int {
	fs := e.flagSet("stop")
	format := fs.String("format", "text", "output format: text or json")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(positional) != 2 {
		fmt.Fprintln(e.stderr, "novelist stop: want BOOK RUN")
		return exitUsage
	}
	svc, code := e.service()
	if svc == nil {
		return code
	}
	res, err := svc.Stop(ctx, positional[0], positional[1])
	if err != nil {
		return e.fail(err)
	}
	switch {
	case *format == "json":
		writeJSON(e.stdout, res)
	case res.Already:
		fmt.Fprintf(e.stdout, "run %s was already asked to stop, by %s at %s\n", res.Run, res.Stop.By, res.Stop.At)
	default:
		fmt.Fprintf(e.stdout, "asked run %s to stop: work on it stops before its next model call, and the next write or check resumes it\n", res.Run)
	}
	return exitOK
}

func money(c *float64) string {
	if c == nil {
		return "cost unknown"
	}
	return fmt.Sprintf("$%.4f", *c)
}

func writeWrite(w io.Writer, r service.WriteReport) {
	fmt.Fprintf(w, "%s run %s\n", r.Book, r.Run)
	for _, s := range r.Scenes {
		switch s.Status {
		case service.Skipped:
			fmt.Fprintf(w, "  %-8s already written\n", s.Scene)
		case service.Wrote:
			fmt.Fprintf(w, "  %-8s written   %5d words  %2d inventions", s.Scene, s.Words, s.Inventions)
			if s.Unanchored > 0 {
				fmt.Fprintf(w, " (%d unanchored)", s.Unanchored)
			}
			fmt.Fprintf(w, "  %d attempt(s), %d in / %d out tokens, %s\n", s.Attempts, s.Input, s.Output, money(s.CostUSD))
		default:
			fmt.Fprintf(w, "  %-8s failed    %s\n", s.Scene, s.Error)
		}
	}
	if r.Stopped != "" {
		fmt.Fprintf(w, "stopped: %s\n", r.Stopped)
	}
	fmt.Fprintf(w, "writer cost this time: %s\n", money(r.CostUSD))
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
