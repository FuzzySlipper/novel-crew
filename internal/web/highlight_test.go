package web

import (
	"strings"
	"testing"
)

func TestLocate(t *testing.T) {
	prose := "\"Now.\" Sela stepped\n  back to let her through. <b>"
	for passage, want := range map[string]string{
		`"Now." Sela stepped back`:  `Now." Sela stepped` + "\n  back", // end quote marks are trimmed, as anchoring does
		`Sela stepped back to let"`: "Sela stepped\n  back to let",
		`<b>`:                       "<b>",
	} {
		a, b, ok := Locate(prose, passage)
		if !ok || prose[a:b] != want {
			t.Errorf("Locate(%q) = %q, %v", passage, prose[a:b], ok)
		}
	}
	if _, _, ok := Locate(prose, "not there"); ok {
		t.Error("found a passage that is not there")
	}
	if _, _, ok := Locate(prose, `""`); ok {
		t.Error("an empty passage has no place")
	}
}

func TestHighlight(t *testing.T) {
	prose := "One two <three> four five."
	got := string(Highlight(prose, []Span{
		{Start: 4, End: 15, Class: "finding", Label: "spec-1", Target: "spec-1"},
		{Start: 8, End: 20, Class: "invention", Label: "inv-1", Target: "inv-1"},
	}))
	want := `One <mark class="finding" title="spec-1" data-targets="spec-1">two </mark>` +
		`<mark class="finding invention" title="spec-1` + "\n" + `inv-1" data-targets="spec-1 inv-1">&lt;three&gt;</mark>` +
		`<mark class="invention" title="inv-1" data-targets="inv-1"> four</mark> five.`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(string(Highlight("<x>", nil)), "&lt;x&gt;") {
		t.Error("plain prose must be escaped")
	}
}
