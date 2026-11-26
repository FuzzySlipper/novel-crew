// Package scaffold lays out a new book's canon: den-wiki's content template
// (an embedded copy, kept identical to den-wiki's by a test), with
// novel-crew's taxonomy, canon zone rules and starter pages laid over it.
package scaffold

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/template"
)

//go:embed all:denwiki all:novel
var files embed.FS

// Upstream is the den-wiki commit the template was copied from.
//
//go:embed denwiki.UPSTREAM
var Upstream string

// Data fills in the novel overlay.
type Data struct {
	Book    string // the book's name, a slug
	Title   string
	Date    string // YYYY-MM-DD
	Started string // RFC 3339 time, for the start trail
}

// TrailSlug is the slug of the trail recording the canon's start.
func TrailSlug(book string) string { return book + "-canon-start" }

// EmptyDir reports whether dir is missing or an empty directory.
func EmptyDir(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return len(entries) == 0, nil
}

// Write lays out the canon in dir, which must be missing or empty, and
// returns the paths written, relative to dir.
func Write(dir string, d Data) ([]string, error) {
	empty, err := EmptyDir(dir)
	if err != nil {
		return nil, err
	}
	if !empty {
		return nil, fmt.Errorf("%s is not empty", dir)
	}
	out := map[string][]byte{}
	if err := fs.WalkDir(files, "denwiki", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := files.ReadFile(p)
		out[strings.TrimPrefix(p, "denwiki/")] = data
		return err
	}); err != nil {
		return nil, err
	}
	if err := fs.WalkDir(files, "novel", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		raw, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		tmpl, err := template.New(p).Option("missingkey=error").Parse(string(raw))
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, d); err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, "novel/")
		if rel == "trails/canon-start.md" {
			rel = "trails/" + TrailSlug(d.Book) + ".md"
		}
		out[rel] = buf.Bytes()
		return nil
	}); err != nil {
		return nil, err
	}
	var written []string
	for rel := range out {
		written = append(written, rel)
	}
	sort.Strings(written)
	for _, rel := range written {
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, out[rel], 0o644); err != nil {
			return nil, err
		}
	}
	return written, nil
}

// minorWords stay lower case in a title, except as its first word.
var minorWords = map[string]bool{"a": true, "an": true, "and": true, "as": true, "at": true, "but": true, "by": true,
	"for": true, "in": true, "of": true, "on": true, "or": true, "the": true, "to": true, "with": true}

// Title makes a title from a book's name: "tide-and-ash" becomes "Tide and
// Ash".
func Title(book string) string {
	words := strings.Split(book, "-")
	for i, w := range words {
		if w != "" && (i == 0 || !minorWords[w]) {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}
