package canon

import (
	"path"
	"regexp"
	"strings"
)

// Section is one `## ` section of a page body.
type Section struct {
	Title string
	Body  string
}

// Sections splits a body into the text before its first level-2 heading
// (with a leading level-1 title line dropped) and its level-2 sections.
// Headings inside fenced code blocks are not headings.
func Sections(body string) (intro string, sections []Section) {
	var cur *Section
	var buf []string
	flush := func() {
		text := strings.TrimSpace(strings.Join(buf, "\n"))
		if cur == nil {
			intro = text
		} else {
			cur.Body = text
			sections = append(sections, *cur)
		}
		buf = nil
	}
	fenced := false
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimRight(line, "\r")
		if strings.HasPrefix(strings.TrimSpace(trimmed), "```") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(trimmed, "## ") {
			flush()
			cur = &Section{Title: strings.TrimSpace(trimmed[3:])}
			continue
		}
		if !fenced && cur == nil && len(buf) == 0 && strings.TrimSpace(trimmed) == "" {
			continue
		}
		if !fenced && cur == nil && strings.HasPrefix(trimmed, "# ") && strings.TrimSpace(strings.Join(buf, "")) == "" {
			continue // the page's own title
		}
		buf = append(buf, trimmed)
	}
	flush()
	return intro, sections
}

// Find returns the section whose title matches, compared case-insensitively
// with spaces, hyphens and underscores treated alike.
func Find(sections []Section, title string) (Section, bool) {
	want := normalTitle(title)
	for _, s := range sections {
		if normalTitle(s.Title) == want {
			return s, true
		}
	}
	return Section{}, false
}

func normalTitle(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.NewReplacer(" ", "_", "-", "_").Replace(s)
}

var inlineLink = regexp.MustCompile(`\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)

// Links returns the repository paths of the Markdown files a page's body
// links to with inline links, in order of first appearance. Links are
// resolved against the page's own path, or the repository root when they
// start with "/". External links, anchors and non-Markdown targets are left
// out.
func Links(p *Page) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range inlineLink.FindAllStringSubmatch(p.Body, -1) {
		target := m[1]
		if i := strings.IndexAny(target, "#?"); i >= 0 {
			target = target[:i]
		}
		if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") || !strings.HasSuffix(target, ".md") {
			continue
		}
		var resolved string
		if strings.HasPrefix(target, "/") {
			resolved = path.Clean(strings.TrimPrefix(target, "/"))
		} else {
			resolved = path.Clean(path.Join(path.Dir(p.Path), target))
		}
		if !seen[resolved] {
			seen[resolved] = true
			out = append(out, resolved)
		}
	}
	return out
}
