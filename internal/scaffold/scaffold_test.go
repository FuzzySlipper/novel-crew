package scaffold

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"novel-crew/internal/canon"
	"novel-crew/internal/lint"
)

func data() Data {
	return Data{Book: "salt-ledger", Title: "The Salt Ledger", Date: "2026-11-26", Started: "2026-11-26T12:00:00Z"}
}

func TestWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "canon")
	written, err := Write(dir, data())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{".gitattributes", ".ok/config.yml", "index.md", "taxonomy.yml", "wiki/outline.md", "wiki/timeline.md", "wiki/style.md", "wiki/.ok/frontmatter.yml", "trails/salt-ledger-canon-start.md"} {
		if !contains(written, want) {
			t.Errorf("did not write %s (wrote %v)", want, written)
		}
	}
	outline, _ := os.ReadFile(filepath.Join(dir, "wiki/outline.md"))
	if !strings.Contains(string(outline), "updated: 2026-11-26") || !strings.Contains(string(outline), "Reading order for The Salt Ledger") {
		t.Errorf("outline:\n%s", outline)
	}
	if rules, _ := os.ReadFile(filepath.Join(dir, "wiki/.ok/frontmatter.yml")); !strings.Contains(string(rules), "novelist lint salt-ledger --worktree") {
		t.Errorf("zone rules:\n%s", rules)
	}
	// novelist lint finds nothing in the empty canon.
	snap, err := canon.DirStore{Dir: dir}.Snapshot(context.Background(), canon.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	if res := lint.Run(snap); len(res.Findings) != 0 {
		t.Errorf("lint findings: %v", res.Findings)
	}
	if _, err := Write(dir, data()); err == nil {
		t.Error("writing into a non-empty directory should fail")
	}
}

// TestDenWikiAccepts runs den-wiki's own lint over a new canon, when the
// den-wiki command is installed.
func TestDenWikiAccepts(t *testing.T) {
	bin, err := exec.LookPath("den-wiki")
	if err != nil {
		t.Skip("den-wiki is not installed")
	}
	dir := t.TempDir()
	if _, err := Write(dir, data()); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, "lint", "--format", "text", "--fail-on", "warning", dir).CombinedOutput()
	if err != nil {
		t.Errorf("den-wiki lint: %v\n%s", err, out)
	}
}

// TestTemplateMatchesDenWiki keeps the embedded copy identical to
// den-wiki's content template, when a den-wiki checkout is next to this one.
func TestTemplateMatchesDenWiki(t *testing.T) {
	upstream := filepath.Join("..", "..", "..", "den-wiki", "templates", "content")
	if _, err := os.Stat(upstream); err != nil {
		t.Skip("no den-wiki checkout beside novel-crew")
	}
	theirs := map[string][]byte{}
	filepath.WalkDir(upstream, func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			rel, _ := filepath.Rel(upstream, p)
			theirs[filepath.ToSlash(rel)], _ = os.ReadFile(p)
		}
		return nil
	})
	ours := map[string][]byte{}
	fs.WalkDir(files, "denwiki", func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			ours[strings.TrimPrefix(p, "denwiki/")], _ = files.ReadFile(p)
		}
		return nil
	})
	for p, data := range theirs {
		if !bytes.Equal(ours[p], data) {
			t.Errorf("%s differs from den-wiki's template: copy den-wiki/templates/content into internal/scaffold/denwiki and update denwiki.UPSTREAM", p)
		}
	}
	for p := range ours {
		if _, ok := theirs[p]; !ok {
			t.Errorf("%s is no longer in den-wiki's template", p)
		}
	}
}

func TestEmptyDirAndTitle(t *testing.T) {
	dir := t.TempDir()
	if ok, _ := EmptyDir(filepath.Join(dir, "missing")); !ok {
		t.Error("a missing directory counts as empty")
	}
	if ok, _ := EmptyDir(dir); !ok {
		t.Error("an empty directory is empty")
	}
	os.WriteFile(filepath.Join(dir, "x"), nil, 0o644)
	if ok, _ := EmptyDir(dir); ok {
		t.Error("a directory with a file is not empty")
	}
	for name, want := range map[string]string{"salt-ledger": "Salt Ledger", "tide-and-ash": "Tide and Ash", "the-ship-of-the-line": "The Ship of the Line"} {
		if got := Title(name); got != want {
			t.Errorf("Title(%q) = %q, want %q", name, got, want)
		}
	}
	if strings.TrimSpace(Upstream) == "" {
		t.Error("denwiki.UPSTREAM is empty")
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
