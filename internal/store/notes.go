package store

import (
	"context"
	"fmt"

	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// Hand-written query for the notes_fts virtual table (notes plus their
// English rendering, kept in sync by triggers), which sqlc cannot parse.

// NoteHit is one matching note. Lower Score is better (bm25).
type NoteHit struct {
	NoteID  dbtype.UUID
	BookID  dbtype.UUID
	Score   float64
	Snippet string
}

// SearchNotes runs an FTS5 MATCH query over the notes.
func SearchNotes(ctx context.Context, x DBTX, match string, limit int) ([]NoteHit, error) {
	rows, err := x.QueryContext(ctx, `
		SELECT note_id, book_id, bm25(notes_fts) AS score,
		       snippet(notes_fts, 2, '[', ']', '…', 24) AS snippet
		FROM notes_fts
		WHERE notes_fts MATCH ?
		ORDER BY score
		LIMIT ?`, match, limit)
	if err != nil {
		return nil, fmt.Errorf("note search: %w", err)
	}
	defer rows.Close()

	var hits []NoteHit
	for rows.Next() {
		var h NoteHit
		if err := rows.Scan(&h.NoteID, &h.BookID, &h.Score, &h.Snippet); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}
