package model

import (
	"bytes"
	"context"
	"os"
	"slices"
	"testing"
)

// lineExec hands a fixture's lines to the command one by one, as a
// streaming process would, then returns the whole output.
func lineExec(t *testing.T, file string, got *Cmd) Exec {
	t.Helper()
	data, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	return func(_ context.Context, c Cmd) ([]byte, error) {
		*got = c
		if c.Lines != nil {
			for _, l := range bytes.Split(data, []byte("\n")) {
				if l = bytes.TrimSpace(l); len(l) > 0 {
					c.Lines(l)
				}
			}
		}
		return data, nil
	}
}

func TestPartialAnswers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		runner func(Exec) Runner
		file   string
		final  string
		flag   string
	}{
		{"claude", func(e Exec) Runner { return Claude{Exec: e} }, "claude-stream.jsonl", "<prose>Hi.</prose><inventions>[]</inventions>", "stream-json"},
		{"agy", func(e Exec) Runner { return Agy{Exec: e} }, "agy.jsonl", "<prose>Hi.</prose><inventions>[]</inventions>\n", "stream-json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cmd Cmd
			var seen []string
			resp, err := tc.runner(lineExec(t, tc.file, &cmd)).Run(context.Background(), Request{System: "S", Prompt: "P", Partial: func(s string) { seen = append(seen, s) }})
			if err != nil {
				t.Fatal(err)
			}
			if resp.Text != tc.final || len(seen) < 2 || seen[len(seen)-1] != tc.final || len(seen[0]) >= len(tc.final) {
				t.Errorf("text %q, partials %q", resp.Text, seen)
			}
			if !slices.Contains(cmd.Args, tc.flag) || cmd.Lines == nil {
				t.Errorf("args %q", cmd.Args)
			}
		})
	}
	// Without Partial, claude asks for plain JSON as before.
	var cmd Cmd
	if _, err := (Claude{Exec: fakeExec(t, "claude.json", &cmd)}).Run(context.Background(), Request{}); err != nil || slices.Contains(cmd.Args, "stream-json") || cmd.Lines != nil {
		t.Errorf("args %q, %v", cmd.Args, err)
	}
}

func TestSystemExecStreamsLines(t *testing.T) {
	var lines []string
	out, err := SystemExec(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "printf 'one\\n\\ntwo\\nthree'"}, Lines: func(l []byte) { lines = append(lines, string(l)) }})
	if err != nil || string(out) != "one\n\ntwo\nthree" || !slices.Equal(lines, []string{"one", "two", "three"}) {
		t.Errorf("out %q, lines %q, %v", out, lines, err)
	}
}
