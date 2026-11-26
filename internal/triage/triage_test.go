package triage

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"novel-crew/internal/writer"
)

func TestCheck(t *testing.T) {
	f, err := Parse([]byte(`
inv-1: {verdict: latitude, latitude: "Dialogue wording", by: patch}
inv-2: {verdict: latitude, latitude: "the weather", by: patch}
inv-3: {verdict: canon_fix, commit: later, by: planner}
inv-4: {verdict: canon_fix, commit: earlier, by: planner}
inv-5: {verdict: canon_fix, by: planner}
inv-6: {verdict: shrug, by: patch}
inv-7: {verdict: prompt}
inv-9: {verdict: packet, by: patch}
`))
	if err != nil {
		t.Fatal(err)
	}
	var invs []writer.Invention
	for i := 1; i <= 7; i++ {
		invs = append(invs, writer.Invention{ID: "inv-" + string(rune('0'+i))})
	}
	descends := func(c string) (bool, error) {
		switch c {
		case "later":
			return true, nil
		case "earlier":
			return false, nil
		}
		return false, errors.New("unknown")
	}
	got := Check(f, invs, []string{"dialogue wording"}, descends)
	want := []string{
		`inv-2: latitude "the weather" is not a clause`,
		"inv-4: commit earlier does not come after",
		"inv-5: a canon_fix names the commit",
		`inv-6: verdict "shrug" is not`,
		"inv-7: no one is named in by",
		"inv-9: there is no such invention",
	}
	if len(got) != len(want) {
		t.Fatalf("problems:\n%s", strings.Join(got, "\n"))
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("problem %d = %q, want prefix %q", i, got[i], want[i])
		}
	}
	// Without history, commits are not checked.
	if p := Check(File{"inv-1": {Verdict: CanonFix, Commit: "x", By: "p"}}, invs, nil, nil); p != nil {
		t.Errorf("no history: %v", p)
	}
}

func TestParse(t *testing.T) {
	if f, err := Parse(nil); err != nil || len(f) != 0 {
		t.Errorf("empty: %v %v", f, err)
	}
	if _, err := Parse([]byte("inv-1: {verdict: latitude, mood: x}")); err == nil {
		t.Error("unknown fields should fail")
	}
	f, _ := Parse([]byte("inv-1: {verdict: packet, by: p, proposed_by: check/triage/v1}"))
	if !reflect.DeepEqual(f["inv-1"], Verdict{Verdict: Packet, By: "p", ProposedBy: "check/triage/v1"}) {
		t.Errorf("f = %+v", f)
	}
}
