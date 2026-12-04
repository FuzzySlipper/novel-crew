package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"novel-crew/internal/service"
)

// nameCookie keeps the name a person gave the pages, so what they save is
// recorded as theirs.
const nameCookie = "novelist_name"

func personName(r *http.Request) string {
	c, err := r.Cookie(nameCookie)
	if err != nil {
		return ""
	}
	name, err := url.QueryUnescape(c.Value)
	if err != nil {
		return ""
	}
	return cleanName(name)
}

func cleanName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if len(name) > 60 {
		name = name[:60]
	}
	return name
}

// setName remembers the person's name in their browser.
func (s *Server) setName(w http.ResponseWriter, r *http.Request) {
	if !s.posted(w, r) {
		return
	}
	name := cleanName(r.PostForm.Get("name"))
	c := &http.Cookie{Name: nameCookie, Value: url.QueryEscape(name), Path: "/", MaxAge: 400 * 24 * 3600, SameSite: http.SameSiteLaxMode, HttpOnly: true}
	if name == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
	back := r.PostForm.Get("back")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") {
		back = "/"
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book := r.PathValue("book")
	q := r.URL.Query()
	f := service.ActivityFilter{Actor: q.Get("actor"), Run: q.Get("run"), Scene: q.Get("scene"), Event: q.Get("event")}
	v, err := svc.Activity(r.Context(), book, f, 500)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "activity", page{Title: "Activity", Book: book, Live: true, Crumbs: bookCrumbs(book, Crumb{Text: "activity"}), Data: v})
}

// addNote saves a note left on the pages.
func (s *Server) addNote(w http.ResponseWriter, r *http.Request) {
	if !s.posted(w, r) {
		return
	}
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book := r.PathValue("book")
	f := r.PostForm
	n := service.Note{Kind: f.Get("kind"), Text: f.Get("text"), On: service.NoteOn{
		Run: f.Get("run"), Scene: f.Get("scene"), Passage: strings.TrimSpace(f.Get("passage")), Page: f.Get("page")}}
	saved, err := svc.AddNote(r.Context(), book, n)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	back := f.Get("back")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") {
		back = "/b/" + book
	}
	http.Redirect(w, r, back+"#"+saved.ID, http.StatusSeeOther)
}

// stop asks a run to stop before its next model call.
func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	if !s.posted(w, r) {
		return
	}
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book, run := r.PathValue("book"), r.PathValue("run")
	if _, err := svc.Stop(r.Context(), book, run); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/b/"+book+"/run/"+run, http.StatusSeeOther)
}

// live is a stream of server-sent events: one "change" whenever the book's
// activity log or canon HEAD changes, so an open page can redraw what it
// shows. The page fetches itself again; the stream carries no content.
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book := r.PathValue("book")
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming is not supported here", http.StatusInternalServerError)
		return
	}
	stamp, err := svc.Stamp(r.Context(), book)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	fmt.Fprintf(w, "retry: 3000\nevent: hello\ndata: %s\n\n", stamp)
	flusher.Flush()
	tick := time.NewTicker(s.poll)
	defer tick.Stop()
	quiet := 0
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
		// The configuration is read again, as on every request.
		if fresh, err := s.load(); err == nil {
			svc = fresh
		}
		now, err := svc.Stamp(r.Context(), book)
		if err != nil {
			continue
		}
		if now != stamp {
			stamp, quiet = now, 0
			fmt.Fprintf(w, "event: change\ndata: %s\n\n", stamp)
			flusher.Flush()
			continue
		}
		// A comment now and then keeps proxies from closing the stream.
		if quiet++; quiet%15 == 0 {
			fmt.Fprint(w, ": still here\n\n")
			flusher.Flush()
		}
	}
}
