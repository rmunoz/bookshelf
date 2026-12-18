package catalog

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
)

// SearchOptions configures a search.
type SearchOptions struct {
	Query          string
	Filter         Filter
	Limit          int // books; default 10
	EntriesPerBook int // default 5
}

// SearchResult is one matching book with its best matching TOC entries.
type SearchResult struct {
	Book BookSummary `json:"book"`
	// Score is a relative relevance (higher is better), comparable only
	// within one search.
	Score     float64    `json:"score"`
	BookMatch bool       `json:"book_match"` // the book's own metadata matched
	Snippet   string     `json:"snippet,omitempty"`
	Entries   []EntryHit `json:"entries,omitempty"`
	More      int        `json:"more_entries,omitzero"` // matching entries not shown
}

// EntryHit is a matching TOC entry.
type EntryHit struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Label     string    `json:"label,omitempty"`
	Title     string    `json:"title"`
	Path      []string  `json:"path,omitempty"` // ancestor titles, outermost first
	PageStart int       `json:"page_start,omitzero"`
	PageEnd   int       `json:"page_end,omitzero"`
}

// Search runs a full-text search over book metadata and tables of contents.
//
// Query accepts FTS5 syntax ("hilbert space" OR "inner product", prefix*,
// NEAR, title:...). Plain words are matched all together, then any of them
// if that finds nothing.
func (s *Service) Search(ctx context.Context, o SearchOptions) ([]SearchResult, error) {
	o.Query = strings.TrimSpace(o.Query)
	if o.Query == "" {
		return nil, errors.New("empty search query")
	}
	if o.Limit <= 0 {
		o.Limit = 10
	}
	if o.EntriesPerBook <= 0 {
		o.EntriesPerBook = 5
	}

	hits, err := s.match(ctx, o.Query)
	if err != nil {
		return nil, err
	}

	allowed, err := s.ListBooks(ctx, o.Filter)
	if err != nil {
		return nil, err
	}
	summary := make(map[uuid.UUID]BookSummary, len(allowed))
	for _, b := range allowed {
		summary[b.ID] = b
	}

	type group struct {
		res     SearchResult
		best    float64
		entries []store.SearchHit
	}
	groups := map[uuid.UUID]*group{}
	var order []uuid.UUID
	for _, h := range hits {
		id := h.BookID.UUID
		sum, ok := summary[id]
		if !ok {
			continue
		}
		g := groups[id]
		if g == nil {
			g = &group{res: SearchResult{Book: sum}, best: h.Score}
			groups[id] = g
			order = append(order, id)
		}
		if h.TocEntryID.Valid {
			g.entries = append(g.entries, h)
		} else {
			g.res.BookMatch = true
			g.res.Snippet = h.Snippet
		}
	}

	results := make([]SearchResult, 0, len(order))
	for _, id := range order {
		g := groups[id]
		n := len(g.entries)
		if g.res.BookMatch {
			n++
		}
		// bm25 is negative (lower is better); breadth of matches adds a bonus.
		g.res.Score = math.Round(-g.best*(1+0.15*float64(min(n-1, 4)))*100) / 100
		if len(g.entries) > o.EntriesPerBook {
			g.res.More = len(g.entries) - o.EntriesPerBook
			g.entries = g.entries[:o.EntriesPerBook]
		}
		if err := s.fillEntries(ctx, &g.res, g.entries); err != nil {
			return nil, err
		}
		results = append(results, g.res)
	}
	slices.SortStableFunc(results, func(a, b SearchResult) int { return cmp.Compare(b.Score, a.Score) })
	if len(results) > o.Limit {
		results = results[:o.Limit]
	}
	return results, nil
}

// match runs the FTS query with the fallbacks described in Search.
func (s *Service) match(ctx context.Context, query string) ([]store.SearchHit, error) {
	const rawLimit = 2000
	if !isPlain(query) {
		hits, err := store.SearchFTS(ctx, s.st.DB, query, rawLimit)
		if err == nil {
			return hits, nil
		}
		// Invalid FTS syntax: fall back to plain words.
	}
	words := plainWords(query)
	if len(words) == 0 {
		return nil, nil
	}
	hits, err := store.SearchFTS(ctx, s.st.DB, strings.Join(words, " "), rawLimit)
	if err != nil || len(hits) > 0 || len(words) == 1 {
		return hits, err
	}
	return store.SearchFTS(ctx, s.st.DB, strings.Join(words, " OR "), rawLimit)
}

func isPlain(q string) bool {
	if strings.ContainsAny(q, `"*():^+`) {
		return false
	}
	for _, w := range strings.Fields(q) {
		if w == "OR" || w == "AND" || w == "NOT" || strings.HasPrefix(w, "NEAR") {
			return false
		}
	}
	return true
}

// plainWords quotes each word so FTS5 treats it literally.
func plainWords(q string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(q, func(r rune) bool {
		return !(r == '-' || r == '\'' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127)
	}) {
		out = append(out, `"`+strings.ReplaceAll(w, `"`, `""`)+`"`)
	}
	return out
}

func (s *Service) fillEntries(ctx context.Context, res *SearchResult, hits []store.SearchHit) error {
	if len(hits) == 0 {
		return nil
	}
	rows, err := s.st.ListToc(ctx, dbID(res.Book.ID))
	if err != nil {
		return err
	}
	type info struct {
		e      EntryHit
		parent uuid.UUID
	}
	byID := make(map[uuid.UUID]info, len(rows))
	for _, r := range rows {
		byID[r.ID.UUID] = info{
			e: EntryHit{
				ID: r.ID.UUID, Kind: r.Kind, Label: r.Label.String, Title: r.Title,
				PageStart: int(r.PageStart.Int64), PageEnd: int(r.PageEnd.Int64),
			},
			parent: r.ParentID.UUID.UUID,
		}
	}
	for _, h := range hits {
		in, ok := byID[h.TocEntryID.UUID.UUID]
		if !ok {
			continue
		}
		e := in.e
		for p := in.parent; p != uuid.Nil(); {
			anc, ok := byID[p]
			if !ok {
				break
			}
			e.Path = append([]string{join(" ", anc.e.Label, anc.e.Title)}, e.Path...)
			p = anc.parent
		}
		res.Entries = append(res.Entries, e)
	}
	return nil
}
