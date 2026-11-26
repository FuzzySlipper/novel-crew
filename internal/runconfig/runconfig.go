// Package runconfig is the typed form of run.yml: what a run is made of. The
// file novelist run reads has the same shape, without the fields novelist
// fills in (id, the resolved canon commit, compiler, prompt hashes,
// created).
package runconfig

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Runners a role may name.
var Runners = map[string]bool{"claude": true, "codex": true, "agy": true, "dsh": true}

// DefaultTailWords is the continuity tail's length when a config gives none.
const DefaultTailWords = 400

// Role is one model role.
type Role struct {
	Runner   string            `yaml:"runner"`
	Model    string            `yaml:"model,omitempty"`
	Settings map[string]string `yaml:"settings,omitempty"`
	Prompt   string            `yaml:"prompt"`
	// PromptSHA256 is filled in when the run is created, so a later write
	// can refuse a prompt that changed.
	PromptSHA256 string `yaml:"prompt_sha256,omitempty"`
}

// Roles are a run's model roles. Only the writer is used so far.
type Roles struct {
	Writer   Role            `yaml:"writer"`
	Checkers map[string]Role `yaml:"checkers,omitempty"`
	Trimmer  *Role           `yaml:"trimmer,omitempty"`
}

// Canon pins the canon.
type Canon struct {
	Commit string `yaml:"commit,omitempty"`
}

// Config is run.yml.
type Config struct {
	ID        string `yaml:"id,omitempty"`
	Book      string `yaml:"book"`
	Canon     Canon  `yaml:"canon"`
	Compiler  int    `yaml:"compiler,omitempty"`
	Scenes    IDList `yaml:"scenes,omitempty"`
	TailWords int    `yaml:"tail_words,omitempty"`
	Roles     Roles  `yaml:"roles"`
	Created   string `yaml:"created,omitempty"`
}

// IDList is a list of strings that may also be written as one string.
type IDList []string

// UnmarshalYAML accepts a scalar or a sequence of scalars.
func (l *IDList) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		*l = IDList{n.Value}
		return nil
	case yaml.SequenceNode:
		var out []string
		if err := n.Decode(&out); err != nil {
			return err
		}
		*l = out
		return nil
	}
	return fmt.Errorf("line %d: scenes must be a scene, a range or a list of them", n.Line)
}

// Parse reads a run config or run.yml, rejecting unknown fields.
func Parse(data []byte) (Config, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var c Config
	if err := dec.Decode(&c); err != nil {
		return Config{}, err
	}
	if c.TailWords == 0 {
		c.TailWords = DefaultTailWords
	}
	return c, c.validate()
}

func (c Config) validate() error {
	var problems []string
	if c.TailWords < 0 {
		problems = append(problems, "tail_words must be positive")
	}
	check := func(name string, r Role) {
		switch {
		case r.Runner == "":
			problems = append(problems, name+" has no runner")
		case !Runners[r.Runner]:
			problems = append(problems, fmt.Sprintf("%s runner %q is not one of %s", name, r.Runner, runnerNames()))
		}
		if r.Prompt == "" {
			problems = append(problems, name+" has no prompt")
		}
	}
	check("roles.writer", c.Roles.Writer)
	for name, r := range c.Roles.Checkers {
		check("roles.checkers."+name, r)
	}
	if c.Roles.Trimmer != nil {
		check("roles.trimmer", *c.Roles.Trimmer)
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

func runnerNames() string {
	var names []string
	for n := range Runners {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// Marshal renders run.yml.
func (c Config) Marshal() []byte {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		panic(err) // plain strings, ints and maps always encode
	}
	_ = enc.Close()
	return buf.Bytes()
}

// CheckersYAML renders only the checker roles, as novelist check --roles
// takes them.
func (c Config) CheckersYAML() []byte {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(struct {
		Checkers map[string]Role `yaml:"checkers"`
	}{c.Roles.Checkers}); err != nil {
		panic(err)
	}
	_ = enc.Close()
	return buf.Bytes()
}
