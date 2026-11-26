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
