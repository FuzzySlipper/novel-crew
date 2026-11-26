package runconfig

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseAndMarshal(t *testing.T) {
	c, err := Parse([]byte("scenes: s01..s03\nroles:\n  writer: {runner: codex, model: m, settings: {price_in: 1.5, reasoning_effort: low}, prompt: writer/v1}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual([]string(c.Scenes), []string{"s01..s03"}) || c.TailWords != DefaultTailWords || c.Roles.Writer.Settings["price_in"] != "1.5" {
		t.Errorf("config = %+v", c)
	}
	c.ID, c.Book, c.Canon.Commit, c.Compiler, c.Scenes = "20261126-1", "b", "abc", 1, IDList{"s01", "s02"}
	back, err := Parse(c.Marshal())
	if err != nil || !reflect.DeepEqual(back, c) {
		t.Errorf("round trip:\n%s\n%+v, %v", c.Marshal(), back, err)
	}
}

func TestParseRejects(t *testing.T) {
	for name, body := range map[string]string{
		"no writer":      "roles: {}\n",
		"bad runner":     "roles: {writer: {runner: gpt, prompt: writer/v1}}\n",
		"no prompt":      "roles: {writer: {runner: claude}}\n",
		"unknown field":  "colour: red\nroles: {writer: {runner: claude, prompt: writer/v1}}\n",
		"bad checker":    "roles: {writer: {runner: claude, prompt: writer/v1}, checkers: {spec: {runner: x, prompt: p}}}\n",
		"negative tail":  "tail_words: -1\nroles: {writer: {runner: claude, prompt: writer/v1}}\n",
		"scenes mapping": "scenes: {a: b}\nroles: {writer: {runner: claude, prompt: writer/v1}}\n",
	} {
		if _, err := Parse([]byte(body)); err == nil {
			t.Errorf("%s: want an error", name)
		} else if name == "bad runner" && !strings.Contains(err.Error(), "claude, codex") {
			t.Errorf("bad runner message: %v", err)
		}
	}
}
