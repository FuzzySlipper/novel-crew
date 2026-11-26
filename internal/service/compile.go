package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"novel-crew/internal/bookstore"
	"novel-crew/internal/canon"
	"novel-crew/internal/diag"
	"novel-crew/internal/lint"
	"novel-crew/internal/packet"
)

// Compile outcomes per scene, beside bookstore.Written and Unchanged.
const (
	OverBudget = "over_budget"
	Failed     = "failed"
)

// SceneResult is one scene's compile outcome.
type SceneResult struct {
	Scene  string `json:"scene"`
	Status string `json:"status"`
	Tokens int    `json:"tokens"`
	Budget int    `json:"budget"`
	Path   string `json:"path,omitempty"`
	Error  string `json:"error,omitempty"`
}

// CompileReport is the outcome of novelist compile.
type CompileReport struct {
	Book   string        `json:"book"`
	Canon  string        `json:"canon"`
	Format int           `json:"format"`
	Scenes []SceneResult `json:"scenes"`
	// LintErrors are the canon's lint errors; when there are any, nothing
	// is compiled.
	LintErrors []diag.Finding `json:"lint_errors"`
}

// Failed reports whether compile refused the canon or any scene failed.
func (r CompileReport) Failed() bool {
	if len(r.LintErrors) > 0 {
		return true
	}
	for _, s := range r.Scenes {
		if s.Status == OverBudget || s.Status == Failed {
			return true
		}
	}
	return false
}

// UsageError is a request that cannot be carried out as asked.
type UsageError struct{ Msg string }

func (e *UsageError) Error() string { return e.Msg }

// Compile builds packets for a book's scenes at a canon commit into its
// packet cache. rangeSpec picks scenes (see ParseRange); empty means all.
// A canon with lint errors is refused.
func (s *Service) Compile(ctx context.Context, bookName, rev, rangeSpec string) (CompileReport, error) {
	if rev == canon.Worktree {
		return CompileReport{}, &UsageError{"compile pins a canon commit and cannot read the working tree; commit the canon first"}
	}
	book, err := s.cfg.Book(bookName)
	if err != nil {
		return CompileReport{}, err
	}
	if book.Store == "" {
		return CompileReport{}, &UsageError{fmt.Sprintf("book %s has no store in the configuration, so there is nowhere to put packets", bookName)}
	}
	snap, err := s.open(book).Snapshot(ctx, rev)
	if err != nil {
		return CompileReport{}, err
	}
	if snap.Rev == canon.Worktree {
		return CompileReport{}, &UsageError{"compile needs a canon commit, and this canon store has only a working tree"}
	}
	res := lint.Run(snap)
	report := CompileReport{Book: bookName, Canon: res.Book.Rev, Format: packet.Format, Scenes: []SceneResult{}, LintErrors: []diag.Finding{}}
	for _, f := range res.Findings {
		if f.Severity == diag.Error {
			report.LintErrors = append(report.LintErrors, f)
		}
	}
	if len(report.LintErrors) > 0 {
		return report, nil
	}
	scenes, err := ParseRange(rangeSpec, res.Book.ReadingOrder)
	if err != nil {
		return CompileReport{}, err
	}
	cache := s.packets(book)
	for _, id := range scenes {
		result := SceneResult{Scene: id}
		pk, err := packet.Compile(res.Book, res.Derivation, bookName, id)
		if pk != nil {
			result.Tokens, result.Budget = pk.Tokens, pk.Budget
		}
		var over *packet.BudgetError
		switch {
		case errors.As(err, &over):
			result.Status, result.Error = OverBudget, err.Error()
		case err != nil:
			result.Status, result.Error = Failed, err.Error()
		default:
			key := bookstore.Key{Commit: res.Book.Rev, Format: packet.Format, Scene: id}
			result.Path = cache.Path(key)
			result.Status, err = cache.Put(key, pk.Text)
			if err != nil {
				result.Status, result.Error = Failed, err.Error()
			}
		}
		report.Scenes = append(report.Scenes, result)
	}
	return report, nil
}

// ParseRange picks scenes from reading order: a comma-separated list of scene
// IDs and inclusive ranges ("s01,s03..s07"). Empty means every scene. The
// result is in reading order, without repeats.
func ParseRange(spec string, order []string) ([]string, error) {
	if strings.TrimSpace(spec) == "" {
		return append([]string(nil), order...), nil
	}
	index := map[string]int{}
	for i, id := range order {
		index[id] = i
	}
	pick := make([]bool, len(order))
	find := func(id string) (int, error) {
		i, ok := index[id]
		if !ok {
			return 0, &UsageError{fmt.Sprintf("--scenes: %s is not a scene in the outline", id)}
		}
		return i, nil
	}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		from, to, isRange := strings.Cut(part, "..")
		a, err := find(strings.TrimSpace(from))
		if err != nil {
			return nil, err
		}
		b := a
		if isRange {
			if b, err = find(strings.TrimSpace(to)); err != nil {
				return nil, err
			}
			if b < a {
				return nil, &UsageError{fmt.Sprintf("--scenes: %s comes before %s in reading order", to, from)}
			}
		}
		for i := a; i <= b; i++ {
			pick[i] = true
		}
	}
	var out []string
	for i, id := range order {
		if pick[i] {
			out = append(out, id)
		}
	}
	return out, nil
}
