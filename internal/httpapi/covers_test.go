package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/httpapi"
	"github.com/rmunoz/bookshelf/internal/store"
)

// jpeg is the smallest prefix http.DetectContentType accepts as image/jpeg.
var jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0}

func TestCoverCache(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/9783031410253-M.jpg" {
			w.Write(jpeg)
			return
		}
		http.NotFound(w, r)
	}))
	defer upstream.Close()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	dir := t.TempDir()
	srv := httptest.NewServer(httpapi.Handler(catalog.New(st), httpapi.Options{
		Static: fstest.MapFS{}, Covers: true, CoverDir: dir, CoverURL: upstream.URL,
	}))
	defer srv.Close()

	for range 3 {
		get(t, srv, "/api/covers/9783031410253", http.StatusOK)
	}
	if hits.Load() != 1 {
		t.Fatalf("upstream hit %d times, want 1", hits.Load())
	}
	if _, err := os.Stat(filepath.Join(dir, "9783031410253-M.jpg")); err != nil {
		t.Fatal(err)
	}

	// A missing cover is remembered too.
	for range 2 {
		get(t, srv, "/api/covers/9780000000002", http.StatusNotFound)
	}
	if hits.Load() != 2 {
		t.Fatalf("upstream hit %d times, want 2", hits.Load())
	}

	get(t, srv, "/api/covers/not-an-isbn", http.StatusBadRequest)
	get(t, srv, "/api/covers/9783031410253?size=XL", http.StatusBadRequest)
}
