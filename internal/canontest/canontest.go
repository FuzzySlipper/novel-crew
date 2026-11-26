// Package canontest builds small in-memory canons for tests.
package canontest

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"novel-crew/internal/canon"
)

// Page renders a canon page with den-wiki's required frontmatter, the given
// type and id, and extra frontmatter lines.
func Page(kind, id, extra string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "---\ntype: %s\nid: %s\ntitle: %s\ntags: []\ncuration: unreviewed\nupdated: 2026-11-26\n", kind, id, id)
	if extra != "" {
		b.WriteString(strings.TrimRight(extra, "\n") + "\n")
	}
	b.WriteString("---\n\nBody.\n")
	return b.String()
}

// Scene renders a scene page: pov ann at the quay with ann and ben present,
// a workhorse register and a length, plus extra frontmatter (usually
// changes). A top-level key in extra replaces the default for that key.
func Scene(id, extra string) string {
	defaults := []string{"pov: ann", "place: quay", "present: [ann, ben]", "register: workhorse", "length: {words: 1000, tolerance: 200}"}
	var lines []string
	for _, d := range defaults {
		key, _, _ := strings.Cut(d, ":")
		if !strings.HasPrefix(extra, key+":") && !strings.Contains(extra, "\n"+key+":") {
			lines = append(lines, d)
		}
	}
	return Page("scene", id, strings.Join(lines, "\n")+"\n"+extra)
}

// Base is a minimal canon with no scenes: two places, two characters, a
// world page with a true fact (secret) and a false one (rumour), and an item
// (lamp) that ann starts carrying.
func Base() canon.MemStore {
	return canon.MemStore{
		"wiki/quay.md":  Page("place", "quay", "items:\n  lamp: \"A storm lamp.\"\n  rope: \"A coil of rope.\""),
		"wiki/tower.md": Page("place", "tower", ""),
		"wiki/world.md": Page("world", "isle", "facts:\n  secret: \"The tower is empty.\"\n  rumour:\n    says: \"Ben is a spy.\"\n    true: false"),
		"wiki/ann.md":   Page("character", "ann", "start:\n  at: quay\n  carries: [lamp]\n  wants: \"To leave.\""),
		"wiki/ben.md":   Page("character", "ben", "start:\n  at: tower\n  relationships: {ann: trusts}"),
	}
}

// Book is Base plus the given scenes, listed in one outline chapter and on a
// one-period timeline, both in the order given. Each scene is id followed by
// its extra frontmatter.
func Book(scenes ...[2]string) canon.MemStore {
	m := Base()
	var ids []string
	for _, s := range scenes {
		ids = append(ids, s[0])
		m["wiki/scenes/"+s[0]+".md"] = Scene(s[0], s[1])
	}
	m["wiki/outline.md"] = Outline(ids...)
	m["wiki/timeline.md"] = Timeline(ids...)
	return m
}

// Outline renders an outline page with the scenes in one chapter.
func Outline(scenes ...string) string {
	return Page("outline", "outline", "chapters:\n  - title: One\n    scenes: ["+strings.Join(scenes, ", ")+"]")
}

// Timeline renders a timeline page with the events in one period.
func Timeline(events ...string) string {
	return Page("timeline", "timeline", "events: ["+strings.Join(events, ", ")+"]")
}

// Event renders an event page: at the quay with ann and ben present, plus
// extra frontmatter. A top-level key in extra replaces the default.
func Event(id, extra string) string {
	defaults := []string{"place: quay", "present: [ann, ben]"}
	var lines []string
	for _, d := range defaults {
		key, _, _ := strings.Cut(d, ":")
		if !strings.HasPrefix(extra, key+":") && !strings.Contains(extra, "\n"+key+":") {
			lines = append(lines, d)
		}
	}
	return Page("event", id, strings.Join(lines, "\n")+"\n"+extra)
}

// Fixture is the path to the salt-ledger fixture canon.
func Fixture() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "salt-ledger")
}
