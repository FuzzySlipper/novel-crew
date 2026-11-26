package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"novel-crew/internal/config"
)

func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "books.yml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadResolvesRelativePaths(t *testing.T) {
	path := write(t, "books:\n  salt-ledger:\n    canon: canon/salt\n    store: /srv/novels/salt\n")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := cfg.Book("salt-ledger")
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "salt-ledger" || b.Canon != filepath.Join(filepath.Dir(path), "canon/salt") || b.Store != "/srv/novels/salt" {
		t.Errorf("book = %+v", b)
	}
	if _, err := cfg.Book("other"); err == nil || !strings.Contains(err.Error(), "salt-ledger") {
		t.Errorf("unknown book error = %v", err)
	}
}

func TestLoadRejects(t *testing.T) {
	for name, body := range map[string]string{
		"bad name": "books:\n  Salt_Ledger:\n    canon: x\n",
		"no canon": "books:\n  salt:\n    store: x\n",
		"not yaml": "books: [\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := config.Load(write(t, body)); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestPath(t *testing.T) {
	env := func(vars map[string]string) func(string) string { return func(k string) string { return vars[k] } }
	cases := []struct {
		vars map[string]string
		want string
	}{
		{map[string]string{"NOVELIST_CONFIG": "/a/b.yml", "HOME": "/h"}, "/a/b.yml"},
		{map[string]string{"XDG_CONFIG_HOME": "/x", "HOME": "/h"}, "/x/novelist/books.yml"},
		{map[string]string{"HOME": "/h"}, "/h/.config/novelist/books.yml"},
	}
	for _, c := range cases {
		got, err := config.Path(env(c.vars))
		if err != nil || got != c.want {
			t.Errorf("Path(%v) = %q, %v; want %q", c.vars, got, err, c.want)
		}
	}
	if _, err := config.Path(env(nil)); err == nil {
		t.Error("no HOME: want an error")
	}
}

func TestAddBook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "books.yml")
	if err := config.AddBook(path, "first", config.Book{Canon: "/c1", Store: "/s1"}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, []byte("# my books\nbooks:\n  first: # the first one\n    canon: /c1\n    store: /s1\n"), 0o644)
	if err := config.AddBook(path, "second", config.Book{Canon: "/c2", Store: "/s2"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	for _, want := range []string{"# my books", "# the first one", "second:\n    canon: /c2\n    store: /s2"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("file lacks %q:\n%s", want, data)
		}
	}
	cfg, err := config.Load(path)
	if err != nil || len(cfg.Books) != 2 || cfg.Books["second"].Store != "/s2" {
		t.Errorf("loaded %+v, %v", cfg, err)
	}
	if err := config.AddBook(path, "second", config.Book{Canon: "/x"}); err == nil {
		t.Error("a duplicate book should fail")
	}
	if err := config.AddBook(path, "Bad_Name", config.Book{Canon: "/x"}); err == nil {
		t.Error("a bad name should fail")
	}
	empty := filepath.Join(t.TempDir(), "books.yml")
	os.WriteFile(empty, []byte("books:\n"), 0o644)
	if err := config.AddBook(empty, "one", config.Book{Canon: "/c"}); err != nil {
		t.Errorf("null books: %v", err)
	}
}
