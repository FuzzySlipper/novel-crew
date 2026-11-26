package check

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"novel-crew/internal/canon"
	"novel-crew/internal/model"
)

func scene(prose string) Scene {
	return Scene{
		ID: "s01", Prose: prose, Packet: "# s01: Test\n\nBeats.",
		Spec:  &canon.Scene{Page: &canon.Page{ID: "s01"}, Register: "workhorse", Length: &canon.Length{Words: 10, Tolerance: 2}},
		Style: &canon.Style{Page: &canon.Page{ID: "style"}, Budgets: map[string]map[string]float64{"workhorse": {"hedge": 0, "triplet": 100, "dialogue_beat": 0.5, "figure": 0}}},
	}
}

func TestLength(t *testing.T) {
	if f := Length(scene(strings.Repeat("word ", 10))); f != nil {
		t.Errorf("in range: %v", f)
	}
	short := Length(scene("one two three"))
	if len(short) != 1 || short[0].ID != "length-1" || short[0].Page != "s01" || !strings.Contains(short[0].Detail, "3 words, 5 short") {
		t.Errorf("short: %+v", short)
	}
	if long := Length(scene(strings.Repeat("word ", 13))); len(long) != 1 || !strings.Contains(long[0].Detail, "1 over") {
		t.Errorf("long: %+v", long)
	}
	s := scene("x")
	s.Spec.Length = nil
	if Length(s) != nil {
		t.Error("no target, no finding")
	}
}

func TestCodeMarks(t *testing.T) {
	prose := `She took the rope, the lamp, and the knife. He had his hat, a coat and her map.

It was something like rain. It was the kind of quiet that waits.

"Come in," Tobin said.

"Shut the door." He crossed to the stove and lifted the lid of the pot.

“Eat,” he said, and sat down heavily on the stool by the fire.`
	marks, dialogue := CodeMarks(prose)
	if dialogue != 3 {
		t.Errorf("dialogue paragraphs = %d", dialogue)
	}
	var got []string
	for _, m := range marks {
		got = append(got, m.Tic+": "+m.Passage)
		if !strings.Contains(prose, m.Passage) {
			t.Errorf("mark is not verbatim: %q", m.Passage)
		}
	}
	want := []string{
		"triplet: She took the rope, the lamp, and the knife.",
		"hedge: It was something like rain.",
		"hedge: It was the kind of quiet that waits.",
		"dialogue_beat: He crossed to the stove and lifted the lid of the pot",
		"dialogue_beat: he said, and sat down heavily on the stool by the fire",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("marks:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestPolishBudgets(t *testing.T) {
	prose := strings.Repeat("word ", 1000)
	marks := []Mark{{Tic: "hedge", Passage: "word"}, {Tic: "triplet", Passage: "word"}, {Tic: "dialogue_beat", Passage: "word"}, {Tic: "dialogue_beat", Passage: "word word"}}
	st, findings := Polish(scene(prose), marks, 3, false)
	if st.Rates["hedge"] != 1 || st.Rates["dialogue_beat"] != 0.67 || st.Rates["triplet"] != 1 {
		t.Errorf("rates = %v", st.Rates)
	}
	if _, ok := st.Rates["figure"]; ok {
		t.Error("figures were not marked, so have no rate")
	}
	if !reflect.DeepEqual(st.Over, []string{"dialogue_beat", "hedge"}) || len(findings) != 3 {
		t.Errorf("over = %v, findings = %+v", st.Over, findings)
	}
	if findings[0].Page != "style" || !strings.Contains(findings[0].Rule, "workhorse register") {
		t.Errorf("finding = %+v", findings[0])
	}
	st, _ = Polish(scene(prose), nil, 0, true)
	if st.Counts["figure"] != 0 || st.Rates["dialogue_beat"] != 0 || !st.ModelMarks {
		t.Errorf("model tics present at zero: %+v", st)
	}
}

func TestModelFindings(t *testing.T) {
	s := scene(`"Now." Sela stepped back to let her through.`)
	answers := []string{
		"Sure: <findings>[]</findings>",
		`<findings>[{"severity": "error", "passage": "\"Now.\" Sela stepped back", "rule": "Beat 2", "detail": "d"},
		 {"severity": "warning", "passage": "not there", "rule": "Beat 3", "page": "brass-key"},
		 {"severity": "note", "passage": "", "rule": "Beat 4"}]</findings>`,
	}
	var calls []string
	r := Role{Name: "spec", Prompt: "check/spec/v1", System: "SYS", Runner: model.Func(func(_ context.Context, req model.Request) (model.Response, error) {
		calls = append(calls, req.Prompt)
		a := answers[0]
		answers = answers[1:]
		return model.Response{Text: a}, nil
	})}
	var attempts []int
	findings, err := ModelFindings(context.Background(), r, s, func(a int, _ model.Response, _ error) { attempts = append(attempts, a) })
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(attempts, []int{1, 2}) || !strings.Contains(calls[1], "there is text outside <findings>") || !strings.Contains(calls[0], "<prose>\n\"Now.\" Sela") {
		t.Errorf("attempts %v, calls %q", attempts, calls)
	}
	if len(findings) != 3 || findings[0].ID != "spec-1" || findings[0].Page != "s01" || findings[0].Dropped || findings[0].Prompt != "check/spec/v1" {
		t.Errorf("first = %+v", findings[0])
	}
	if !findings[1].Dropped || findings[1].Page != "brass-key" || findings[2].Dropped {
		t.Errorf("others = %+v", findings[1:])
	}
}

func TestModelAnswersRejected(t *testing.T) {
	for name, answer := range map[string]string{
		"bad severity":  `<findings>[{"severity": "fatal", "passage": "", "rule": "x"}]</findings>`,
		"no rule":       `<findings>[{"severity": "note", "passage": ""}]</findings>`,
		"unknown field": `<findings>[{"severity": "note", "passage": "", "rule": "x", "mood": "y"}]</findings>`,
		"not json":      `<findings>- severity: note</findings>`,
	} {
		r := Role{Name: "spec", Runner: model.Func(func(context.Context, model.Request) (model.Response, error) { return model.Response{Text: answer}, nil })}
		if _, err := ModelFindings(context.Background(), r, scene("x"), func(int, model.Response, error) {}); err == nil || !strings.Contains(err.Error(), "unusable twice") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestModelMarks(t *testing.T) {
	r := Role{Name: "polish", Runner: model.Func(func(context.Context, model.Request) (model.Response, error) {
		return model.Response{Text: `<marks>[{"tic": "figure", "passage": "The fog came in like a tide."}, {"tic": "landing", "passage": "Not in the prose."}]</marks>`}, nil
	})}
	marks, dropped, err := ModelMarks(context.Background(), r, scene("The fog came in like a tide. Then dusk."), func(int, model.Response, error) {})
	if err != nil || len(marks) != 1 || dropped != 1 || marks[0].Tic != "figure" {
		t.Errorf("marks %v, dropped %d, err %v", marks, dropped, err)
	}
	bad := Role{Name: "polish", Runner: model.Func(func(context.Context, model.Request) (model.Response, error) {
		return model.Response{Text: `<marks>[{"tic": "triplet", "passage": "x"}]</marks>`}, nil
	})}
	if _, _, err := ModelMarks(context.Background(), bad, scene("x"), func(int, model.Response, error) {}); err == nil {
		t.Error("code-counted tics are not the model's to mark")
	}
}

func TestMerge(t *testing.T) {
	old := []Finding{{ID: "spec-1", Checker: "spec", Severity: "error", Rule: "old"}, {ID: "length-1", Checker: "length", Severity: "warning", Rule: "len"}}
	data, _ := Merge(nil, []string{"spec", "length"}, old)
	fresh := []Finding{{ID: "spec-1", Checker: "spec", Severity: "note", Rule: "new"}, {ID: "spec-2", Checker: "spec", Severity: "note", Rule: "new2"}}
	merged, err := Merge(data, []string{"spec"}, fresh)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := ParseFindings(merged)
	var got []string
	for _, f := range all {
		got = append(got, f.ID+" "+f.Rule)
	}
	if want := []string{"length-1 len", "spec-1 new", "spec-2 new2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("merged = %v", got)
	}
	if empty, _ := Merge(nil, nil, nil); string(empty) != "[]\n" {
		t.Errorf("empty = %q", empty)
	}
}
