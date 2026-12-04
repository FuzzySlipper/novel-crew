package web

import (
	"net/http"
	"net/url"
	"strings"

	"novel-crew/internal/service"
)

func (s *Server) questions(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book := r.PathValue("book")
	rounds, err := svc.Rounds(book, service.RoundFilter{})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	inv, err := svc.Involvement(book)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "questions", page{Title: "Questions", Book: book, Live: true, Crumbs: bookCrumbs(book, Crumb{Text: "questions"}),
		Data: questionsPage{Rounds: rounds, Involvement: inv}})
}

type questionsPage struct {
	Rounds      []service.Round
	Involvement service.Involvement
}

// setInvolvement saves how involved the people on a book want to be.
func (s *Server) setInvolvement(w http.ResponseWriter, r *http.Request) {
	if !s.posted(w, r) {
		return
	}
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book := r.PathValue("book")
	if _, err := svc.SetInvolvement(r.Context(), book, r.PostForm.Get("level")); err != nil {
		s.fail(w, r, err)
		return
	}
	back := r.PostForm.Get("back")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") {
		back = "/b/" + book
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// roundPage is one round, and for a round in sections, the section shown.
type roundPage struct {
	service.Round
	Section string
	// Shown are the questions on the page: the section's, or all of them.
	Shown []service.Question
	// Next is the section after this one that still has questions waiting,
	// else the next section.
	Next string
	// Saved is set just after answers were saved.
	Saved bool
}

// SectionWaiting counts a section's questions with no answer yet.
func (p roundPage) SectionWaiting(section string) int {
	n := 0
	for _, q := range p.Questions {
		if q.Section == section && q.Answer == nil {
			n++
		}
	}
	return n
}

func (s *Server) round(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book := r.PathValue("book")
	rd, err := svc.Round(book, r.PathValue("round"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := roundPage{Round: rd, Saved: r.URL.Query().Has("saved")}
	sections := rd.Sections()
	if len(sections) == 0 {
		p.Shown = rd.Questions
	} else {
		p.Section = r.URL.Query().Get("section")
		if !contains(sections, p.Section) {
			// The first section with a question waiting, else the first.
			p.Section = sections[0]
			for _, sec := range sections {
				if p.SectionWaiting(sec) > 0 {
					p.Section = sec
					break
				}
			}
		}
		for _, q := range rd.Questions {
			if q.Section == p.Section {
				p.Shown = append(p.Shown, q)
			}
		}
		at := indexOf(sections, p.Section)
		for _, sec := range append(sections[at+1:], sections[:at]...) {
			if p.SectionWaiting(sec) > 0 {
				p.Next = sec
				break
			}
		}
		if p.Next == "" && at+1 < len(sections) {
			p.Next = sections[at+1]
		}
	}
	s.render(w, r, "round", page{Title: rd.Title, Book: book, Live: true,
		Crumbs: bookCrumbs(book, Crumb{Text: "questions", URL: "/b/" + book + "/questions"}, Crumb{Text: rd.ID}), Data: p})
}

// answer saves the answers to the questions a form showed. A question the
// form left empty is left unanswered.
func (s *Server) answer(w http.ResponseWriter, r *http.Request) {
	if !s.posted(w, r) {
		return
	}
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book, id := r.PathValue("book"), r.PathValue("round")
	f := r.PostForm
	answers := map[string]service.Answer{}
	for _, q := range f["q"] {
		answers[q] = service.Answer{Choice: f["choice-"+q], Text: f.Get("text-" + q), Passed: f.Get("pass-"+q) != ""}
	}
	if _, err := svc.Answer(r.Context(), book, id, answers); err != nil {
		s.fail(w, r, err)
		return
	}
	to := "/b/" + book + "/questions/" + id + "?saved"
	if next := f.Get("next"); next != "" && f.Get("go") == "next" {
		to += "&section=" + url.QueryEscape(next)
	} else if sec := f.Get("section"); sec != "" {
		to += "&section=" + url.QueryEscape(sec)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func contains(list []string, s string) bool { return indexOf(list, s) >= 0 }

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}
