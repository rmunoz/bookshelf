package lookup_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rmunoz/bookshelf/internal/lookup"
)

func TestISBN(t *testing.T) {
	ol := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("bibkeys") != "ISBN:9780387982595" {
			w.Write([]byte(`{}`))
			return
		}
		w.Write([]byte(`{"ISBN:9780387982595": {
			"title": "Linear Algebra Done Right", "authors": [{"name": "Sheldon Axler"}],
			"publishers": [{"name": "Springer"}], "publish_date": "July 1997", "number_of_pages": 251,
			"table_of_contents": [
				{"level": 0, "label": "1", "title": "Vector Spaces", "pagenum": "1"},
				{"level": 1, "label": "", "title": "Complex Numbers", "pagenum": "2"},
				{"level": 1, "label": "", "title": "Definition of Vector Space", "pagenum": "4"},
				{"level": 0, "label": "2", "title": "Finite-Dimensional Vector Spaces", "pagenum": "21"},
				{"level": 2, "label": "", "title": "Too deep", "pagenum": ""}
			]}}`))
	}))
	defer ol.Close()
	gb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"items":[{"volumeInfo":{"title":"ignored","language":"en","categories":["Mathematics"]}}]}`))
	}))
	defer gb.Close()

	c := lookup.New()
	c.OpenLibraryURL, c.GoogleBooksURL = ol.URL, gb.URL

	r, err := c.ISBN(t.Context(), "0-387-98259-0")
	if err != nil {
		t.Fatal(err)
	}
	b := r.Book
	if b.Title != "Linear Algebra Done Right" || b.PublishedYear != 1997 || b.ISBN13 != "9780387982595" || b.ISBN10 != "0387982590" || b.Language != "en" {
		t.Errorf("book: %+v", b)
	}
	if len(b.TOC) != 2 || len(b.TOC[0].Children) != 2 || b.TOC[0].Children[1].PageStart != 4 || len(b.TOC[1].Children) != 1 {
		t.Errorf("toc: %+v", b.TOC)
	}
	if len(r.Sources) != 2 {
		t.Errorf("sources: %v", r.Sources)
	}

	if _, err := c.ISBN(t.Context(), "9783031410253"); err == nil {
		// Google Books (fake) still answers; Open Library does not.
	} else if !errors.Is(err, lookup.ErrNotFound) {
		t.Errorf("unexpected error: %v", err)
	}
	if _, err := c.ISBN(t.Context(), "123"); err == nil {
		t.Error("invalid ISBN accepted")
	}
}
