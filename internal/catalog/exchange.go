package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/db"
)

// ExportVersion is the version of the export format.
const ExportVersion = 1

// Export is a full, self-contained dump of the catalog.
type Export struct {
	Version int     `json:"version"`
	Areas   []Area  `json:"areas"`
	Topics  []Topic `json:"topics"` // flat, parents before children
	Books   []Book  `json:"books"`
}

// Export dumps the whole catalog.
func (s *Service) Export(ctx context.Context) (Export, error) {
	areas, err := s.ListAreas(ctx)
	if err != nil {
		return Export{}, err
	}
	for i := range areas {
		areas[i].Books = 0
	}
	tree, err := s.TopicTree(ctx, "")
	if err != nil {
		return Export{}, err
	}
	var topics []Topic
	var flatten func([]Topic)
	flatten = func(ts []Topic) {
		for _, t := range ts {
			kids := t.Children
			t.Children, t.Books = nil, 0
			topics = append(topics, t)
			flatten(kids)
		}
	}
	flatten(tree)

	sums, err := s.summaries(ctx)
	if err != nil {
		return Export{}, err
	}
	books := make([]Book, 0, len(sums))
	for _, sum := range sums {
		b, err := s.GetBook(ctx, sum.ID)
		if err != nil {
			return Export{}, err
		}
		b.IncomingRelations = nil
		for i := range b.Relations {
			b.Relations[i].Title = ""
		}
		books = append(books, b)
	}
	return Export{Version: ExportVersion, Areas: areas, Topics: topics, Books: books}, nil
}

// ImportReport summarizes an import.
type ImportReport struct {
	AreasCreated  int      `json:"areas_created"`
	TopicsCreated int      `json:"topics_created"`
	BooksCreated  int      `json:"books_created"`
	BooksUpdated  int      `json:"books_updated"`
	Warnings      []string `json:"warnings,omitempty"`
}

// Import loads an export. Areas and topics are matched by slug (existing ones
// are kept as they are); books by ID (created or replaced). Relations are
// applied after all books exist.
func (s *Service) Import(ctx context.Context, x Export) (ImportReport, error) {
	var r ImportReport
	if x.Version != ExportVersion {
		return r, fmt.Errorf("unsupported export version %d", x.Version)
	}

	areas, err := s.ListAreas(ctx)
	if err != nil {
		return r, err
	}
	for _, a := range x.Areas {
		if slices.ContainsFunc(areas, func(e Area) bool { return e.Slug == a.Slug }) {
			continue
		}
		if err := s.AddArea(ctx, a); err != nil {
			return r, fmt.Errorf("area %q: %w", a.Slug, err)
		}
		r.AreasCreated++
	}

	topics, err := s.ListTopics(ctx, "")
	if err != nil {
		return r, err
	}
	for _, t := range x.Topics {
		if slices.ContainsFunc(topics, func(e Topic) bool { return e.Slug == t.Slug }) {
			continue
		}
		t.Children = nil
		if _, err := s.AddTopic(ctx, t); err != nil {
			return r, fmt.Errorf("topic %q: %w", t.Slug, err)
		}
		r.TopicsCreated++
	}

	for _, b := range x.Books {
		b.Relations = nil
		b.IncomingRelations = nil
		_, err := s.GetBook(ctx, b.ID)
		var res SaveResult
		switch {
		case err == nil:
			// Keep existing relations until the second pass.
			cur, _ := s.GetBook(ctx, b.ID)
			b.Relations = cur.Relations
			res, err = s.UpdateBook(ctx, b)
			r.BooksUpdated++
		case errors.Is(err, ErrNotFound):
			res, err = s.AddBook(ctx, b)
			// A restore keeps when each book arrived.
			if err == nil && !b.AddedAt.IsZero() {
				err = s.st.InTx(ctx, func(tx store.Tx) error {
					return tx.SetAddedAt(ctx, db.SetAddedAtParams{ID: dbID(b.ID), AddedAt: sql.NullTime{Time: b.AddedAt, Valid: true}})
				})
			}
			r.BooksCreated++
		}
		if err != nil {
			return r, fmt.Errorf("book %q: %w", b.Title, err)
		}
		for _, w := range res.Warnings {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%s: %s", b.Title, w))
		}
	}
	for _, b := range x.Books {
		for _, rel := range b.Relations {
			if err := s.Relate(ctx, b.ID, rel.Kind, rel.BookID, rel.Note); err != nil {
				return r, fmt.Errorf("relation %q %s %s: %w", b.Title, rel.Kind, rel.BookID, err)
			}
			for _, l := range rel.Links {
				if err := saveLink(ctx, s.st.Queries, b.ID, rel.Kind, rel.BookID, l, s.now()); err != nil {
					return r, fmt.Errorf("chapter link %q %s: %w", b.Title, rel.BookID, err)
				}
			}
		}
	}
	return r, nil
}
