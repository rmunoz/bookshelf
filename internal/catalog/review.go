package catalog

import "context"

// ReviewItem is a book flagged for review, with what there is to fix.
type ReviewItem struct {
	Book BookSummary `json:"book"`
	// Notes are what was uncertain when the book was saved.
	Notes []string `json:"notes"`
	// Missing names the fields that are empty and should not be.
	Missing []string `json:"missing"`
}

// ReviewQueue lists every entry flagged for review, papers and wishes
// included, sorted by title.
func (s *Service) ReviewQueue(ctx context.Context) ([]ReviewItem, error) {
	books, err := s.ListBooks(ctx, Filter{Kind: KindAny, NeedsReview: true})
	if err != nil {
		return nil, err
	}
	wished, err := s.ListBooks(ctx, Filter{Kind: KindAny, NeedsReview: true, Wished: true})
	if err != nil {
		return nil, err
	}
	out := []ReviewItem{}
	for _, sum := range append(books, wished...) {
		b, err := s.GetBook(ctx, sum.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, ReviewItem{Book: sum, Notes: append([]string{}, b.ReviewNotes...), Missing: missingFields(b)})
	}
	return out, nil
}

func missingFields(b Book) []string {
	out := []string{}
	need := func(missing bool, name string) {
		if missing {
			out = append(out, name)
		}
	}
	book := b.Paper == nil
	need(len(b.Authors) == 0, "authors")
	need(book && b.Publisher == "", "publisher")
	need(b.PublishedYear == 0, "year")
	need(book && b.ISBN13 == "" && b.ISBN10 == "", "ISBN")
	need(len(b.Topics) == 0, "topics")
	need(book && b.Level == "", "level")
	need(b.Description == "", "description")
	need(book && b.Wish == nil && len(b.TOC) == 0, "table of contents")
	return out
}
