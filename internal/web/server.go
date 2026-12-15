// Package web is novelist serve: pages that show a book's pipeline at work,
// over the same service the command uses, from any machine on the network.
// Agents do the work through the command; the pages show it as it happens
// and take only what a person decides: triage, notes, and stopping a run.
// The server has no state of its own.
package web

import (
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"novel-crew/internal/activity"
	"novel-crew/internal/canon"
	"novel-crew/internal/check"
	"novel-crew/internal/service"
	"novel-crew/internal/triage"
)

//go:embed templates/*.html static/*
var assets embed.FS

// Loader returns a service built from the current configuration. The server
// calls it on every request, so books added with novelist new appear without
// a restart.
type Loader func() (*service.Service, error)

// Server serves the pages.
type Server struct {
	load  Loader
	pages map[string]*template.Template
	log   *log.Logger
	// BasePath, when set, mounts the server under a URL prefix (e.g.
	// "/api/v1/p/demo/ext/novelist") for reverse-proxy embedding. When empty,
	// X-Forwarded-Prefix on incoming requests is honored.
	BasePath string
	// poll is how often a live page's stream looks for new work.
	poll time.Duration
}

// New parses the templates.
func New(load Loader, logger *log.Logger) (*Server, error) {
	s := &Server{load: load, pages: map[string]*template.Template{}, log: logger, poll: time.Second}
	names, err := fs.Glob(assets, "templates/*.html")
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		if strings.HasSuffix(n, "/layout.html") || strings.HasSuffix(n, "/board.html") {
			continue
		}
		t, err := template.New("layout.html").Funcs(funcs).ParseFS(assets, "templates/layout.html", "templates/board.html", n)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		s.pages[strings.TrimSuffix(strings.TrimPrefix(n, "templates/"), ".html")] = t
	}
	return s, nil
}

// Handler routes requests.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(assets, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /api/books", s.apiBooks)
	mux.HandleFunc("GET /api/b/{book}/entities", s.apiEntities)
	mux.HandleFunc("GET /api/b/{book}/councils", s.apiCouncils)
	mux.HandleFunc("GET /api/b/{book}/councils/{id}", s.apiCouncilDetail)
	mux.HandleFunc("GET /{$}", s.index)
	mux.HandleFunc("GET /b/{book}", s.book)
	mux.HandleFunc("GET /b/{book}/character/{id}", s.character)
	mux.HandleFunc("GET /b/{book}/story", s.story)
	mux.HandleFunc("GET /b/{book}/scene/{scene}", s.scene)
	mux.HandleFunc("GET /b/{book}/packet/{scene}", s.packet)
	mux.HandleFunc("GET /b/{book}/run/{run}", s.run)
	mux.HandleFunc("GET /b/{book}/run/{run}/scene/{scene}", s.runScene)
	mux.HandleFunc("POST /b/{book}/run/{run}/scene/{scene}/triage", s.saveTriage)
	mux.HandleFunc("GET /b/{book}/compare/{scene}", s.compare)
	mux.HandleFunc("GET /b/{book}/activity", s.activity)
	mux.HandleFunc("GET /b/{book}/live", s.live)
	mux.HandleFunc("POST /b/{book}/run/{run}/stop", s.stop)
	mux.HandleFunc("POST /b/{book}/notes", s.addNote)
	mux.HandleFunc("GET /b/{book}/questions", s.questions)
	mux.HandleFunc("GET /b/{book}/questions/{round}", s.round)
	mux.HandleFunc("POST /b/{book}/questions/{round}", s.answer)
	mux.HandleFunc("POST /b/{book}/involvement", s.setInvolvement)
	mux.HandleFunc("POST /name", s.setName)
	base := normalizeBasePath(s.BasePath)
	if base == "" {
		return mux
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == base {
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			mux.ServeHTTP(w, r2)
			return
		}
		if strings.HasPrefix(r.URL.Path, base+"/") {
			r2 := r.Clone(r.Context())
			r2.URL.Path = strings.TrimPrefix(r.URL.Path, base)
			mux.ServeHTTP(w, r2)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func normalizeBasePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return strings.TrimRight(p, "/")
}

func (s *Server) prefixFor(r *http.Request) string {
	if p := normalizeBasePath(s.BasePath); p != "" {
		return p
	}
	return normalizeBasePath(r.Header.Get("X-Forwarded-Prefix"))
}

func rewriteBaseHTML(html, prefix string) string {
	if prefix == "" {
		return html
	}
	for _, attr := range []string{`href="`, `src="`, `action="`, `data-live="`} {
		html = strings.ReplaceAll(html, attr+"/", attr+prefix+"/")
	}
	return html
}

func (s *Server) redirect(w http.ResponseWriter, r *http.Request, target string) {
	if prefix := s.prefixFor(r); prefix != "" && strings.HasPrefix(target, "/") && !strings.HasPrefix(target, prefix+"/") && target != prefix {
		target = prefix + target
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// Crumb is one step of the page's breadcrumb.
type Crumb struct {
	Text string
	URL  string
}

// page is what every template gets.
type page struct {
	Title  string
	Crumbs []Crumb
	Book   string
	Rev    string // the canon revision asked for: "worktree", "HEAD" or a commit
	// Live is set on pages that update themselves as work happens.
	Live bool
	// Name is the name the person gave the pages, if any.
	Name string
	Data any
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, p page) {
	p.Name = personName(r)
	t, ok := s.pages[name]
	if !ok {
		http.Error(w, "no page "+name, http.StatusInternalServerError)
		return
	}
	var buf strings.Builder
	if err := t.Execute(&buf, p); err != nil {
		s.log.Printf("render %s: %v", name, err)
		http.Error(w, "the page could not be drawn: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, rewriteBaseHTML(buf.String(), s.prefixFor(r)))
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	var usage *service.UsageError
	switch {
	case errors.As(err, &usage):
		status = http.StatusNotFound
	case canon.IsReadError(err):
		status = http.StatusBadGateway
	}
	w.WriteHeader(status)
	s.render(w, r, "error", page{Title: "Something went wrong", Data: err.Error()})
}

// svc builds the service for a request, recording what it does as done by
// the name the person gave the pages, else by "pages".
func (s *Server) svc(w http.ResponseWriter, r *http.Request) *service.Service {
	svc, err := s.load()
	if err != nil {
		s.fail(w, r, err)
		return nil
	}
	if name := personName(r); name != "" {
		return svc.WithActor(name)
	}
	return svc
}

func (s *Server) posted(w http.ResponseWriter, r *http.Request) bool {
	if !sameOrigin(r) {
		http.Error(w, "this can only be done from novelist's own pages", http.StatusForbidden)
		return false
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

// rev reads the canon revision a page asks for. Canon pages default to the
// working tree, since they are mostly for authoring.
func rev(r *http.Request) string {
	switch v := r.URL.Query().Get("rev"); v {
	case "", canon.Worktree:
		return canon.Worktree
	default:
		return v
	}
}

func bookCrumbs(book string, more ...Crumb) []Crumb {
	return append([]Crumb{{Text: book, URL: "/b/" + book}}, more...)
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	s.render(w, r, "index", page{Title: "Books", Live: false, Data: svc.Books(r.Context())})
}

func (s *Server) book(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book := r.PathValue("book")
	v, err := svc.CanonView(r.Context(), book, "HEAD")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	act, err := svc.Activity(r.Context(), book, service.ActivityFilter{}, 15)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := bookPage{CanonView: v, Activity: act, Order: r.URL.Query().Get("order")}
	if data.Notes, err = svc.Notes(book, service.NoteFilter{Open: true}); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Involvement, err = svc.Involvement(book); err != nil {
		s.fail(w, r, err)
		return
	}
	waiting, err := svc.Rounds(book, service.RoundFilter{State: service.RoundWaiting})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for i := range waiting {
		if waiting[i].Interview != "" {
			data.Interview = &waiting[i]
		} else {
			data.Waiting = append(data.Waiting, waiting[i])
		}
	}
	if pv, err := svc.Pipeline(r.Context(), book); err != nil {
		data.PipelineError = err.Error()
	} else {
		if data.Order == "story" {
			sort.SliceStable(pv.Rows, func(i, j int) bool {
				a, b := pv.Rows[i].Story, pv.Rows[j].Story
				if a == 0 || b == 0 {
					return a != 0 && b == 0
				}
				return a < b
			})
		}
		data.Pipeline = pv
	}
	s.render(w, r, "book", page{Title: book, Book: book, Rev: rev(r), Live: true, Crumbs: bookCrumbs(book), Data: data})
}

func (s *Server) character(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book, id := r.PathValue("book"), r.PathValue("id")
	v, err := svc.CharacterView(r.Context(), book, rev(r), id, r.URL.Query().Get("at"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	notes, err := svc.Notes(book, service.NoteFilter{On: id})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "character", page{Title: v.Character.Title, Book: book, Rev: rev(r), Crumbs: bookCrumbs(book, Crumb{Text: v.Character.Title}), Data: characterPage{CharacterView: v, Notes: notes}})
}

func (s *Server) packet(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book, scene := r.PathValue("book"), r.PathValue("scene")
	v, err := svc.PacketView(r.Context(), book, rev(r), scene)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "packet", page{Title: "Packet for " + scene, Book: book, Rev: rev(r), Crumbs: bookCrumbs(book, Crumb{Text: "packet " + scene}), Data: v})
}

func (s *Server) story(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book := r.PathValue("book")
	v, err := svc.CanonView(r.Context(), book, rev(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "story", page{Title: "The story", Book: book, Rev: rev(r), Crumbs: bookCrumbs(book, Crumb{Text: "the story"}), Data: v})
}

func (s *Server) scene(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book, scene := r.PathValue("book"), r.PathValue("scene")
	v, err := svc.SceneView(r.Context(), book, scene)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "scene", page{Title: v.Scene.Title, Book: book, Live: true, Crumbs: bookCrumbs(book, Crumb{Text: v.Scene.Title}), Data: v})
}

type bookPage struct {
	service.CanonView
	Activity      service.ActivityView
	Pipeline      service.PipelineView
	PipelineError string
	Order         string // reading (default) or story
	Notes         []service.Note
	// Interview is the interview while it waits; Waiting are the other
	// rounds with questions not yet answered.
	Interview   *service.Round
	Waiting     []service.Round
	Involvement service.Involvement
}

type runPage struct {
	Report  any
	Against any
	Runs    []service.RunSummary
	Run     string
	Other   string
	// Activity is the run's own activity; Working the operations still
	// working on it; Stop the request to stop it, if one is waiting.
	Activity service.ActivityView
	Working  []activity.Op
	Stop     *service.StopRequest
}

func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book, run, against := r.PathValue("book"), r.PathValue("run"), r.URL.Query().Get("against")
	rep, other, err := svc.ReportView(r.Context(), book, run, against)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	runs, _ := svc.Runs(book)
	data := runPage{Report: rep, Runs: runs, Run: run, Other: against}
	if data.Activity, err = svc.Activity(r.Context(), book, service.ActivityFilter{Run: run}, 30); err != nil {
		s.fail(w, r, err)
		return
	}
	for _, op := range data.Activity.Now {
		if slices.Contains(op.Runs, run) {
			data.Working = append(data.Working, op)
		}
	}
	if req, ok := svc.StopAsked(book, run); ok {
		data.Stop = &req
	}
	if other != nil {
		data.Against = *other
	}
	s.render(w, r, "run", page{Title: "Run " + run, Book: book, Live: true, Crumbs: bookCrumbs(book, Crumb{Text: "run " + run}), Data: data})
}

// Item is one finding, invention or mark, with whether its passage was found
// in the prose.
type Item struct {
	ID      string
	Kind    string // finding, invention or mark
	Class   string
	Found   bool
	Finding *check.Finding
	Inv     any
	Mark    *check.Mark
	Verdict triage.Verdict
}

type characterPage struct {
	service.CharacterView
	Notes []service.Note
}

type runScenePage struct {
	Notes    []service.Note
	View     service.RunSceneView
	Prose    template.HTML
	Findings []Item
	Inventor []Item
	Marks    []Item
	Saved    bool
	Problems []string
	Verdicts []string
}

// annotate locates every passage in the prose and builds the highlighted
// text and the side lists.
func annotate(v service.RunSceneView, notes []service.Note) runScenePage {
	p := runScenePage{View: v, Notes: notes, Verdicts: []string{triage.CanonFix, triage.Latitude, triage.Packet, triage.Prompt}}
	var spans []Span
	add := func(passage, class, label, target string) bool {
		if passage == "" {
			return false
		}
		a, b, ok := Locate(v.Prose, passage)
		if ok {
			spans = append(spans, Span{Start: a, End: b, Class: class, Label: label, Target: target})
		}
		return ok
	}
	for i := range v.Findings {
		f := &v.Findings[i]
		class := "f-" + f.Severity
		if f.Dropped {
			class = "f-dropped"
		}
		found := !f.Dropped && add(f.Passage, class, f.ID+": "+f.Rule, f.ID)
		p.Findings = append(p.Findings, Item{ID: f.ID, Kind: "finding", Class: class, Found: found, Finding: f})
	}
	for _, inv := range v.Inventions {
		found := add(inv.Passage, "inv", inv.ID+": "+inv.What, inv.ID)
		p.Inventor = append(p.Inventor, Item{ID: inv.ID, Kind: "invention", Class: "inv", Found: found, Inv: inv, Verdict: v.Triage[inv.ID]})
	}
	if v.Polish != nil {
		for i := range v.Polish.Marks {
			m := &v.Polish.Marks[i]
			id := fmt.Sprintf("mark-%d", i+1)
			found := add(m.Passage, "mark", m.Tic, id)
			p.Marks = append(p.Marks, Item{ID: id, Kind: "mark", Class: "mark", Found: found, Mark: m})
		}
	}
	for _, n := range notes {
		if n.On.Passage != "" {
			add(n.On.Passage, "note", n.Kind+": "+n.Text, n.ID)
		}
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	p.Prose = Highlight(v.Prose, spans)
	return p
}

func (s *Server) runScene(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book, run, scene := r.PathValue("book"), r.PathValue("run"), r.PathValue("scene")
	v, err := svc.RunScene(r.Context(), book, run, scene)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	notes, err := svc.Notes(book, service.NoteFilter{Run: run, On: scene})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := annotate(v, notes)
	data.Saved = r.URL.Query().Get("saved") == "1"
	data.Problems = v.TriageProblems
	s.render(w, r, "runscene", page{Title: scene + " in run " + run, Book: book, Live: !v.Written,
		Crumbs: bookCrumbs(book, Crumb{Text: "run " + run, URL: "/b/" + book + "/run/" + run}, Crumb{Text: scene}), Data: data})
}

// sameOrigin refuses a form posted from another site.
func sameOrigin(r *http.Request) bool {
	for _, h := range []string{"Origin", "Referer"} {
		if v := r.Header.Get(h); v != "" {
			u, err := url.Parse(v)
			return err == nil && u.Host == r.Host
		}
	}
	return true
}

func (s *Server) saveTriage(w http.ResponseWriter, r *http.Request) {
	if !s.posted(w, r) {
		return
	}
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book, run, scene := r.PathValue("book"), r.PathValue("run"), r.PathValue("scene")
	f := triage.File{}
	by := strings.TrimSpace(r.PostForm.Get("by"))
	for key, vals := range r.PostForm {
		id, ok := strings.CutPrefix(key, "verdict.")
		if !ok || len(vals) == 0 {
			continue
		}
		v := triage.Verdict{
			Verdict:    vals[0],
			Latitude:   r.PostForm.Get("latitude." + id),
			Commit:     r.PostForm.Get("commit." + id),
			By:         r.PostForm.Get("by." + id),
			ProposedBy: r.PostForm.Get("proposed_by." + id),
		}
		if strings.TrimSpace(v.By) == "" {
			v.By = by
		}
		f[id] = v
	}
	if _, err := svc.SaveTriage(r.Context(), book, run, scene, f); err != nil {
		s.fail(w, r, err)
		return
	}
	s.redirect(w, r, fmt.Sprintf("/b/%s/run/%s/scene/%s?saved=1#inventions", book, run, scene))
}

type comparePage struct {
	Scene string
	Runs  []service.RunSummary
	A, B  *runScenePage
	AID   string
	BID   string
}

func (s *Server) compare(w http.ResponseWriter, r *http.Request) {
	svc := s.svc(w, r)
	if svc == nil {
		return
	}
	book, scene := r.PathValue("book"), r.PathValue("scene")
	runs, err := svc.Runs(book)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := comparePage{Scene: scene, Runs: runs, AID: r.URL.Query().Get("a"), BID: r.URL.Query().Get("b")}
	for _, side := range []struct {
		id   string
		into **runScenePage
	}{{data.AID, &data.A}, {data.BID, &data.B}} {
		if side.id == "" {
			continue
		}
		v, err := svc.RunScene(r.Context(), book, side.id, scene)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		a := annotate(v, nil)
		*side.into = &a
	}
	s.render(w, r, "compare", page{Title: "Compare " + scene, Book: book, Crumbs: bookCrumbs(book, Crumb{Text: "compare " + scene}), Data: data})
}
