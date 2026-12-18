package catalog

import (
	"context"
	"strings"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// indexBook rebuilds the full-text rows of one book from the stored data.
// It must run in the same transaction as the write it reflects.
func indexBook(ctx context.Context, tx store.Tx, id uuid.UUID) error {
	if err := store.DeleteSearchRows(ctx, tx, dbID(id)); err != nil {
		return err
	}
	b, err := loadBook(ctx, tx.Queries, id)
	if err != nil {
		return err
	}
	topics, err := tx.ListBookTopics(ctx, dbID(id))
	if err != nil {
		return err
	}
	area, err := tx.GetAreaBySlug(ctx, b.Area)
	if err != nil {
		return err
	}

	title := join(" ", b.Title, b.Subtitle)
	var body []string
	for _, a := range b.Authors {
		body = append(body, a.Name)
	}
	body = append(body, area.Name)
	for _, t := range topics {
		body = append(body, t.Name)
	}
	if b.Series != nil {
		body = append(body, b.Series.Name)
	}
	body = append(body, b.Publisher, b.Description, b.Prerequisites)
	if err := store.InsertSearchRow(ctx, tx, store.SearchRow{
		BookID: dbID(id), Title: title, Body: join(" · ", body...),
	}); err != nil {
		return err
	}

	// TOC rows: the entry title, with the titles of its ancestors as context.
	var walk func(entries []TOCEntry, ancestors []string) error
	walk = func(entries []TOCEntry, ancestors []string) error {
		for _, e := range entries {
			if err := store.InsertSearchRow(ctx, tx, store.SearchRow{
				BookID:     dbID(id),
				TocEntryID: dbtype.Some(dbID(e.ID)),
				Title:      join(" ", e.Label, e.Title),
				Body:       strings.Join(ancestors, " › "),
			}); err != nil {
				return err
			}
			if err := walk(e.Children, append(ancestors[:len(ancestors):len(ancestors)], e.Title)); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(b.TOC, nil)
}

// Reindex rebuilds the whole full-text index.
func (s *Service) Reindex(ctx context.Context) (int, error) {
	rows, err := s.st.ListBooks(ctx)
	if err != nil {
		return 0, err
	}
	err = s.st.InTx(ctx, func(tx store.Tx) error {
		if err := store.DeleteAllSearchRows(ctx, tx); err != nil {
			return err
		}
		for _, r := range rows {
			if err := indexBook(ctx, tx, r.ID.UUID); err != nil {
				return err
			}
		}
		return nil
	})
	return len(rows), err
}

func join(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}
