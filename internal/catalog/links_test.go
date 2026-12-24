package catalog_test

import (
	"testing"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func TestChapterLinks(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	ax := add(t, s, axler())
	kr := add(t, s, kreyszig())
	from, err := s.GetBook(ctx, ax)
	if err != nil {
		t.Fatal(err)
	}
	to, err := s.GetBook(ctx, kr)
	if err != nil {
		t.Fatal(err)
	}
	a, b := from.TOC[0], to.TOC[0]

	if err := s.LinkChapters(ctx, ax, catalog.RelCompanion, kr, "", "", "why"); err == nil {
		t.Error("a link without chapters was accepted")
	}
	if err := s.LinkChapters(ctx, ax, catalog.RelCompanion, kr, a.Title, "nope", "why"); err == nil {
		t.Error("an unknown chapter was accepted")
	}
	if err := s.Relate(ctx, ax, catalog.RelCompanion, kr, "whole books"); err != nil {
		t.Fatal(err)
	}
	for _, note := range []string{"first", "second"} {
		if err := s.LinkChapters(ctx, ax, catalog.RelCompanion, kr, a.Title, b.Title, note); err != nil {
			t.Fatal(err)
		}
	}

	check := func(s *catalog.Service) {
		t.Helper()
		links, err := s.BookLinks(ctx, kr)
		if err != nil {
			t.Fatal(err)
		}
		if len(links) != 1 {
			t.Fatalf("links = %+v", links)
		}
		l := links[0]
		if !l.Incoming || l.Note != "second" || l.Entry == nil || l.Entry.ID != b.ID || l.OtherEntry == nil || l.OtherEntry.ID != a.ID || l.Read {
			t.Errorf("link = %+v", l)
		}
	}
	check(s)

	// Saving the book again, and export/import, keep the link.
	cur, err := s.GetBook(ctx, ax)
	if err != nil {
		t.Fatal(err)
	}
	if cur.Relations[0].Note != "whole books" || len(cur.Relations[0].Links) != 1 {
		t.Fatalf("relations = %+v", cur.Relations)
	}
	if _, err := s.UpdateBook(ctx, cur); err != nil {
		t.Fatal(err)
	}
	check(s)
	x, err := s.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	restored := newService(t)
	if _, err := restored.Import(ctx, x); err != nil {
		t.Fatal(err)
	}
	check(restored)

	// Reading the other side shows.
	if _, err := s.MarkProgress(ctx, ax, catalog.ProgressMark{Entries: []string{a.ID.String()}, State: catalog.ProgressDone}); err != nil {
		t.Fatal(err)
	}
	links, err := s.BookLinks(ctx, kr)
	if err != nil || !links[0].Read {
		t.Errorf("read = %+v, %v", links, err)
	}

	if err := s.Unrelate(ctx, ax, catalog.RelCompanion, kr); err != nil {
		t.Fatal(err)
	}
	if links, err := s.BookLinks(ctx, kr); err != nil || len(links) != 0 {
		t.Errorf("links after unrelate = %+v, %v", links, err)
	}
}
