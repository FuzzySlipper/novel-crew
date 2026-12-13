package service

import (
	"strings"
	"testing"
)

func TestCheckDraft(t *testing.T) {
	prose := "Harold woke on the leaves.\n\n\"Hello,\" she said, waving her hat at the sky.\n"
	inv := `[{"what":"A hat","kind":"object","passage":"waving her hat","why":"No hat in packet."}]`
	res := CheckDraft(prose, inv, 100, 20)
	if !res.OK() {
		t.Fatalf("expected OK, got %+v", res)
	}
	if res.Inventions != 1 || res.DialogParas != 1 || res.DialogBeats != 1 {
		t.Errorf("unexpected counts: %+v", res)
	}
	txt := res.Text()
	for _, want := range []string{"target 100±20", "Inventions: 1 (0 unanchored)", "Status: OK"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text lacks %q:\n%s", want, txt)
		}
	}

	// Unanchored passage fails OK().
	badInv := `[{"what":"A hat","kind":"object","passage":"not in prose","why":"Missing."}]`
	res2 := CheckDraft(prose, badInv, 100, 20)
	if res2.OK() || len(res2.Unanchored) != 1 {
		t.Errorf("expected unanchored failure, got %+v", res2)
	}
}
