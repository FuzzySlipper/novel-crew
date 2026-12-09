package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"novel-crew/internal/service"
	"novel-crew/prompts"
)

// exitWaiting is wait's status when its timeout passes before the round is
// answered.
const exitWaiting = 4

func (e env) questions(ctx context.Context, args []string) int {
	fs := e.flagSet("questions")
	waiting := fs.Bool("waiting", false, "list only rounds with questions not yet answered")
	answered := fs.Bool("answered", false, "list only rounds answered and not yet all used")
	round := fs.String("round", "", "list only this round")
	file := fs.String("file", "", "with ask: a YAML file with the round (title, why, questions)")
	text := fs.String("text", "", "with ask: one question's words")
	help := fs.String("help-text", "", "with ask --text: a line explaining the question")
	choices := fs.String("choices", "", "with ask --text: options, comma-separated (makes it a choice)")
	many := fs.Bool("many", false, "with ask --choices: any number of the options may be picked")
	on := fs.String("on", "", "with ask --text: the scene or canon page the question is about")
	run := fs.String("run", "", "with ask --text: the run the question is about")
	timeout := fs.Duration("timeout", 0, "with wait: give up after this long (default: never)")
	said := fs.String("said", "", "with use: what came of the answer")
	commit := fs.String("commit", "", "with use: the canon commit that used the answer")
	format := fs.String("format", "text", "output format: text or json")
	positional, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(e.stderr, "novelist questions: --format must be text or json, not %q\n", *format)
		return exitUsage
	}
	if len(positional) == 0 {
		fmt.Fprintln(e.stderr, "novelist questions: want BOOK, or BOOK ask|wait|use|interview …")
		return exitUsage
	}
	svc, code := e.service()
	if svc == nil {
		return code
	}
	book := positional[0]
	if len(positional) == 1 {
		if *waiting && *answered {
			fmt.Fprintln(e.stderr, "novelist questions: --waiting or --answered, not both")
			return exitUsage
		}
		f := service.RoundFilter{}
		if *waiting {
			f.State = service.RoundWaiting
		} else if *answered {
			f.State = service.RoundAnswered
		}
		rounds, err := svc.Rounds(book, f)
		if err != nil {
			return e.fail(err)
		}
		if *round != "" {
			kept := []service.Round{}
			for _, r := range rounds {
				if r.ID == *round {
					kept = append(kept, r)
				}
			}
			rounds = kept
		}
		if *format == "json" {
			writeJSON(e.stdout, rounds)
			return exitOK
		}
		if inv, err := svc.Involvement(book); err == nil {
			printInvolvement(e.stdout, inv)
			fmt.Fprintln(e.stdout)
		}
		if len(rounds) == 0 {
			fmt.Fprintln(e.stdout, "no questions")
		}
		for _, r := range rounds {
			printRound(e.stdout, r)
		}
		return exitOK
	}
	if positional[1] == "involvement" && len(positional) <= 3 {
		var inv service.Involvement
		if len(positional) == 3 {
			inv, err = svc.SetInvolvement(ctx, book, positional[2])
		} else {
			inv, err = svc.Involvement(book)
		}
		if err != nil {
			return e.fail(err)
		}
		if *format == "json" {
			writeJSON(e.stdout, inv)
		} else {
			printInvolvement(e.stdout, inv)
		}
		return exitOK
	}
	var r service.Round
	switch verb := positional[1]; {
	case verb == "ask" && len(positional) == 2:
		var spec service.RoundSpec
		switch {
		case (*file == "") == (*text == ""):
			fmt.Fprintln(e.stderr, "novelist questions: ask takes --file FILE or --text TEXT")
			return exitUsage
		case *file != "":
			data, err := e.readFile(*file)
			if err != nil {
				fmt.Fprintln(e.stderr, "novelist:", err)
				return exitRead
			}
			if spec, err = service.ParseRoundSpec(data); err != nil {
				return e.fail(err)
			}
		default:
			spec = oneQuestion(*text, *help, *choices, *many, *on, *run)
		}
		r, err = svc.Ask(ctx, book, spec)
	case verb == "interview" && len(positional) == 2:
		r, err = svc.Interview(ctx, book)
	case verb == "use" && len(positional) == 3:
		r, err = svc.UseAnswer(ctx, book, positional[2], *said, *commit)
	case verb == "wait" && len(positional) == 3:
		wctx := ctx
		if *timeout > 0 {
			var cancel context.CancelFunc
			wctx, cancel = context.WithTimeout(ctx, *timeout)
			defer cancel()
		}
		r, err = svc.WaitAnswered(wctx, book, positional[2], 2*time.Second)
		if errors.Is(err, context.DeadlineExceeded) {
			if *format == "json" {
				writeJSON(e.stdout, r)
			} else {
				fmt.Fprintf(e.stdout, "round %s is still waiting: %d of %d questions not answered\n", r.ID, r.Waiting(), len(r.Questions))
			}
			return exitWaiting
		}
	default:
		fmt.Fprintln(e.stderr, "novelist questions: want BOOK ask, BOOK interview, BOOK wait ROUND, BOOK use QUESTION or BOOK involvement [LEVEL]")
		return exitUsage
	}
	if err != nil {
		return e.fail(err)
	}
	if *format == "json" {
		writeJSON(e.stdout, r)
		return exitOK
	}
	printRound(e.stdout, r)
	return exitOK
}

func oneQuestion(text, help, choices string, many bool, on, run string) service.RoundSpec {
	spec := service.RoundSpec{}
	q := service.QuestionSpec{Text: text, Help: help, Kind: service.AskText, On: service.NoteOn{Run: run}}
	if choices != "" {
		q.Options = strings.Split(choices, ",")
		q.Kind = service.AskChoice
		if many {
			q.Kind = service.AskChoices
		}
	}
	q.On.Page = on
	spec.Questions = append(spec.Questions, q)
	return spec
}

func printRound(w io.Writer, r service.Round) {
	fmt.Fprintf(w, "%s  %s  %s, asked by %s\n", r.ID, r.State(), r.Title, r.By)
	section := ""
	for _, q := range r.Questions {
		if q.Section != section {
			section = q.Section
			fmt.Fprintf(w, "  %s\n", section)
		}
		fmt.Fprintf(w, "    %s  %s", q.ID, q.Text)
		if len(q.Options) > 0 {
			fmt.Fprintf(w, " [%s]", strings.Join(q.Options, " | "))
		}
		fmt.Fprintln(w)
		switch {
		case q.Answer == nil:
			fmt.Fprintln(w, "        not answered yet")
		default:
			fmt.Fprintf(w, "        %s: %s\n", q.Answer.By, q.Answer.Words())
		}
		if q.Used != nil {
			fmt.Fprintf(w, "        used by %s: %s\n", q.Used.By, q.Used.Said)
		}
	}
}

// printInvolvement says how involved the people on a book want to be, and
// what that asks of an agent: every agent that lists questions reads it.
func printInvolvement(w io.Writer, inv service.Involvement) {
	who := "the default; nobody has set it"
	if inv.Set {
		who = "set by " + inv.By
	}
	fmt.Fprintf(w, "involvement  %s: %s (%s)\n", inv.Name, inv.Label, who)
	fmt.Fprintf(w, "  for agents: %s\n", inv.Guidance)
}

// guide prints the guide for an agent session's role.
func (e env) guide(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(e.stderr, "novelist guide: want ROLE (planner)")
		return exitUsage
	}
	name, ok := prompts.Guides[args[0]]
	if !ok {
		fmt.Fprintf(e.stderr, "novelist guide: no guide for %q; there is one for planner\n", args[0])
		return exitUsage
	}
	text, _, err := prompts.Get(name)
	if err != nil {
		return e.fail(err)
	}
	fmt.Fprint(e.stdout, text)
	return exitOK
}
