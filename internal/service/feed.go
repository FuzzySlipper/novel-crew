package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"novel-crew/internal/activity"
	"novel-crew/internal/canon"
	"novel-crew/internal/diag"
)

// ActivityFilter narrows the activity shown. Empty fields match anything.
type ActivityFilter struct {
	Actor string `json:"actor,omitempty"`
	Run   string `json:"run,omitempty"`
	Scene string `json:"scene,omitempty"`
	Event string `json:"event,omitempty"`
}

func (f ActivityFilter) match(e activity.Entry) bool {
	return (f.Actor == "" || e.Actor == f.Actor) && (f.Run == "" || e.Run == f.Run) &&
		(f.Scene == "" || e.Scene == f.Scene) && (f.Event == "" || e.Event == f.Event)
}

// Empty says whether the filter matches everything.
func (f ActivityFilter) Empty() bool { return f == ActivityFilter{} }

// CommitView is a canon commit as the pages show it: who made it, the pages
// it changed by title, and how lint changed.
type CommitView struct {
	canon.Commit
	Pages []PageChange `json:"pages"`
	// Lint is lint's counts at the commit, and Before at its parent; nil
	// when the canon could not be linted there.
	Lint   map[string]int `json:"lint,omitempty"`
	Before map[string]int `json:"lint_before,omitempty"`
}

// PageChange is one changed file of a commit.
type PageChange struct {
	Path  string `json:"path"`
	ID    string `json:"id,omitempty"`
	Title string `json:"title,omitempty"`
}

// Delta says how lint changed in words, such as "2 errors fixed".
func (c CommitView) Delta() string {
	if c.Lint == nil {
		return ""
	}
	var parts []string
	for _, sev := range []string{"error", "warning"} {
		now, then := c.Lint[sev], c.Before[sev]
		switch {
		case c.Before == nil && now > 0:
			parts = append(parts, plural(now, sev))
		case now > then:
			parts = append(parts, plural(now-then, sev)+" more")
		case now < then:
			parts = append(parts, plural(then-now, sev)+" fixed")
		}
	}
	if len(parts) == 0 {
		if c.Lint["error"] == 0 {
			return "lint clean"
		}
		return "lint unchanged"
	}
	return strings.Join(parts, ", ")
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// FeedItem is one line of a book's feed: an activity entry or a canon
// commit.
type FeedItem struct {
	Time   time.Time       `json:"time"`
	Entry  *activity.Entry `json:"entry,omitempty"`
	Commit *CommitView     `json:"commit,omitempty"`
}

// ActivityView is a book's activity: what is running now and the feed.
type ActivityView struct {
	Book   string         `json:"book"`
	Filter ActivityFilter `json:"filter"`
	// Now is the operations still running, newest first.
	Now []activity.Op `json:"now"`
	// Recent is the latest operations that ended, newest first.
	Recent []activity.Op `json:"recent"`
	// Feed is the activity and canon commits, newest first.
	Feed []FeedItem `json:"feed"`
	// Actors, Runs and Events are the values the filter can take.
	Actors []string `json:"actors"`
	Runs   []string `json:"runs"`
	Events []string `json:"events"`
	// Bad counts lines of the log that could not be read.
	Bad int `json:"bad"`
	// NoHistory is set when the canon keeps no history to show.
	NoHistory bool `json:"no_history,omitempty"`
}

// feedCommits is how many canon commits a feed looks back over.
const feedCommits = 30

// Activity reads a book's activity log and canon history. limit caps the
// feed's length (0 for no cap). Canon commits are left out when the filter
// names a run, scene or event, which commits have none of.
func (s *Service) Activity(ctx context.Context, bookName string, f ActivityFilter, limit int) (ActivityView, error) {
	book, err := s.book(bookName)
	if err != nil {
		return ActivityView{}, err
	}
	v := ActivityView{Book: bookName, Filter: f, Now: []activity.Op{}, Recent: []activity.Op{}, Feed: []FeedItem{}}
	var entries []activity.Entry
	if book.Store != "" {
		data, err := s.deps.Books(book).ReadFile(activity.File)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return ActivityView{}, err
		}
		entries, v.Bad, _ = activity.Parse(data)
	}
	ops := activity.Ops(entries, s.alive)
	for i := len(ops) - 1; i >= 0; i-- {
		if ops[i].State == activity.Running {
			v.Now = append(v.Now, ops[i])
		} else if len(v.Recent) < 10 {
			v.Recent = append(v.Recent, ops[i])
		}
	}
	actors, runs, events := map[string]bool{}, map[string]bool{}, map[string]bool{}
	// Newest first, so entries made at the same moment keep their order.
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		actors[e.Actor] = true
		events[e.Event] = true
		if e.Run != "" {
			runs[e.Run] = true
		}
		if f.match(e) {
			v.Feed = append(v.Feed, FeedItem{Time: e.Time, Entry: &entries[i]})
		}
	}
	if f.Run == "" && f.Scene == "" && f.Event == "" {
		commits, err := s.Commits(ctx, bookName, feedCommits)
		switch {
		case errors.Is(err, errNoHistory):
			v.NoHistory = true
		case err != nil:
			return ActivityView{}, err
		}
		for i := range commits {
			c := &commits[i]
			if f.Actor == "" || c.Author == f.Actor {
				v.Feed = append(v.Feed, FeedItem{Time: c.Time, Commit: c})
			}
			actors[c.Author] = true
		}
	}
	sort.SliceStable(v.Feed, func(i, j int) bool { return v.Feed[i].Time.After(v.Feed[j].Time) })
	if limit > 0 && len(v.Feed) > limit {
		v.Feed = v.Feed[:limit]
	}
	v.Actors, v.Runs, v.Events = keys(actors), keys(runs), keys(events)
	return v, nil
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// alive tells whether an operation's process still runs, when it ran on
// this host.
func (s *Service) alive(host string, pid int) (bool, bool) {
	if s.deps.Alive != nil {
		return s.deps.Alive(host, pid)
	}
	if host == "" || host != s.deps.Host {
		return false, false
	}
	return processAlive(pid), true
}

var errNoHistory = errors.New("the canon keeps no history")

func (s *Service) canonLog(bookName string) (canon.Log, error) {
	book, err := s.book(bookName)
	if err != nil {
		return nil, err
	}
	l, ok := s.deps.Canon(book).(canon.Log)
	if !ok {
		return nil, errNoHistory
	}
	return l, nil
}

// CanonHead returns the canon's HEAD commit, or "" when it keeps no history.
func (s *Service) CanonHead(ctx context.Context, bookName string) (string, error) {
	l, err := s.canonLog(bookName)
	if errors.Is(err, errNoHistory) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return l.Head(ctx)
}

// lintSummary is what is kept per canon commit in <store>/lint/: lint's
// counts and the titles of the pages there.
type lintSummary struct {
	Counts map[string]int    `json:"counts"`
	Pages  map[string]string `json:"pages"` // path -> id and title, "id\ttitle"
}

// lintAt lints the canon at a commit, from the store's cache when it is
// there: a commit never changes, so neither does its lint.
func (s *Service) lintAt(ctx context.Context, bookName, commit string) (*lintSummary, error) {
	book, _ := s.book(bookName)
	rel := "lint/" + commit + ".json"
	if book.Store != "" {
		if data, err := s.deps.Books(book).ReadFile(rel); err == nil {
			var sum lintSummary
			if json.Unmarshal(data, &sum) == nil {
				return &sum, nil
			}
		}
	}
	res, err := s.lint(ctx, bookName, commit)
	if err != nil {
		return nil, err
	}
	sum := lintSummary{Counts: diag.Count(res.Findings), Pages: map[string]string{}}
	for _, p := range res.Book.Pages {
		sum.Pages[p.Path] = p.ID + "\t" + p.Title
	}
	if book.Store != "" {
		data, _ := json.Marshal(sum)
		_ = s.deps.Books(book).WriteFile(rel, data) // only a cache
	}
	return &sum, nil
}

// Commits returns the canon's newest n commits with their changed pages
// and lint counts.
func (s *Service) Commits(ctx context.Context, bookName string, n int) ([]CommitView, error) {
	l, err := s.canonLog(bookName)
	if err != nil {
		return nil, err
	}
	commits, err := l.Log(ctx, n)
	if err != nil {
		return nil, err
	}
	out := make([]CommitView, 0, len(commits))
	for _, c := range commits {
		v := CommitView{Commit: c, Pages: []PageChange{}}
		now, err := s.lintAt(ctx, bookName, c.Hash)
		if err == nil {
			v.Lint = now.Counts
		}
		if c.Parent != "" {
			if before, err := s.lintAt(ctx, bookName, c.Parent); err == nil {
				v.Before = before.Counts
			}
		}
		for _, path := range c.Files {
			pc := PageChange{Path: path}
			if now != nil {
				if idTitle, ok := now.Pages[path]; ok {
					pc.ID, pc.Title, _ = strings.Cut(idTitle, "\t")
				}
			}
			v.Pages = append(v.Pages, pc)
		}
		out = append(out, v)
	}
	return out, nil
}

// Stamp changes whenever there is something new to show for a book: its
// activity log grew or its canon HEAD moved.
func (s *Service) Stamp(ctx context.Context, bookName string) (string, error) {
	book, err := s.book(bookName)
	if err != nil {
		return "", err
	}
	size, live := 0, 0
	if book.Store != "" {
		store := s.deps.Books(book)
		data, err := store.ReadFile(activity.File)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		size = len(data)
		// A scene being written grows its live file without a line in the
		// log, so its size counts too.
		entries, _, _ := activity.Parse(data)
		for key := range readActivity(entries, s.alive).writing {
			run, scene, _ := strings.Cut(key, "/")
			if text, err := store.ReadRun(run, LivePath(scene)); err == nil {
				live += len(text)
			}
		}
	}
	head, err := s.CanonHead(ctx, bookName)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d-%d-%s", size, live, shortRev(head)), nil
}
