package catalog_test

import (
	"testing"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func TestWishList(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	add(t, s, axler())
	b := simpleBook("Algorithms", "computer-science", "algorithms")
	b.Copies = nil
	b.Publisher = "CRC Press"
	b.Wish = &catalog.Wish{Note: "next sale"}
	id := add(t, s, b)

	owned, err := s.ListBooks(ctx, catalog.Filter{})
	if err != nil || len(owned) != 1 {
		t.Fatalf("library = %+v %v", owned, err)
	}
	wished, err := s.ListBooks(ctx, catalog.Filter{Wished: true, Publisher: "crc"})
	if err != nil || len(wished) != 1 || wished[0].Wish.Priority != "medium" || wished[0].Wish.AddedOn == "" {
		t.Fatalf("wish list = %+v %v", wished, err)
	}
	st, err := s.Stats(ctx)
	if err != nil || st.Books != 1 || st.Wishlist != 1 || st.ByArea["computer-science"] != 0 {
		t.Fatalf("stats = %+v %v", st, err)
	}
	res, err := s.Search(ctx, catalog.SearchOptions{Query: "Algorithms"})
	if err != nil || len(res) != 0 {
		t.Fatalf("search = %+v %v", res, err)
	}
	if _, err := s.SavePath(ctx, catalog.PathInput{Title: "p", Steps: []catalog.StepInput{{Title: "s", Items: []catalog.ItemInput{{Book: id.String()}}}}}); err == nil {
		t.Fatal("a path accepted a wished book")
	}

	// Adding a copy moves the book to the library.
	full, err := s.GetBook(ctx, id)
	if err != nil || full.Wish == nil {
		t.Fatalf("get = %+v %v", full.Wish, err)
	}
	full.Copies = []catalog.Copy{{Format: catalog.FormatPhysical}}
	if _, err := s.UpdateBook(ctx, full); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetBook(ctx, id); got.Wish != nil {
		t.Fatalf("still wished: %+v", got.Wish)
	}
	if owned, _ = s.ListBooks(ctx, catalog.Filter{}); len(owned) != 2 {
		t.Fatalf("library after buying = %d", len(owned))
	}
}
