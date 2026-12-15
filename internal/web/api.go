package web

import (
	"encoding/json"
	"errors"
	"net/http"

	"novel-crew/internal/canon"
	"novel-crew/internal/service"
)

func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func (s *Server) apiError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	var usage *service.UsageError
	switch {
	case errors.As(err, &usage):
		status = http.StatusNotFound
	case canon.IsReadError(err):
		status = http.StatusBadGateway
	}
	s.writeJSON(w, status, map[string]string{"error": err.Error()})
}

func (s *Server) apiBooks(w http.ResponseWriter, r *http.Request) {
	svc, err := s.load()
	if err != nil {
		s.apiError(w, err)
		return
	}
	books := svc.Books(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{"books": books})
}

func (s *Server) apiEntities(w http.ResponseWriter, r *http.Request) {
	svc, err := s.load()
	if err != nil {
		s.apiError(w, err)
		return
	}
	book := r.PathValue("book")
	q := r.URL.Query()
	rev := q.Get("rev")
	if rev == "" {
		rev = "HEAD"
	}
	res, err := svc.Entities(r.Context(), book, rev, q.Get("type"), q.Get("id"), q.Get("at"))
	if err != nil {
		s.apiError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, res)
}

func (s *Server) apiCouncils(w http.ResponseWriter, r *http.Request) {
	svc, err := s.load()
	if err != nil {
		s.apiError(w, err)
		return
	}
	book := r.PathValue("book")
	list, err := svc.Councils(book)
	if err != nil {
		s.apiError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"book": book, "councils": list})
}

func (s *Server) apiCouncilDetail(w http.ResponseWriter, r *http.Request) {
	svc, err := s.load()
	if err != nil {
		s.apiError(w, err)
		return
	}
	book, id := r.PathValue("book"), r.PathValue("id")
	view, err := svc.CouncilView(book, id)
	if err != nil {
		s.apiError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, view)
}
