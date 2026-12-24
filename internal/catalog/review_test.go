package catalog_test

import (
	"slices"
	"testing"
	"time"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func TestReviewQueue(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	add(t, s, axler())
	b := simpleBook("Algorithms", "computer-science", "algorithms")
	b.NeedsReview, b.ReviewNotes = true, []string{"page numbers missing"}
	add(t, s, b)

	q, err := s.ReviewQueue(ctx)
	if err != nil || len(q) != 1 {
		t.Fatalf("queue = %+v %v", q, err)
	}
	if !slices.Equal(q[0].Notes, b.ReviewNotes) || !slices.Contains(q[0].Missing, "table of contents") {
		t.Fatalf("item = %+v", q[0])
	}
}

func TestRecentlyAdded(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	wish := simpleBook("Algorithms", "computer-science", "algorithms")
	wish.Copies, wish.Wish = nil, &catalog.Wish{}
	id := add(t, s, wish)
	time.Sleep(2 * time.Millisecond)
	add(t, s, axler())

	titles := func() []string {
		t.Helper()
		books, err := s.ListBooks(ctx, catalog.Filter{Sort: catalog.SortAdded})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, b := range books {
			out = append(out, b.Title)
		}
		return out
	}
	get := func() catalog.Book {
		t.Helper()
		b, err := s.GetBook(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	update := func(b catalog.Book) {
		t.Helper()
		time.Sleep(2 * time.Millisecond)
		if _, err := s.UpdateBook(ctx, b); err != nil {
			t.Fatal(err)
		}
	}

	// Bought after the other one arrived, so it is now the newest.
	bought := get()
	bought.Wish, bought.Copies = nil, []catalog.Copy{{Format: catalog.FormatPhysical}}
	update(bought)
	if got := titles(); len(got) != 2 || got[0] != "Algorithms" {
		t.Fatalf("after buying = %v", got)
	}

	// Editing does not make a book new again.
	before := get()
	update(before)
	if after := get(); !after.AddedAt.Equal(before.AddedAt) {
		t.Fatalf("added_at moved: %v -> %v", before.AddedAt, after.AddedAt)
	}

	x, err := s.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	restored := newService(t)
	if _, err := restored.Import(ctx, x); err != nil {
		t.Fatal(err)
	}
	got, err := restored.GetBook(ctx, id)
	if err != nil || !got.AddedAt.Equal(before.AddedAt) {
		t.Fatalf("restored added_at = %v, want %v (%v)", got.AddedAt, before.AddedAt, err)
	}

	if _, err := s.ListBooks(ctx, catalog.Filter{Sort: "newest"}); err == nil {
		t.Fatal("unknown sort accepted")
	}
}
