package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"uuid"
)

// DecodeBook parses a book document, rejecting unknown fields so typos in
// hand-written or generated documents are caught.
func DecodeBook(data []byte) (Book, error) {
	var b Book
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		return Book{}, fmt.Errorf("decode book document: %w", err)
	}
	return b, nil
}

// PatchBook applies a partial document: every top-level field present in
// patch replaces the stored value; absent fields are kept. Read-only fields
// in the patch are ignored.
func (s *Service) PatchBook(ctx context.Context, id uuid.UUID, patch json.RawMessage) (Book, SaveResult, error) {
	cur, err := s.GetBook(ctx, id)
	if err != nil {
		return Book{}, SaveResult{}, err
	}
	var changes map[string]json.RawMessage
	if err := json.Unmarshal(patch, &changes); err != nil {
		return Book{}, SaveResult{}, fmt.Errorf("decode patch: %w", err)
	}
	for _, k := range []string{"id", "incoming_relations", "created_at", "updated_at", "added_at"} {
		delete(changes, k)
	}

	base, err := json.Marshal(cur)
	if err != nil {
		return Book{}, SaveResult{}, err
	}
	var merged map[string]json.RawMessage
	if err := json.Unmarshal(base, &merged); err != nil {
		return Book{}, SaveResult{}, err
	}
	for k, v := range changes {
		merged[k] = v
	}
	data, err := json.Marshal(merged)
	if err != nil {
		return Book{}, SaveResult{}, err
	}
	next, err := DecodeBook(data)
	if err != nil {
		return Book{}, SaveResult{}, err
	}
	next.ID = id
	res, err := s.UpdateBook(ctx, next)
	if err != nil {
		return Book{}, res, err
	}
	b, err := s.GetBook(ctx, id)
	return b, res, err
}

// TOCOptions selects part of a table of contents.
type TOCOptions struct {
	EntryID  uuid.UUID // root of the subtree; zero for the whole TOC
	MaxDepth int       // levels below the root to include; 0 for all
}

// GetTOC returns the table of contents of a book, or part of it.
func (s *Service) GetTOC(ctx context.Context, bookID uuid.UUID, o TOCOptions) ([]TOCEntry, error) {
	b, err := s.GetBook(ctx, bookID)
	if err != nil {
		return nil, err
	}
	toc := b.TOC
	if o.EntryID != uuid.Nil() {
		e, ok := findEntry(toc, o.EntryID)
		if !ok {
			return nil, fmt.Errorf("toc entry %s in book %s: %w", o.EntryID, bookID, ErrNotFound)
		}
		toc = []TOCEntry{e}
	}
	if o.MaxDepth > 0 {
		toc = truncateTOC(toc, o.MaxDepth)
	}
	return toc, nil
}

func findEntry(es []TOCEntry, id uuid.UUID) (TOCEntry, bool) {
	for _, e := range es {
		if e.ID == id {
			return e, true
		}
		if f, ok := findEntry(e.Children, id); ok {
			return f, true
		}
	}
	return TOCEntry{}, false
}

func truncateTOC(es []TOCEntry, depth int) []TOCEntry {
	if depth <= 0 || len(es) == 0 {
		return nil
	}
	out := make([]TOCEntry, len(es))
	for i, e := range es {
		out[i] = e
		out[i].Children = truncateTOC(e.Children, depth-1)
	}
	return out
}
