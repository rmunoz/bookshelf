package store

import (
	"context"
	"fmt"

	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// Hand-written queries for the pdf_pages_fts virtual table (page text of the
// PDF copies), which sqlc cannot parse.

// PageRow is one indexed PDF page.
type PageRow struct {
	Page int // 1-based PDF page
	Text string
}

// ReplacePages swaps all indexed pages of a book for pages.
func ReplacePages(ctx context.Context, x DBTX, bookID dbtype.UUID, pages []PageRow) error {
	if _, err := x.ExecContext(ctx, `DELETE FROM pdf_pages_fts WHERE book_id = ?`, bookID); err != nil {
		return err
	}
	for _, p := range pages {
		if _, err := x.ExecContext(ctx,
			`INSERT INTO pdf_pages_fts (book_id, page, text) VALUES (?, ?, ?)`, bookID, p.Page, p.Text); err != nil {
			return err
		}
	}
	return nil
}

// PurgeOrphanPages removes page rows of books that have no pdf_index row
// (deleted books, or books that no longer have a PDF copy).
func PurgeOrphanPages(ctx context.Context, x DBTX) error {
	_, err := x.ExecContext(ctx, `DELETE FROM pdf_pages_fts WHERE book_id NOT IN (SELECT book_id FROM pdf_index)`)
	return err
}

// PageHit is one matching page. Lower Score is better (bm25).
type PageHit struct {
	BookID  dbtype.UUID
	Page    int
	Score   float64
	Snippet string
}

// SearchPages runs an FTS5 MATCH query over page text.
func SearchPages(ctx context.Context, x DBTX, match string, limit int) ([]PageHit, error) {
	rows, err := x.QueryContext(ctx, `
		SELECT book_id, CAST(page AS INTEGER), bm25(pdf_pages_fts) AS score,
		       snippet(pdf_pages_fts, 2, '[', ']', '…', 24) AS snippet
		FROM pdf_pages_fts
		WHERE pdf_pages_fts MATCH ?
		ORDER BY score
		LIMIT ?`, match, limit)
	if err != nil {
		return nil, fmt.Errorf("page search: %w", err)
	}
	defer rows.Close()

	var hits []PageHit
	for rows.Next() {
		var h PageHit
		if err := rows.Scan(&h.BookID, &h.Page, &h.Score, &h.Snippet); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}
