// Package prompts holds the versioned prompt files, embedded so a run can
// name a prompt ("writer/v1") and record exactly what it used. A prompt is
// never edited once a run has used it: a change is a new version.
package prompts

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"regexp"
)

//go:embed writer/*.md check/*/*.md interview/*.yml planner/*.md council/*/*.md
var files embed.FS

var name = regexp.MustCompile(`^[a-z]+(/[a-z]+)*/v[0-9]+$`)

// Get returns a prompt's text and its SHA-256, by name ("writer/v1").
func Get(n string) (text, sum string, err error) {
	if !name.MatchString(n) {
		return "", "", fmt.Errorf("prompt name %q is not of the form role/vN", n)
	}
	data, err := fs.ReadFile(files, n+".md")
	if err != nil {
		return "", "", fmt.Errorf("no prompt named %s", n)
	}
	h := sha256.Sum256(data)
	return string(data), hex.EncodeToString(h[:]), nil
}

// InterviewVersion is the interview a book starts with. Like a prompt, a
// version is never edited once a book has been asked it.
const InterviewVersion = "interview/v2"

// Interview returns the interview's first round, as YAML, and its version.
func Interview() ([]byte, string, error) {
	data, err := fs.ReadFile(files, InterviewVersion+".yml")
	if err != nil {
		return nil, "", fmt.Errorf("no interview %s", InterviewVersion)
	}
	return data, InterviewVersion, nil
}

// Guides are the guides for agent sessions, by role, at their current
// version. A session reads one with novelist guide ROLE.
var Guides = map[string]string{"planner": "planner/v1"}
