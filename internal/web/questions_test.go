package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"novel-crew/internal/service"
)

func TestInterviewOnThePages(t *testing.T) {
	f := setupWith(t, fake)
	ctx := context.Background()
	r, err := f.svc.Interview(ctx, "salt")
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "r1" || r.Interview != "interview/v2" || len(r.Sections()) != 7 || r.Sections()[0] != "The idea" || !r.Questions[0].Required {
		t.Fatalf("interview = %+v", r)
	}
	get(t, f.ts, "/b/salt", 200, "Start with the interview", "/b/salt/questions/r1", "Started the interview")
	get(t, f.ts, "/", 200, "questions waiting for you")
	page := get(t, f.ts, "/b/salt/questions/r1", 200, "What is the story?", "What made you want to write it?", "Save and go on to Shape")
	if strings.Contains(page, "How long should it be?") || strings.Contains(page, `name="pass-r1-1"`) || !strings.Contains(page, `name="pass-r1-2"`) {
		t.Error("the first page shows another section's question, or lets the needed question be passed")
	}

	// The first question cannot be passed.
	if resp := post(t, f.ts.URL, "/b/salt/questions/r1", "Patch", url.Values{"q": {"r1-1"}, "pass-r1-1": {"1"}}); resp.StatusCode != http.StatusNotFound {
		t.Errorf("passing a needed question: %d", resp.StatusCode)
	}
	resp := post(t, f.ts.URL, "/b/salt/questions/r1", "Patch", url.Values{
		"q": {"r1-1", "r1-2"}, "text-r1-1": {"A contractor wakes young in a village rebuilding after a war."}, "text-r1-2": {""},
		"section": {"The idea"}, "next": {"Shape"}, "go": {"next"}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/b/salt/questions/r1?saved&section=Shape" {
		t.Fatalf("answer: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	r, _ = f.svc.Round("salt", "r1")
	if a := r.Questions[0].Answer; a == nil || a.By != "Patch" || !strings.Contains(a.Text, "contractor") || r.Questions[1].Answer != nil {
		t.Errorf("after saving the idea: %+v %+v", r.Questions[0].Answer, r.Questions[1].Answer)
	}
	get(t, f.ts, "/b/salt/questions/r1?saved&section=Shape", 200, "Saved.", "How long should it be?", `type="radio" name="choice-r1-3" value="A novella"`)
	get(t, f.ts, "/b/salt", 200, "Go on with the interview")

	// A choice must be one of the options, and only one.
	for _, form := range []url.Values{
		{"q": {"r1-3"}, "choice-r1-3": {"An epic"}},
		{"q": {"r1-3"}, "choice-r1-3": {"A novella", "A novel"}},
		{"q": {"r1-99"}, "text-r1-99": {"x"}},
	} {
		if resp := post(t, f.ts.URL, "/b/salt/questions/r1", "Patch", form); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%v: status %d", form, resp.StatusCode)
		}
	}

	// Answer or pass on everything else; the round is answered.
	form := url.Values{}
	for _, q := range r.Questions[1:] {
		form.Add("q", q.ID)
		if q.Kind == service.AskText {
			form.Set("pass-"+q.ID, "1")
		} else {
			form.Set("choice-"+q.ID, q.Options[len(q.Options)-1])
		}
	}
	post(t, f.ts.URL, "/b/salt/questions/r1", "Patch", form)
	r, _ = f.svc.Round("salt", "r1")
	if r.State() != service.RoundAnswered || !r.Questions[2].Answer.Chose("You decide") || !r.Questions[1].Answer.Passed {
		t.Fatalf("state %s, %+v", r.State(), r.Questions[2].Answer)
	}
	get(t, f.ts, "/b/salt/questions/r1?saved", 200, "Every question is answered.")
	if page := get(t, f.ts, "/b/salt", 200); strings.Contains(page, "with the interview") {
		t.Error("the book page still offers the answered interview")
	}

	// An agent uses an answer; it can no longer change from the pages.
	agent := f.svc.WithActor("novel-salt.planner")
	if _, err := agent.UseAnswer(ctx, "salt", "r1-1", "Wrote the premise page.", "nonsense"); err == nil {
		t.Error("using an answer with a bad commit")
	}
	if _, err := agent.UseAnswer(ctx, "salt", "r1-1", "Wrote the premise page.", r.Canon); err != nil {
		t.Fatal(err)
	}
	get(t, f.ts, "/b/salt/questions/r1?section=The+idea", 200, "Used by novel-salt.planner:", "Wrote the premise page.", "leave a note")
	if resp := post(t, f.ts.URL, "/b/salt/questions/r1", "Patch", url.Values{"q": {"r1-1"}, "text-r1-1": {"Something else"}}); resp.StatusCode != http.StatusNotFound {
		t.Errorf("changing a used answer: %d", resp.StatusCode)
	}
	get(t, f.ts, "/b/salt/questions", 200, "Getting started", "answered")
	get(t, f.ts, "/b/salt/activity", 200, "Answered 1 question in round r1", "Used the answer to r1-1")
}

func TestQuestionsForPeople(t *testing.T) {
	f := setupWith(t, fake)
	ctx := context.Background()
	agent := f.svc.WithActor("novel-salt.planner")
	spec := service.RoundSpec{Title: "The gull", Why: "Two runs disagree.", Questions: []service.QuestionSpec{
		{Text: "Does Mara name the gull?", Kind: service.AskChoice, Options: []string{"Yes", "No"}, On: service.NoteOn{Page: "s01", Run: "20261126-1"}},
	}}
	r, err := agent.Ask(ctx, "salt", spec)
	if err != nil {
		t.Fatal(err)
	}
	if q := r.Questions[0]; q.On.Scene != "s01" || q.On.Page != "" {
		t.Errorf("a question on a scene: %+v", q.On)
	}
	get(t, f.ts, "/b/salt", 200, "Questions for you", "The gull", "Two runs disagree.")
	page := get(t, f.ts, "/b/salt/questions/r1", 200, "Does Mara name the gull?", "Save answers", "/b/salt/run/20261126-1/scene/s01")
	if strings.Contains(page, "Save and go on") {
		t.Error("a round without sections offers to go on")
	}
	for _, bad := range []service.RoundSpec{
		{Questions: []service.QuestionSpec{{Text: "a"}, {Text: "b"}}}, // several and no title
		{Title: "x"}, // no questions
		{Questions: []service.QuestionSpec{{Text: "a", Kind: "essay"}}},          // kind
		{Questions: []service.QuestionSpec{{Text: "a", Options: []string{"b"}}}}, // options on text
		{Questions: []service.QuestionSpec{{Text: "a", On: service.NoteOn{Run: "nope"}}}},
	} {
		if _, err := agent.Ask(ctx, "salt", bad); err == nil {
			t.Errorf("%+v was asked", bad)
		}
	}

	// wait returns when the round is answered, or when its context ends.
	short, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	if _, err := f.svc.WaitAnswered(short, "salt", "r1", 5*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("wait on a waiting round: %v", err)
	}
	done := make(chan error)
	go func() {
		_, err := f.svc.WaitAnswered(ctx, "salt", "r1", 5*time.Millisecond)
		done <- err
	}()
	post(t, f.ts.URL, "/b/salt/questions/r1", "Patch", url.Values{"q": {"r1-1"}, "choice-r1-1": {"No"}, "text-r1-1": {"Not until s04."}})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("wait did not see the answer")
	}
	// Saving the same answer again keeps who gave it and when.
	before, _ := f.svc.Round("salt", "r1")
	post(t, f.ts.URL, "/b/salt/questions/r1", "Someone", url.Values{"q": {"r1-1"}, "choice-r1-1": {"No"}, "text-r1-1": {"Not until s04."}})
	after, _ := f.svc.Round("salt", "r1")
	if after.Questions[0].Answer.By != before.Questions[0].Answer.By || before.Questions[0].Answer.By != "Patch" {
		t.Errorf("answer by %s, then %s", before.Questions[0].Answer.By, after.Questions[0].Answer.By)
	}
}

func TestInterviewOptions(t *testing.T) {
	f := setupWith(t, fake)
	r, err := f.svc.Interview(context.Background(), "salt")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range r.Questions {
		for _, o := range q.Options {
			// An option starting lower case was split from the one before.
			if o[0] >= 'a' && o[0] <= 'z' {
				t.Errorf("%s has option %q", q.ID, o)
			}
		}
	}
}

func TestInvolvement(t *testing.T) {
	f := setupWith(t, fake)
	ctx := context.Background()
	inv, err := f.svc.Involvement("salt")
	if err != nil || inv.Set || inv.Name != service.Milestones {
		t.Fatalf("default involvement = %+v, %v", inv, err)
	}
	get(t, f.ts, "/b/salt", 200, "How involved you want to be: <strong>Check in at milestones</strong>", "the default until someone chooses", `value="together"`)

	// The pages set it, and the feed says so.
	resp := post(t, f.ts.URL, "/b/salt/involvement", "Patch", url.Values{"level": {"together"}, "back": {"/b/salt/questions"}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/b/salt/questions" {
		t.Fatalf("set: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	get(t, f.ts, "/b/salt/questions", 200, "<strong>Write it together</strong>", "Set by Patch")
	get(t, f.ts, "/b/salt/activity", 200, "Set how involved to be: Write it together")
	if resp := post(t, f.ts.URL, "/b/salt/involvement", "Patch", url.Values{"level": {"sometimes"}}); resp.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown level: %d", resp.StatusCode)
	}

	// The interview's answer sets it too.
	r, err := f.svc.Interview(ctx, "salt")
	if err != nil {
		t.Fatal(err)
	}
	last := r.Questions[len(r.Questions)-1]
	if last.Sets != "involvement" {
		t.Fatalf("the interview's last question = %+v", last)
	}
	if _, err := f.svc.WithActor("Patch").Answer(ctx, "salt", r.ID, map[string]service.Answer{last.ID: {Choice: []string{"Set it and let it go"}}}); err != nil {
		t.Fatal(err)
	}
	if inv, _ := f.svc.Involvement("salt"); inv.Name != service.HandsOff || inv.By != "Patch" {
		t.Errorf("after the interview: %+v", inv)
	}
	// A question that sets involvement must offer only levels.
	bad := service.RoundSpec{Questions: []service.QuestionSpec{{Text: "x", Kind: service.AskChoice, Options: []string{"Lots", "Little"}, Sets: "involvement"}}}
	if _, err := f.svc.Ask(ctx, "salt", bad); err == nil {
		t.Error("asked a question setting involvement to something else")
	}
	// The first interview's answers still name levels.
	for opt, want := range map[string]string{"Only the big things": service.HandsOff, "Now and then": service.Milestones, "Often": service.Together} {
		if l, ok := service.LevelOf(opt); !ok || l.Name != want {
			t.Errorf("%q = %v %v", opt, l.Name, ok)
		}
	}
}

func TestQuestionsWithoutASectionFollowTheOneBefore(t *testing.T) {
	f := setupWith(t, fake)
	spec := service.RoundSpec{Title: "Cast", Questions: []service.QuestionSpec{
		{Section: "People", Text: "Is this the right cast?"}, {Text: "Who works magic?"},
		{Section: "Places", Text: "Anything to add?"}, {Text: "Anything for his past?"},
	}}
	if _, err := f.svc.Ask(context.Background(), "salt", spec); err != nil {
		t.Fatal(err)
	}
	get(t, f.ts, "/b/salt/questions/r1?section=People", 200, "Is this the right cast?", "Who works magic?")
	get(t, f.ts, "/b/salt/questions/r1?section=Places", 200, "Anything to add?", "Anything for his past?")
}
