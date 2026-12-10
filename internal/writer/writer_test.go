package writer

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"novel-crew/prompts"
)

const good = `<prose>
Mara came through the gate at noon.

Osk waved them through   the gate without looking up.
</prose>
<inventions>
- what: "The harbourmaster's name is Osk."
  kind: name
  passage: "Osk waved them through the gate"
  why: "The packet does not name the harbourmaster."
  page: harbour-gate
- what: "It is noon."
  kind: fact
  passage: "at dusk"
  why: "No time of day."
</inventions>`

func TestParse(t *testing.T) {
	out, problems := Parse(good)
	if problems != nil {
		t.Fatal(problems)
	}
	if !strings.HasPrefix(out.Prose, "Mara came") || len(out.Inventions) != 2 {
		t.Fatalf("out = %+v", out)
	}
	first := out.Inventions[0]
	if first.ID != "inv-1" || first.Kind != "name" || first.Page != "harbour-gate" || first.Unanchored {
		t.Errorf("first = %+v (whitespace in the prose should not unanchor it)", first)
	}
	if !out.Inventions[1].Unanchored || out.Unanchored() != 1 {
		t.Errorf("second should be unanchored: %+v", out.Inventions[1])
	}
	empty, problems := Parse("<prose>Text.</prose>\n<inventions>[]</inventions>\n")
	if problems != nil || len(empty.Inventions) != 0 {
		t.Errorf("empty ledger: %+v %v", empty, problems)
	}
}

func TestParseJSONLedger(t *testing.T) {
	answer := `<prose>"Now." Sela stepped back to let her through.</prose>
<inventions>[{"what": "Sela says now.", "kind": "event", "passage": "\"Now.\" Sela stepped back", "why": "No line given."}]</inventions>`
	out, problems := Parse(answer)
	if problems != nil || len(out.Inventions) != 1 || out.Inventions[0].Unanchored || out.Inventions[0].Passage != `"Now." Sela stepped back` {
		t.Errorf("out = %+v, problems %v", out, problems)
	}
}

func TestAnchoring(t *testing.T) {
	flat := normalise(`"It is written each morning from the carts as they pass. It is not a ledger." Mara said 'yes'.`)
	for passage, want := range map[string]bool{
		`"It is written each morning from the carts as they pass."`: true, // its own closing quote
		`“It is not a ledger.”`:                                     true,
		`Mara   said`:                                               true,
		`'yes'`:                                                     true,
		`The customs house is at the top of the road.`:              false,
		`""`: false,
	} {
		if got := anchored(flat, passage); got != want {
			t.Errorf("anchored(%q) = %v, want %v", passage, got, want)
		}
	}
}

func TestParseProblems(t *testing.T) {
	cases := map[string]string{
		"preamble":          "Here is the scene:\n<prose>Text.</prose><inventions>[]</inventions>",
		"code fence":        "```\n<prose>Text.</prose><inventions>[]</inventions>\n```",
		"no inventions":     "<prose>Text.</prose>",
		"two proses":        "<prose>a</prose><prose>b</prose><inventions>[]</inventions>",
		"wrong order":       "<inventions>[]</inventions><prose>Text.</prose>",
		"empty prose":       "<prose> </prose><inventions>[]</inventions>",
		"heading":           "<prose># Scene 1\n\nText.</prose><inventions>[]</inventions>",
		"empty ledger":      "<prose>Text.</prose><inventions></inventions>",
		"not yaml":          "<prose>Text.</prose><inventions>- what: [</inventions>",
		"unknown field":     "<prose>Text.</prose><inventions>- {what: a, kind: name, passage: Text, why: b, mood: c}</inventions>",
		"bad kind":          "<prose>Text.</prose><inventions>- {what: a, kind: colour, passage: Text, why: b}</inventions>",
		"missing why":       "<prose>Text.</prose><inventions>- {what: a, kind: name, passage: Text}</inventions>",
		"ledger is mapping": "<prose>Text.</prose><inventions>what: a</inventions>",
	}
	for name, answer := range cases {
		if _, problems := Parse(answer); len(problems) == 0 {
			t.Errorf("%s: want problems", name)
		}
	}
}

func TestCutTail(t *testing.T) {
	prose := "One two three.\n\nFour five.\n\nSix seven eight nine.\n"
	cases := map[int]string{
		1:  "Six seven eight nine.",                                 // at least one paragraph
		4:  "Six seven eight nine.",                                 // exactly fits
		6:  "Four five.\n\nSix seven eight nine.",                   // two fit
		99: "One two three.\n\nFour five.\n\nSix seven eight nine.", // all
	}
	for words, want := range cases {
		if got := CutTail(prose, words); got != want {
			t.Errorf("CutTail(%d) = %q, want %q", words, got, want)
		}
	}
	if CutTail("  \n\n ", 10) != "" {
		t.Error("blank prose should give an empty tail")
	}
}

func TestMessageAndRetry(t *testing.T) {
	with := Message("# s02\n\nBody.\n", Tail{Text: "The end.", Scene: "s01", Run: "20261126-1"})
	if !strings.Contains(with, "Body.\n\n## The end of the previous scene\n\nThe last paragraphs of s01, as written in run 20261126-1.") || !strings.HasSuffix(with, "The end.\n") {
		t.Errorf("message:\n%s", with)
	}
	without := Message("Body.", Tail{None: "This is the book's first scene."})
	if !strings.HasSuffix(without, "## The end of the previous scene\n\nThis is the book's first scene.\n") {
		t.Errorf("message:\n%s", without)
	}
	if PacketOf(with) != "# s02\n\nBody." || PacketOf(without) != "Body." {
		t.Errorf("PacketOf = %q, %q", PacketOf(with), PacketOf(without))
	}
	retry := Retry(with, []string{"bad one", "bad two"})
	if !strings.HasPrefix(retry, with) || !strings.Contains(retry, "- bad one\n- bad two\n") {
		t.Errorf("retry:\n%s", retry)
	}
}

func TestLedger(t *testing.T) {
	if string(Ledger(nil)) != "[]\n" {
		t.Error("empty ledger")
	}
	out, _ := Parse(good)
	back := Ledger(out.Inventions)
	if !strings.Contains(string(back), "id: inv-1") || !strings.Contains(string(back), "unanchored: true") {
		t.Errorf("ledger:\n%s", back)
	}
}

// TestPromptExample checks the example answer in the writer prompt is itself
// a valid answer, so the prompt never teaches a shape Parse rejects.
func TestPromptExample(t *testing.T) {
	for _, name := range []string{"writer/v1", "writer/v2", "writer/v3"} {
		text, sum, err := prompts.Get(name)
		if err != nil || len(sum) != 64 {
			t.Fatal(name, err)
		}
		start := strings.Index(text, "<prose>\n")
		end := strings.Index(text, "</inventions>") + len("</inventions>")
		example := text[start:end]
		example = strings.Replace(example, "The scene's prose, as plain paragraphs. No title and no headings.", "\"Through you go,\" said Osk.", 1)
		out, problems := Parse(example)
		if problems != nil || len(out.Inventions) != 1 || out.Inventions[0].Unanchored {
			t.Errorf("%s example: %+v %v", name, out, problems)
		}
	}
	if _, _, err := prompts.Get("writer/v9"); err == nil {
		t.Error("an unknown prompt should fail")
	}
	if _, _, err := prompts.Get("../writer/v1"); err == nil {
		t.Error("a bad prompt name should fail")
	}
}

func TestKinds(t *testing.T) {
	want := []string{"event", "fact", "motive", "name", "object", "other", "place_detail"}
	var got []string
	for k := range Kinds {
		got = append(got, k)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("kinds = %v", got)
	}
}
