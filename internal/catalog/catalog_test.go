package catalog_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/store"
)

func newService(t *testing.T) *catalog.Service {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return catalog.New(st)
}

func seedTopics(t *testing.T, s *catalog.Service) {
	t.Helper()
	for _, tp := range []catalog.Topic{
		{Name: "Linear Algebra", Area: "mathematics"},
		{Name: "Analysis", Area: "mathematics"},
		{Name: "Functional Analysis", Area: "mathematics", Parent: "analysis"},
		{Name: "Algorithms", Area: "computer-science"},
	} {
		if _, err := s.AddTopic(t.Context(), tp); err != nil {
			t.Fatal(err)
		}
	}
}

func axler() catalog.Book {
	return catalog.Book{
		Title:   "Linear Algebra Done Right",
		Edition: "4th",
		Authors: []catalog.Contributor{{Name: "Sheldon Axler"}},
		ISBN13:  "978-3-031-41025-3",
		Area:    "mathematics",
		Topics:  []string{"linear-algebra"},
		Level:   catalog.LevelIntroductory,
		Copies:  []catalog.Copy{{Format: catalog.FormatPhysical}, {Format: catalog.FormatPDF, FilePath: "~/Books/axler.pdf"}},
		TOC: []catalog.TOCEntry{
			{Label: "1", Title: "Vector Spaces", PageStart: 1, Children: []catalog.TOCEntry{
				{Label: "1A", Title: "R^n and C^n"},
				{Label: "1B", Title: "Definition of Vector Space"},
			}},
			{Label: "6", Title: "Inner Product Spaces", Children: []catalog.TOCEntry{
				{Label: "6A", Title: "Inner Products and Norms"},
				{Label: "6B", Title: "Orthonormal Bases"},
			}},
		},
	}
}

func kreyszig() catalog.Book {
	return catalog.Book{
		Title:   "Introductory Functional Analysis with Applications",
		Authors: []catalog.Contributor{{Name: "Erwin Kreyszig"}},
		Area:    "mathematics",
		Topics:  []string{"functional-analysis", "linear-algebra"},
		Level:   catalog.LevelIntermediate,
		Copies:  []catalog.Copy{{Format: catalog.FormatPhysical}},
		TOC: []catalog.TOCEntry{
			{Label: "3", Title: "Inner Product Spaces. Hilbert Spaces", Children: []catalog.TOCEntry{
				{Label: "3.1", Title: "Inner Product Space. Hilbert Space"},
				{Label: "3.4", Title: "Total Orthonormal Sets and Sequences"},
			}},
		},
	}
}

func TestAddAndGetBook(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)

	res, err := s.AddBook(ctx, axler())
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.GetBook(ctx, res.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b.ISBN13 != "9783031410253" {
		t.Errorf("isbn not normalized: %q", b.ISBN13)
	}
	if b.PrimaryTopic != "linear-algebra" {
		t.Errorf("primary topic = %q", b.PrimaryTopic)
	}
	if len(b.TOC) != 2 || len(b.TOC[1].Children) != 2 || b.TOC[1].Children[1].Title != "Orthonormal Bases" {
		t.Fatalf("toc not round-tripped: %+v", b.TOC)
	}
	if b.TOC[0].Kind != "chapter" || b.TOC[0].Children[0].Kind != "section" {
		t.Errorf("default kinds: %q %q", b.TOC[0].Kind, b.TOC[0].Children[0].Kind)
	}
	if len(b.Copies) != 2 {
		t.Errorf("copies = %d", len(b.Copies))
	}

	for _, ref := range []string{res.ID.String(), "978-3-031-41025-3", catalog.ShortID(res.ID)} {
		if got, err := s.FindBook(ctx, ref); err != nil || got.ID != res.ID {
			t.Errorf("FindBook(%q) = %v, %v", ref, got.ID, err)
		}
	}
}

func TestValidation(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)

	bad := axler()
	bad.Area = "astrology"
	bad.Topics = []string{"nope"}
	bad.ISBN13 = "9783031410254"
	bad.Level = "easy"
	_, err := s.AddBook(ctx, bad)
	var ve *catalog.ValidationError
	if !errors.As(err, &ve) || len(ve.Problems) != 4 {
		t.Fatalf("want 4 problems, got %v", err)
	}

	if _, err := s.AddBook(ctx, axler()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddBook(ctx, axler()); !errors.As(err, &ve) {
		t.Fatalf("duplicate ISBN accepted: %v", err)
	}
}

func TestSearch(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	a, _ := s.AddBook(ctx, axler())
	k, err := s.AddBook(ctx, kreyszig())
	if err != nil {
		t.Fatal(err)
	}

	res, err := s.Search(ctx, catalog.SearchOptions{Query: "hilbert space"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Book.ID != k.ID {
		t.Fatalf("hilbert space: %+v", res)
	}
	if !slices.ContainsFunc(res[0].Entries, func(e catalog.EntryHit) bool {
		return e.Label == "3.1" && slices.Equal(e.Path, []string{"3 Inner Product Spaces. Hilbert Spaces"})
	}) {
		t.Errorf("entry hits: %+v", res[0].Entries)
	}

	res, err = s.Search(ctx, catalog.SearchOptions{Query: `"inner product" OR orthonormal`})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 {
		t.Fatalf("want both books, got %d", len(res))
	}

	res, err = s.Search(ctx, catalog.SearchOptions{Query: "orthonormal", Filter: catalog.Filter{Level: catalog.LevelIntroductory}})
	if err != nil || len(res) != 1 || res[0].Book.ID != a.ID {
		t.Fatalf("filtered search: %+v %v", res, err)
	}

	// Words not found together fall back to any of them.
	res, err = s.Search(ctx, catalog.SearchOptions{Query: "kreyszig axler"})
	if err != nil || len(res) != 2 {
		t.Fatalf("fallback: %d %v", len(res), err)
	}

	// Broken FTS syntax does not error.
	if _, err := s.Search(ctx, catalog.SearchOptions{Query: `"unbalanced OR (`}); err != nil {
		t.Fatal(err)
	}
}

func TestListFilters(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	s.AddBook(ctx, axler())
	s.AddBook(ctx, kreyszig())

	got, err := s.ListBooks(ctx, catalog.Filter{Topic: "analysis"})
	if err != nil || len(got) != 1 || got[0].Title != kreyszig().Title {
		t.Fatalf("topic with descendants: %+v %v", got, err)
	}
	got, _ = s.ListBooks(ctx, catalog.Filter{Format: catalog.FormatPDF})
	if len(got) != 1 {
		t.Fatalf("format filter: %d", len(got))
	}
	got, _ = s.ListBooks(ctx, catalog.Filter{Text: "axler"})
	if len(got) != 1 {
		t.Fatalf("text filter: %d", len(got))
	}
}

func TestPatchKeepsTOCIDs(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	res, _ := s.AddBook(ctx, axler())
	before, _ := s.GetBook(ctx, res.ID)

	b, _, err := s.PatchBook(ctx, res.ID, json.RawMessage(`{"level":"intermediate","needs_review":true,"review_notes":["check pages"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if b.Level != catalog.LevelIntermediate || !b.NeedsReview || b.Title != before.Title {
		t.Fatalf("patch: %+v", b)
	}
	if b.TOC[1].Children[0].ID != before.TOC[1].Children[0].ID {
		t.Error("toc entry ids changed on update")
	}
	if _, _, err := s.PatchBook(ctx, res.ID, json.RawMessage(`{"titel":"typo"}`)); err == nil {
		t.Error("unknown field accepted")
	}
}

func TestTopicsMergeAndMove(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	if _, err := s.AddTopic(ctx, catalog.Topic{Name: "Hilbert Spaces", Area: "mathematics"}); err != nil {
		t.Fatal(err)
	}
	kb := kreyszig()
	kb.Topics = []string{"hilbert-spaces", "functional-analysis"}
	k, err := s.AddBook(ctx, kb)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.MergeTopic(ctx, "hilbert-spaces", "functional-analysis"); err != nil {
		t.Fatal(err)
	}
	b, _ := s.GetBook(ctx, k.ID)
	if !slices.Equal(b.Topics, []string{"functional-analysis"}) || b.PrimaryTopic != "functional-analysis" {
		t.Fatalf("after merge: %v primary=%q", b.Topics, b.PrimaryTopic)
	}

	// Cycles are refused.
	parent := "functional-analysis"
	if err := s.UpdateTopic(ctx, "analysis", catalog.TopicChange{Parent: &parent}); err == nil {
		t.Error("cycle accepted")
	}

	// Renaming re-indexes the books.
	name := "Spectral Theory"
	if err := s.UpdateTopic(ctx, "functional-analysis", catalog.TopicChange{Name: &name}); err != nil {
		t.Fatal(err)
	}
	res, _ := s.Search(ctx, catalog.SearchOptions{Query: "spectral"})
	if len(res) != 1 {
		t.Errorf("renamed topic not indexed")
	}

	if err := s.DeleteTopic(ctx, "functional-analysis"); err == nil {
		t.Error("deleted a topic in use")
	}
}

func TestRelationsAndExportImport(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	a, _ := s.AddBook(ctx, axler())
	k, _ := s.AddBook(ctx, kreyszig())
	if err := s.Relate(ctx, a.ID, catalog.RelPrerequisite, k.ID, "linear algebra first"); err != nil {
		t.Fatal(err)
	}
	kb, _ := s.GetBook(ctx, k.ID)
	if len(kb.IncomingRelations) != 1 || kb.IncomingRelations[0].Title != axler().Title {
		t.Fatalf("incoming: %+v", kb.IncomingRelations)
	}

	x, err := s.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(x)
	var back catalog.Export
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}

	s2 := newService(t)
	rep, err := s2.Import(ctx, back)
	if err != nil {
		t.Fatal(err)
	}
	if rep.BooksCreated != 2 || rep.TopicsCreated != 4 {
		t.Fatalf("import report: %+v", rep)
	}
	ab, _ := s2.GetBook(ctx, a.ID)
	if len(ab.Relations) != 1 || ab.Relations[0].BookID != k.ID {
		t.Fatalf("relations not imported: %+v", ab.Relations)
	}

	// Importing again updates in place.
	rep, err = s2.Import(ctx, back)
	if err != nil || rep.BooksUpdated != 2 || rep.BooksCreated != 0 {
		t.Fatalf("re-import: %+v %v", rep, err)
	}

	if err := s.DeleteBook(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if res, _ := s.Search(ctx, catalog.SearchOptions{Query: "orthonormal"}); len(res) != 1 {
		t.Errorf("deleted book still indexed")
	}
}

func TestISBN(t *testing.T) {
	if got := catalog.ISBN10To13("0387982590"); got != "9780387982595" {
		t.Errorf("ISBN10To13 = %s", got)
	}
	if !catalog.ValidISBN10("043942089X") || catalog.ValidISBN10("0439420891") {
		t.Error("ISBN-10 check digit")
	}
	if got := catalog.Slugify("  Category Theory & Topoi "); got != "category-theory-topoi" {
		t.Errorf("Slugify = %q", got)
	}
}
