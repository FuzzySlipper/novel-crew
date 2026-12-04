package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"novel-crew/internal/canon"
	"novel-crew/internal/config"
	"novel-crew/internal/diag"
	"novel-crew/internal/lint"
	"novel-crew/internal/scaffold"
)

// NewBookResult is the outcome of novelist new.
type NewBookResult struct {
	Book     string         `json:"book"`
	Title    string         `json:"title"`
	Canon    string         `json:"canon"`
	Commit   string         `json:"commit"`
	Store    string         `json:"store"`
	Config   string         `json:"config"`
	Files    []string       `json:"files"`
	Findings []diag.Finding `json:"findings"`
	// Interview is the round the interview was asked in, with --interview.
	Interview string `json:"interview,omitempty"`
}

var slugName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// NewBook makes a book: a canon repository laid out from the template and
// committed, an empty store, and an entry in the configuration file at
// configPath. It lints the new canon, which should be clean.
func (s *Service) NewBook(ctx context.Context, configPath, name, title, canonDir, storeDir string) (NewBookResult, error) {
	if !slugName.MatchString(name) {
		return NewBookResult{}, &UsageError{fmt.Sprintf("book name %q is not a lowercase slug", name)}
	}
	if _, err := s.book(name); err == nil {
		return NewBookResult{}, &UsageError{fmt.Sprintf("there is already a book named %s in %s", name, configPath)}
	}
	if canonDir == "" || storeDir == "" {
		return NewBookResult{}, &UsageError{"a new book needs --canon and --store directories"}
	}
	var err error
	if canonDir, err = filepath.Abs(canonDir); err != nil {
		return NewBookResult{}, err
	}
	if storeDir, err = filepath.Abs(storeDir); err != nil {
		return NewBookResult{}, err
	}
	for _, dir := range []string{canonDir, storeDir} {
		empty, err := scaffold.EmptyDir(dir)
		if err != nil {
			return NewBookResult{}, err
		}
		if !empty {
			return NewBookResult{}, &UsageError{fmt.Sprintf("%s is not empty", dir)}
		}
	}
	if title == "" {
		title = scaffold.Title(name)
	}
	now := s.deps.Clock().UTC()
	written, err := scaffold.Write(canonDir, scaffold.Data{Book: name, Title: title, Date: now.Format("2006-01-02"), Started: now.Format(time.RFC3339)})
	if err != nil {
		return NewBookResult{}, err
	}
	commit, err := canon.InitRepo(ctx, canonDir, fmt.Sprintf("Start the canon for %s (trail:%s)", title, scaffold.TrailSlug(name)))
	if err != nil {
		return NewBookResult{}, fmt.Errorf("the canon is laid out in %s but not committed: %w", canonDir, err)
	}
	if err := os.MkdirAll(storeDir, 0o755); err != nil {
		return NewBookResult{}, err
	}
	if err := config.AddBook(configPath, name, config.Book{Canon: canonDir, Store: storeDir}); err != nil {
		return NewBookResult{}, err
	}
	snap, err := s.deps.Canon(config.Book{Name: name, Canon: canonDir, Store: storeDir}).Snapshot(ctx, commit)
	if err != nil {
		return NewBookResult{}, err
	}
	findings := lint.Run(snap).Findings
	if findings == nil {
		findings = []diag.Finding{}
	}
	return NewBookResult{Book: name, Title: title, Canon: canonDir, Commit: commit, Store: storeDir, Config: configPath, Files: written, Findings: findings}, nil
}
