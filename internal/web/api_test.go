package web

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"novel-crew/internal/service"
)

func TestAPIEndpointsAndBasePath(t *testing.T) {
	f := setupWith(t, fake)
	srv, err := New(func() (*service.Service, error) { return f.svc, nil }, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// 1. GET /api/books (Asset Studio healthPath)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/books", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/books: status %d\n%s", rec.Code, rec.Body.String())
	}
	var booksResp struct {
		Books []struct {
			Name string `json:"name"`
		} `json:"books"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &booksResp); err != nil {
		t.Fatalf("decode /api/books: %v", err)
	}
	if len(booksResp.Books) == 0 || booksResp.Books[0].Name != "salt" {
		t.Fatalf("unexpected books: %+v", booksResp.Books)
	}

	// 2. GET /api/b/salt/entities?type=character&at=s01
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/b/salt/entities?type=character&at=s01", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/b/salt/entities: status %d\n%s", rec.Code, rec.Body.String())
	}
	var entResp struct {
		Book     string `json:"book"`
		Canon    string `json:"canon"`
		At       string `json:"at"`
		Entities []struct {
			ID    string `json:"id"`
			Type  string `json:"type"`
			State any    `json:"state"`
		} `json:"entities"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &entResp); err != nil {
		t.Fatalf("decode entities: %v", err)
	}
	if entResp.Book != "salt" || entResp.At != "s01" || len(entResp.Entities) == 0 {
		t.Fatalf("unexpected entities response: %+v", entResp)
	}
	if entResp.Entities[0].Type != "character" || entResp.Entities[0].State == nil {
		t.Errorf("expected character with derived state, got %+v", entResp.Entities[0])
	}

	// 3. GET /api/b/salt/councils (empty list)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/b/salt/councils", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"councils"`) {
		t.Fatalf("/api/b/salt/councils: status %d\n%s", rec.Code, rec.Body.String())
	}

	// 4. BasePath stripping + HTML attribute rewriting
	srv.BasePath = "/api/v1/p/demo/ext/novelist"
	bh := srv.Handler()
	rec = httptest.NewRecorder()
	bh.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/p/demo/ext/novelist/b/salt", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("prefixed /b/salt: status %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`href="/api/v1/p/demo/ext/novelist/static/style.css"`,
		`data-live="/api/v1/p/demo/ext/novelist/b/salt/live"`,
		`src="/api/v1/p/demo/ext/novelist/static/app.js"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("prefixed HTML lacks %q", want)
		}
	}

	// 5. X-Forwarded-Prefix when BasePath is empty
	srv.BasePath = ""
	xh := srv.Handler()
	req := httptest.NewRequest("GET", "/b/salt", nil)
	req.Header.Set("X-Forwarded-Prefix", "/ext/novelist/")
	rec = httptest.NewRecorder()
	xh.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `href="/ext/novelist/static/style.css"`) {
		t.Errorf("X-Forwarded-Prefix did not rewrite links: status %d", rec.Code)
	}
}
