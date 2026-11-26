// Package config loads novelist's typed configuration: which books exist,
// where each one's canon repository is, and where its store is.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"gopkg.in/yaml.v3"
)

// Book is one book's locations.
type Book struct {
	Name string `yaml:"-"`
	// Canon is the path to the book's canon repository (a den-wiki-format git
	// repository).
	Canon string `yaml:"canon"`
	// Store is where the book's packet cache and runs live. Not needed until
	// compile.
	Store string `yaml:"store"`
}

// Config is the whole configuration file.
type Config struct {
	Books map[string]Book `yaml:"books"`
}

var bookName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Path returns the configuration file to read: $NOVELIST_CONFIG, else
// $XDG_CONFIG_HOME/novelist/books.yml, else ~/.config/novelist/books.yml.
func Path(getenv func(string) string) (string, error) {
	if p := getenv("NOVELIST_CONFIG"); p != "" {
		return p, nil
	}
	if dir := getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "novelist", "books.yml"), nil
	}
	home := getenv("HOME")
	if home == "" {
		return "", errors.New("cannot find the configuration: set NOVELIST_CONFIG or HOME")
	}
	return filepath.Join(home, ".config", "novelist", "books.yml"), nil
}

// Load reads and validates a configuration file. Relative paths in it are
// taken relative to the file's directory.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("reading configuration: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	base := filepath.Dir(path)
	for name, b := range cfg.Books {
		b.Name = name
		if b.Canon != "" && !filepath.IsAbs(b.Canon) {
			b.Canon = filepath.Join(base, b.Canon)
		}
		if b.Store != "" && !filepath.IsAbs(b.Store) {
			b.Store = filepath.Join(base, b.Store)
		}
		cfg.Books[name] = b
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// Validate checks every book has a slug name and a canon path.
func (c Config) Validate() error {
	for _, name := range c.names() {
		if !bookName.MatchString(name) {
			return fmt.Errorf("book name %q is not a lowercase slug", name)
		}
		if c.Books[name].Canon == "" {
			return fmt.Errorf("book %s has no canon path", name)
		}
	}
	return nil
}

// Book looks a book up by name.
func (c Config) Book(name string) (Book, error) {
	b, ok := c.Books[name]
	if !ok {
		return Book{}, fmt.Errorf("no book named %q in the configuration (books: %v)", name, c.names())
	}
	return b, nil
}

func (c Config) names() []string {
	names := make([]string, 0, len(c.Books))
	for name := range c.Books {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// AddBook adds a book to the configuration file at path, creating the file
// if it does not exist, and keeping the rest of the file, comments included.
// A book of the same name is an error.
func AddBook(path, name string, b Book) error {
	if !bookName.MatchString(name) {
		return fmt.Errorf("book name %q is not a lowercase slug", name)
	}
	var doc yaml.Node
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("%s is not a mapping", path)
	}
	var books *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "books" {
			books = root.Content[i+1]
		}
	}
	if books == nil || books.Kind == yaml.ScalarNode && books.Tag == "!!null" {
		if books == nil {
			books = &yaml.Node{Kind: yaml.MappingNode}
			root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "books"}, books)
		} else {
			*books = yaml.Node{Kind: yaml.MappingNode}
		}
	}
	if books.Kind != yaml.MappingNode {
		return fmt.Errorf("%s: books is not a mapping", path)
	}
	for i := 0; i+1 < len(books.Content); i += 2 {
		if books.Content[i].Value == name {
			return fmt.Errorf("%s already has a book named %s", path, name)
		}
	}
	str := func(v string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Value: v} }
	entry := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{str("canon"), str(b.Canon)}}
	if b.Store != "" {
		entry.Content = append(entry.Content, str("store"), str(b.Store))
	}
	books.Content = append(books.Content, str(name), entry)

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".books-*.yml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
