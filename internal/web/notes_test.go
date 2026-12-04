package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"novel-crew/internal/service"
)

func TestNotesFromThePages(t *testing.T) {
	f := setupWith(t, fake)
	resp := post(t, f.ts.URL, "/b/salt/notes", "Patch", url.Values{
		"kind": {"wrong"}, "text": {"Mara would know the gull."}, "run": {"20261126-1"}, "scene": {"s01"},
		"passage": {"a gull  called Wim"}, "back": {"/b/salt/run/20261126-1/scene/s01"}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/b/salt/run/20261126-1/scene/s01#n-20261126-1" {
		t.Fatalf("note: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	notes, err := f.svc.Notes("salt", service.NoteFilter{})
	if err != nil || len(notes) != 1 {
		t.Fatalf("notes = %+v, %v", notes, err)
	}
	n := notes[0]
	if n.By != "Patch" || n.Status != "open" || n.Canon == "" || n.On.Passage != "a gull  called Wim" {
		t.Errorf("note = %+v", n)
	}
	// It is highlighted in the prose, listed on the scene and book pages,
	// and in the feed.
	get(t, f.ts, "/b/salt/run/20261126-1/scene/s01", 200, `note" title=`, "Mara would know the gull.", "Waiting for an agent.")
	get(t, f.ts, "/b/salt/scene/s01", 200, "Mara would know the gull.")
	get(t, f.ts, "/b/salt", 200, "Open notes", "Mara would know the gull.", "Left a note (wrong) on")
	get(t, f.ts, "/b/salt/character/mara", 200, "Leave a note for the agents")

	// A note needs a kind, words and something to be on.
	for _, form := range []url.Values{
		{"kind": {"rude"}, "text": {"x"}, "scene": {"s01"}},
		{"kind": {"idea"}, "text": {"  "}, "scene": {"s01"}},
		{"kind": {"idea"}, "text": {"x"}},
	} {
		if resp := post(t, f.ts.URL, "/b/salt/notes", "", form); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%v: status %d", form, resp.StatusCode)
		}
	}

	// An agent takes it and answers it; the page shows each step.
	agent := f.svc.WithActor("novel-salt.planner")
	if _, err := agent.TakeNote(context.Background(), "salt", n.ID); err != nil {
		t.Fatal(err)
	}
	get(t, f.ts, "/b/salt/scene/s01", 200, "novel-salt.planner is working on it.")
	if _, err := agent.CloseNote(context.Background(), "salt", n.ID, service.NoteAnswer{Said: "Mara's page now names the gull.", Commit: "nonsense"}); err == nil || !strings.Contains(err.Error(), "not a commit") {
		t.Errorf("closing with a bad commit: %v", err)
	}
	if _, err := agent.CloseNote(context.Background(), "salt", n.ID, service.NoteAnswer{Said: "Mara's page now names the gull.", Commit: n.Canon}); err != nil {
		t.Fatal(err)
	}
	get(t, f.ts, "/b/salt/scene/s01", 200, "Answered by novel-salt.planner:", "Mara&#39;s page now names the gull.")
	page := get(t, f.ts, "/b/salt", 200, "Closed note n-20261126-1")
	if strings.Contains(page, `class="note-item`) {
		t.Error("the book page lists a closed note as open")
	}
}
