package catalog_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func TestLocateInPDF(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "axler.pdf"), []byte("%PDF-1.7"), 0o600); err != nil {
		t.Fatal(err)
	}

	b := axler()
	off := 14
	b.Copies = []catalog.Copy{{Format: catalog.FormatPhysical}, {Format: catalog.FormatPDF, FilePath: "axler.pdf", PageOffset: &off}}
	b.TOC[1].PageStart = 181
	b.TOC[0].Children[1].PageStart = 12
	b.TOC[0].Children[0].PageStart = 2
	id := add(t, s, b)
	got, _ := s.GetBook(ctx, id)
	if got.Copies[1].PageOffset == nil || *got.Copies[1].PageOffset != 14 {
		t.Fatalf("page offset not stored: %+v", got.Copies)
	}

	loc, err := s.LocateInPDF(ctx, id.String(), "1B", dir)
	if err != nil {
		t.Fatal(err)
	}
	// 1B starts on p. 12 and ends before chapter 6 (p. 181).
	if !loc.Found || loc.Path != filepath.Join(dir, "axler.pdf") || loc.PageStart != 12 || loc.PageEnd != 180 || loc.PDFStart != 26 || loc.PDFEnd != 194 {
		t.Fatalf("location = %+v", loc)
	}
	loc, err = s.LocateInPDF(ctx, id.String(), "1A", dir)
	if err != nil || loc.PageEnd != 11 {
		t.Fatalf("1A = %+v %v", loc, err)
	}

	// Unknown offset: printed pages and a hint.
	got.Copies[1].PageOffset = nil
	if _, err := s.UpdateBook(ctx, got); err != nil {
		t.Fatal(err)
	}
	loc, err = s.LocateInPDF(ctx, id.String(), "Inner Product Spaces", dir)
	if err != nil || loc.PageStart != 181 || loc.PDFStart != 0 || loc.Hint == "" {
		t.Fatalf("no offset = %+v %v", loc, err)
	}

	if _, err := s.LocateInPDF(ctx, id.String(), "9.9", dir); err == nil {
		t.Error("unknown entry accepted")
	}
	k := add(t, s, kreyszig())
	if _, err := s.LocateInPDF(ctx, k.String(), "", dir); !errors.Is(err, catalog.ErrNoPDF) {
		t.Errorf("physical-only book: %v", err)
	}
}
