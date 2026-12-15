package service

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/canon"
	"novel-crew/internal/state"
)

// EntityView is one canonical entity (character, place, world, item, arc,
// event, or scene) exposed to Asset Studio Hub and imggen templates via
// GET /api/b/{book}/entities.
type EntityView struct {
	ID      string           `json:"id"`
	Type    string           `json:"type"`
	Title   string           `json:"title"`
	Path    string           `json:"path,omitempty"`
	Blob    string           `json:"blob,omitempty"`
	Summary string           `json:"summary,omitempty"`
	Body    string           `json:"body,omitempty"`
	Voice   string           `json:"voice,omitempty"`
	State   *state.Character `json:"state,omitempty"`
}

// EntitiesResult is the payload of GET /api/b/{book}/entities.
type EntitiesResult struct {
	Book     string       `json:"book"`
	Canon    string       `json:"canon"`
	At       string       `json:"at,omitempty"`
	Entities []EntityView `json:"entities"`
}

// Entities returns canonical entities for a book, optionally filtered by
// kind ("character", "place", "world", "item", etc.) or ID, and optionally
// enriched with derived character state at a scene or event.
func (s *Service) Entities(ctx context.Context, bookName, rev, kindFilter, idFilter, at string) (EntitiesResult, error) {
	res, err := s.lint(ctx, bookName, rev)
	if err != nil {
		return EntitiesResult{}, err
	}
	out := EntitiesResult{
		Book:     bookName,
		Canon:    res.Book.Rev,
		At:       at,
		Entities: []EntityView{},
	}

	var atEvent string
	if at != "" && res.Book != nil {
		var ok bool
		if atEvent, ok = resolveAt(res.Book, at); !ok {
			return EntitiesResult{}, &UsageError{fmt.Sprintf("no scene or event named %q", at)}
		}
	}

	match := func(kind, id string) bool {
		if kindFilter != "" && kind != kindFilter {
			return false
		}
		if idFilter != "" && id != idFilter {
			return false
		}
		return true
	}

	for _, p := range res.Book.Pages {
		kind := string(p.Type)
		if !match(kind, p.ID) {
			continue
		}
		intro, sections := canon.Sections(p.Body)
		ev := EntityView{
			ID:      p.ID,
			Type:    kind,
			Title:   p.Title,
			Path:    p.Path,
			Blob:    p.Blob,
			Summary: strings.TrimSpace(intro),
			Body:    strings.TrimSpace(p.Body),
		}
		if p.Type == canon.KindCharacter {
			for _, sec := range sections {
				if strings.EqualFold(strings.TrimSpace(sec.Title), "Voice") {
					ev.Voice = strings.TrimSpace(sec.Body)
					break
				}
			}
			if atEvent != "" {
				if st, err := res.Derivation.At(p.ID, atEvent); err == nil {
					ev.State = st
				}
			}
		}
		out.Entities = append(out.Entities, ev)
	}

	// Include declared items too so Asset Studio props can link to item IDs.
	for id, item := range res.Book.Items {
		if !match("item", id) {
			continue
		}
		out.Entities = append(out.Entities, EntityView{
			ID:      id,
			Type:    "item",
			Title:   id,
			Path:    item.Path,
			Summary: item.Says,
			Body:    item.Says,
		})
	}

	sort.Slice(out.Entities, func(i, j int) bool {
		if out.Entities[i].Type != out.Entities[j].Type {
			return out.Entities[i].Type < out.Entities[j].Type
		}
		return out.Entities[i].ID < out.Entities[j].ID
	})
	return out, nil
}

func resolveAt(b *canon.Book, at string) (string, bool) {
	if _, ok := b.Events[at]; ok {
		return at, true
	}
	if sc, ok := b.Scenes[at]; ok {
		if len(sc.Shows) > 0 {
			return sc.Shows[0].ID, true
		}
		return sc.ID, true
	}
	return "", false
}

// CouncilSummary describes one stored council under <store>/councils/<id>/.
type CouncilSummary struct {
	ID       string         `yaml:"id" json:"id"`
	Book     string         `yaml:"book" json:"book"`
	Created  string         `yaml:"created" json:"created"`
	Drafts   []CouncilDraft `yaml:"drafts,omitempty" json:"drafts,omitempty"`
	Config   CouncilConfig  `yaml:"config" json:"config"`
}

// CouncilDetailView is one stored council with its brief and full transcript.
type CouncilDetailView struct {
	CouncilSummary
	Brief      string `json:"brief"`
	Transcript string `json:"transcript"`
}

func listCouncilIDs(store interface{ FilePath(string) string }) ([]string, error) {
	entries, err := os.ReadDir(store.FilePath("councils"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			ids = append(ids, e.Name())
		}
	}
	sort.Strings(ids)
	return ids, nil
}

// Councils lists stored councils for a book, newest first.
func (s *Service) Councils(bookName string) ([]CouncilSummary, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return nil, err
	}
	store := s.deps.Books(book)
	ids, err := listCouncilIDs(store)
	if err != nil {
		return nil, err
	}
	out := make([]CouncilSummary, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		id := ids[i]
		data, err := store.ReadFile("councils/" + id + "/council.yml")
		if err != nil {
			continue
		}
		var sum CouncilSummary
		if err := yaml.Unmarshal(data, &sum); err != nil {
			continue
		}
		if sum.ID == "" {
			sum.ID = id
		}
		out = append(out, sum)
	}
	return out, nil
}

// CouncilView reads one stored council's metadata, brief and transcript.
func (s *Service) CouncilView(bookName, id string) (CouncilDetailView, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return CouncilDetailView{}, err
	}
	if id == "" || strings.Contains(id, "/") || strings.Contains(id, "..") {
		return CouncilDetailView{}, &UsageError{fmt.Sprintf("invalid council id %q", id)}
	}
	store := s.deps.Books(book)
	metaBytes, err := store.ReadFile("councils/" + id + "/council.yml")
	if err != nil {
		if os.IsNotExist(err) {
			return CouncilDetailView{}, &UsageError{fmt.Sprintf("no council named %q", id)}
		}
		return CouncilDetailView{}, err
	}
	var view CouncilDetailView
	if err := yaml.Unmarshal(metaBytes, &view.CouncilSummary); err != nil {
		return CouncilDetailView{}, fmt.Errorf("council %s metadata: %w", id, err)
	}
	if view.ID == "" {
		view.ID = id
	}
	if b, err := store.ReadFile("councils/" + id + "/brief.md"); err == nil {
		view.Brief = string(b)
	}
	if t, err := store.ReadFile("councils/" + id + "/transcript.md"); err == nil {
		view.Transcript = string(t)
	}
	return view, nil
}
