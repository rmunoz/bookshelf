package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// Hand-written queries for the search_fts virtual table, which sqlc cannot
// parse. They follow the same shape as the generated code.

// SearchRow is one row of the full-text index: either a book (TocEntryID
// invalid) or a TOC entry.
type SearchRow struct {
	BookID     dbtype.UUID
	TocEntryID dbtype.NullUUID
	Title      string
	Body       string
}

// DBTX is satisfied by *sql.DB and *sql.Tx.
type DBTX interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// DeleteSearchRows removes every index row of a book.
func DeleteSearchRows(ctx context.Context, x DBTX, bookID dbtype.UUID) error {
	_, err := x.ExecContext(ctx, `DELETE FROM search_fts WHERE book_id = ?`, bookID)
	return err
}

// DeleteAllSearchRows empties the index.
func DeleteAllSearchRows(ctx context.Context, x DBTX) error {
	_, err := x.ExecContext(ctx, `DELETE FROM search_fts`)
	return err
}

// InsertSearchRow adds one row to the index.
func InsertSearchRow(ctx context.Context, x DBTX, r SearchRow) error {
	_, err := x.ExecContext(ctx,
		`INSERT INTO search_fts (book_id, toc_entry_id, title, body) VALUES (?, ?, ?, ?)`,
		r.BookID, r.TocEntryID, r.Title, r.Body)
	return err
}

// SearchHit is one matching index row. Lower Score is better (bm25).
type SearchHit struct {
	BookID     dbtype.UUID
	TocEntryID dbtype.NullUUID
	Score      float64
	Snippet    string
}

// SearchFTS runs an FTS5 MATCH query. Titles weigh 10x the body.
func SearchFTS(ctx context.Context, x DBTX, match string, limit int) ([]SearchHit, error) {
	rows, err := x.QueryContext(ctx, `
		SELECT book_id, toc_entry_id,
		       bm25(search_fts, 0, 0, 10.0, 2.0) AS score,
		       snippet(search_fts, -1, '[', ']', '…', 12) AS snippet
		FROM search_fts
		WHERE search_fts MATCH ?
		ORDER BY score
		LIMIT ?`, match, limit)
	if err != nil {
		return nil, fmt.Errorf("full-text search: %w", err)
	}
	defer rows.Close()

	var hits []SearchHit
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.BookID, &h.TocEntryID, &h.Score, &h.Snippet); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}
