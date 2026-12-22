package catalog_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func TestPapers(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	book := add(t, s, axler())
	p := simpleBook("Sorting by Reversals", "computer-science", "algorithms")
	p.Paper = &catalog.Paper{Venue: "SODA", ArXiv: "0000.00000"}
	p.Copies = []catalog.Copy{{Format: catalog.FormatPDF, FilePath: "~/Papers/sorting.pdf"}}
	id := add(t, s, p)

	books, err := s.ListBooks(ctx, catalog.Filter{})
	if err != nil || len(books) != 1 {
		t.Fatalf("books = %+v %v", books, err)
	}
	papers, err := s.ListBooks(ctx, catalog.Filter{Kind: catalog.KindPaper})
	if err != nil || len(papers) != 1 || papers[0].Paper.Venue != "SODA" {
		t.Fatalf("papers = %+v %v", papers, err)
	}
	st, err := s.Stats(ctx)
	if err != nil || st.Books != 1 || st.Papers != 1 || st.ByArea["computer-science"] != 0 {
		t.Fatalf("stats = %+v %v", st, err)
	}
	// Search covers papers, and a book's neighbors do not include them.
	res, err := s.Search(ctx, catalog.SearchOptions{Query: "reversals"})
	if err != nil || len(res) != 1 || res[0].Book.ID != id {
		t.Fatalf("search = %+v %v", res, err)
	}
	related, err := s.RelatedBooks(ctx, book, 10)
	if err != nil || len(related) != 0 {
		t.Fatalf("related = %+v %v", related, err)
	}
	// A whole paper in a path opens at its first page.
	path, err := s.SavePath(ctx, catalog.PathInput{Title: "p", Steps: []catalog.StepInput{{Title: "s", Items: []catalog.ItemInput{{Book: id.String()}}}}})
	if err != nil || !path.Next.Paper || path.Next.PDFPage != 1 {
		t.Fatalf("path = %+v %v", path.Next, err)
	}

	// Scan looks in the extra folder too, naming files with its prefix.
	root, extra := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(extra, "new.pdf"), []byte("%PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := s.ScanLibrary(ctx, root, extra, filepath.Join(root, "absent"))
	if err != nil || len(rep.New) != 1 || rep.New[0].Path != filepath.Join(extra, "new.pdf") {
		t.Fatalf("scan = %+v %v", rep, err)
	}
}
