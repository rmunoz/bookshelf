package catalog_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

// fakePages returns the pages configured per file name.
func fakePages(pages map[string][]string) (catalog.PDFTextExtractor, *int) {
	calls := new(int)
	return func(_ context.Context, path string) ([]string, error) {
		*calls++
		return pages[filepath.Base(path)], nil
	}, calls
}

func writePDF(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("%PDF-1.7 "+content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestScanLibrary(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	root := t.TempDir()
	writePDF(t, filepath.Join(root, "axler.pdf"), "axler")
	writePDF(t, filepath.Join(root, "crypto", "new.PDF"), "new")
	writePDF(t, filepath.Join(root, ".hidden", "skip.pdf"), "skip")

	b := axler()
	b.Copies = []catalog.Copy{{Format: catalog.FormatPDF, FilePath: "axler.pdf"}}
	id := add(t, s, b)
	k := kreyszig()
	k.Copies = []catalog.Copy{{Format: catalog.FormatPDF, FilePath: "gone.pdf"}}
	kid := add(t, s, k)

	if _, err := s.ScanLibrary(ctx, ""); err == nil {
		t.Error("empty pdf_root accepted")
	}
	rep, err := s.ScanLibrary(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Files != 2 || rep.Registered != 1 || len(rep.New) != 1 || rep.New[0].Path != filepath.Join("crypto", "new.PDF") {
		t.Errorf("scan = %+v", rep)
	}
	if len(rep.Missing) != 1 || rep.Missing[0].ID != kid || len(rep.Unindexed) != 1 || rep.Unindexed[0].ID != id {
		t.Errorf("missing/unindexed = %+v / %+v", rep.Missing, rep.Unindexed)
	}

	// Index the missing book's file, then move it: the scan finds it by content.
	writePDF(t, filepath.Join(root, "gone.pdf"), "kreyszig")
	ex, _ := fakePages(map[string][]string{"axler.pdf": {"a"}, "gone.pdf": {"k"}})
	s.SetPDFExtractor(ex)
	if _, err := s.IndexPages(ctx, root, catalog.IndexOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "gone.pdf"), filepath.Join(root, "moved.pdf")); err != nil {
		t.Fatal(err)
	}
	rep, err = s.ScanLibrary(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Moved) != 1 || rep.Moved[0].Book.ID != kid || rep.Moved[0].To != "moved.pdf" || len(rep.Missing) != 0 {
		t.Errorf("moved = %+v missing = %+v", rep.Moved, rep.Missing)
	}
	for _, n := range rep.New {
		if n.Path == "moved.pdf" {
			t.Error("moved file reported as new")
		}
	}
}

func TestIndexAndSearchPages(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	root := t.TempDir()
	writePDF(t, filepath.Join(root, "axler.pdf"), "v1")
	writePDF(t, filepath.Join(root, "scan.pdf"), "scanned")

	b := axler()
	off := 14
	b.Copies = []catalog.Copy{{Format: catalog.FormatPhysical}, {Format: catalog.FormatPDF, FilePath: "axler.pdf", PageOffset: &off}}
	b.TOC[0].Children[1].PageStart = 12
	b.TOC[0].Children[0].PageStart = 2
	b.TOC[1].PageStart = 181
	id := add(t, s, b)
	k := kreyszig()
	k.Copies = []catalog.Copy{{Format: catalog.FormatPDF, FilePath: "scan.pdf"}}
	add(t, s, k)

	long := strings.Repeat("filler words here ", 30)
	ex, calls := fakePages(map[string][]string{
		"axler.pdf": {long, long, long, long, long, long, long, long, long, long, long, long, long, long,
			long, "The spectral theorem for self-adjoint operators appears here. " + long},
		"scan.pdf": {"", "x", ""},
	})
	s.SetPDFExtractor(ex)

	st, err := s.IndexPages(ctx, root, catalog.IndexOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Books != 2 || st.Indexed != 2 || len(st.NoText) != 1 || len(st.Failed) != 0 {
		t.Fatalf("stats = %+v", st)
	}
	// Page 16 = printed page 2: section 1A.
	res, err := s.SearchPages(ctx, catalog.PageSearchOptions{Query: "spectral theorem"})
	if err != nil || len(res) != 1 || res[0].Book.ID != id || len(res[0].Pages) != 1 {
		t.Fatalf("search = %+v %v", res, err)
	}
	p := res[0].Pages[0]
	if p.PDFPage != 16 || p.PrintedPage != 2 || !strings.Contains(p.Snippet, "[spectral]") || p.Section == "" {
		t.Errorf("page hit = %+v", p)
	}
	if res, _ := s.SearchPages(ctx, catalog.PageSearchOptions{Query: "spectral", Book: "no-such"}); res != nil {
		t.Error("unknown book accepted")
	}
	if res, err := s.SearchPages(ctx, catalog.PageSearchOptions{Query: "spectral", Filter: catalog.Filter{Area: "computer-science"}}); err != nil || len(res) != 0 {
		t.Errorf("filtered search = %+v %v", res, err)
	}

	// Unchanged files are skipped; a changed file or --force re-extracts.
	n := *calls
	st, _ = s.IndexPages(ctx, root, catalog.IndexOptions{}, nil)
	if st.Unchanged != 2 || st.Indexed != 0 || *calls != n {
		t.Errorf("rerun = %+v (extractor calls %d→%d)", st, n, *calls)
	}
	writePDF(t, filepath.Join(root, "axler.pdf"), "v2")
	st, _ = s.IndexPages(ctx, root, catalog.IndexOptions{}, nil)
	if st.Indexed != 1 || st.Unchanged != 1 {
		t.Errorf("changed file = %+v", st)
	}
	st, _ = s.IndexPages(ctx, root, catalog.IndexOptions{Force: true, Book: id.String()}, nil)
	if st.Indexed != 1 || st.Books != 1 {
		t.Errorf("force one = %+v", st)
	}

	// A book that loses its PDF copy leaves the index.
	got, _ := s.GetBook(ctx, id)
	got.Copies = []catalog.Copy{{Format: catalog.FormatPhysical}}
	if _, err := s.UpdateBook(ctx, got); err != nil {
		t.Fatal(err)
	}
	st, _ = s.IndexPages(ctx, root, catalog.IndexOptions{}, nil)
	if st.Removed != 1 {
		t.Errorf("removed = %+v", st)
	}
	if res, _ := s.SearchPages(ctx, catalog.PageSearchOptions{Query: "spectral"}); len(res) != 0 {
		t.Errorf("pages of a book without PDF still searchable: %+v", res)
	}
}
