package canon_test

import (
	"reflect"
	"testing"

	"novel-crew/internal/canon"
)

func TestSections(t *testing.T) {
	body := "\n# Mara\n\nA clerk.\n\n## Voice\n\nPlain.\n\n```\n## not a heading\n```\n\n## Set-piece notes\n\nRise.\n"
	intro, sections := canon.Sections(body)
	if intro != "A clerk." {
		t.Errorf("intro = %q", intro)
	}
	want := []canon.Section{{Title: "Voice", Body: "Plain.\n\n```\n## not a heading\n```"}, {Title: "Set-piece notes", Body: "Rise."}}
	if !reflect.DeepEqual(sections, want) {
		t.Errorf("sections = %#v", sections)
	}
	if s, ok := canon.Find(sections, "voice"); !ok || s.Body[:6] != "Plain." {
		t.Errorf("Find voice = %v, %v", s, ok)
	}
	if _, ok := canon.Find(sections, "set_piece notes"); !ok {
		t.Error("Find should treat spaces, hyphens and underscores alike")
	}
}

func TestLinks(t *testing.T) {
	p := &canon.Page{Path: "wiki/scenes/s01.md", Body: `Through [Kell](../world/kell.md#gate) and [again](../world/kell.md),
see [root](/wiki/places/quay.md "Quay"), [web](https://example.com/x.md), [pic](./a.png) and [here](s02.md).`}
	want := []string{"wiki/world/kell.md", "wiki/places/quay.md", "wiki/scenes/s02.md"}
	if got := canon.Links(p); !reflect.DeepEqual(got, want) {
		t.Errorf("links = %v, want %v", got, want)
	}
}
