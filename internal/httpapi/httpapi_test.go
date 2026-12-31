package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/httpapi"
	"github.com/rmunoz/bookshelf/internal/store"
)

func newServer(t *testing.T) (*httptest.Server, catalog.SaveResult) {
	t.Helper()
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc := catalog.New(st)
	if _, err := svc.AddTopic(ctx, catalog.Topic{Name: "Linear Algebra", Area: "mathematics"}); err != nil {
		t.Fatal(err)
	}
	res, err := svc.AddBook(ctx, catalog.Book{
		Title: "Linear Algebra Done Right", Authors: []catalog.Contributor{{Name: "Sheldon Axler"}},
		ISBN13: "9783031410253", Area: "mathematics", Topics: []string{"linear-algebra"},
		Copies: []catalog.Copy{{Format: catalog.FormatPDF, FilePath: "/home/me/secret/axler.pdf"}},
		TOC:    []catalog.TOCEntry{{Label: "6", Title: "Inner Product Spaces"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	static := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>bookshelf</title>")}}
	srv := httptest.NewServer(httpapi.Handler(svc, httpapi.Options{Static: static, Covers: true, CoverDir: t.TempDir()}))
	t.Cleanup(srv.Close)
	return srv, res
}

func TestPDFAndPageSearch(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc := catalog.New(st)
	root := t.TempDir()
	content := "%PDF-1.4\n" + strings.Repeat("x", 2000)
	if err := os.WriteFile(filepath.Join(root, "axler.pdf"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddTopic(ctx, catalog.Topic{Name: "Linear Algebra", Area: "mathematics"}); err != nil {
		t.Fatal(err)
	}
	add := func(title, isbn, file string) {
		t.Helper()
		if _, err := svc.AddBook(ctx, catalog.Book{
			Title: title, Authors: []catalog.Contributor{{Name: "A"}}, ISBN13: isbn, Area: "mathematics",
			Topics: []string{"linear-algebra"}, Copies: []catalog.Copy{{Format: catalog.FormatPDF, FilePath: file}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	add("Axler", "9783031410253", "axler.pdf")
	add("Gone", "9780306406157", "gone.pdf")
	add("Text", "9780131103627", "notes.txt")
	srv := httptest.NewServer(httpapi.Handler(svc, httpapi.Options{PDFRoot: root}))
	t.Cleanup(srv.Close)

	res, err := http.Get(srv.URL + "/api/books/9783031410253/pdf")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/pdf" || string(body) != content {
		t.Fatalf("pdf = %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/books/9783031410253/pdf", nil)
	req.Header.Set("Range", "bytes=0-7")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || string(body) != "%PDF-1.4" {
		t.Errorf("range = %d %q", res.StatusCode, body)
	}
	get(t, srv, "/api/books/9780306406157/pdf", 404) // file missing
	get(t, srv, "/api/books/9780131103627/pdf", 404) // not a PDF
	get(t, srv, "/api/books/nope/pdf", 404)

	get(t, srv, "/api/search/pages", 400)
	if out := get(t, srv, "/api/search/pages?q=anything", 200); !strings.Contains(out, `"count":0`) || !strings.Contains(out, `"pdf":true`) {
		t.Errorf("page search = %s", out)
	}
}

func get(t *testing.T, srv *httptest.Server, path string, wantCode int) string {
	t.Helper()
	res, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != wantCode {
		t.Fatalf("GET %s = %d, want %d: %s", path, res.StatusCode, wantCode, data)
	}
	return string(data)
}

func TestAPI(t *testing.T) {
	srv, res := newServer(t)

	var books struct {
		Count int                   `json:"count"`
		Books []catalog.BookSummary `json:"books"`
	}
	if err := json.Unmarshal([]byte(get(t, srv, "/api/books?area=mathematics", 200)), &books); err != nil {
		t.Fatal(err)
	}
	if books.Count != 1 || books.Books[0].ISBN13 != "9783031410253" {
		t.Fatalf("books = %+v", books)
	}

	body := get(t, srv, "/api/books/9783031410253", 200)
	if strings.Contains(body, "secret") {
		t.Error("book response leaks the local file path")
	}
	if !strings.Contains(body, "Inner Product Spaces") {
		t.Error("book response lacks the TOC")
	}

	get(t, srv, "/api/books/"+res.ID.String()+"/related", 200)
	if !strings.Contains(get(t, srv, "/api/search?q=inner+product", 200), `"count":1`) {
		t.Error("search did not find the TOC entry")
	}
	get(t, srv, "/api/search", 400)
	if !strings.Contains(get(t, srv, "/api/graph?mode=topics", 200), `"topic:linear-algebra"`) {
		t.Error("graph lacks the topic node")
	}
	get(t, srv, "/api/graph?book=nope", 404)
	get(t, srv, "/api/taxonomy", 200)
	get(t, srv, "/api/books/9783031410253/usage", 200)
	get(t, srv, "/api/reading", 200)
	get(t, srv, "/api/notes", 200)
	get(t, srv, "/api/followups", 200)
	get(t, srv, "/api/activity", 200)
	get(t, srv, "/api/stats", 200)
	if !strings.Contains(get(t, srv, "/api/config", 200), `"covers":true`) {
		t.Error("config lacks covers")
	}
	get(t, srv, "/api/books/doesnotexist", 404)
	get(t, srv, "/api/nothing", 404)
	if !strings.Contains(get(t, srv, "/", 200), "<title>bookshelf</title>") {
		t.Error("UI not served")
	}

	// Read-only: no write methods.
	resp, err := http.Post(srv.URL+"/api/books", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST /api/books = %d, want 405", resp.StatusCode)
	}
}
