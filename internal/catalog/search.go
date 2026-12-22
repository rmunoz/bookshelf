package catalog

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// SearchOptions configures a search.
type SearchOptions struct {
	Query          string
	Filter         Filter
	Limit          int // books; default 10
	EntriesPerBook int // default 5
	// Mode is "text" (full-text only), "meaning" (semantic only) or empty
	// for hybrid: both, fused, when an embedder is configured.
	Mode string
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
	// Notes are the user's own notes on this book that matched.
	Notes     []NoteHit `json:"notes,omitempty"`
	MoreNotes int       `json:"more_notes,omitzero"`
	// Match says how the book was found when semantic search took part:
	// "text", "meaning" or "both".
	Match string `json:"match,omitempty"`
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

// NoteHit is a matching note of the user. Snippet marks matched words with
// [brackets] when found by words.
type NoteHit struct {
	ID         uuid.UUID `json:"id"`
	Lang       string    `json:"lang"`
	EntryLabel string    `json:"entry_label,omitempty"`
	EntryTitle string    `json:"entry_title,omitempty"`
	Page       int       `json:"page,omitzero"`
	Snippet    string    `json:"snippet"`
	CreatedAt  time.Time `json:"created_at"`
}

// notesPerBook is how many matching notes a result lists.
const notesPerBook = 3

// SearchResponse is a search with a note on how semantic search went.
type SearchResponse struct {
	Results []SearchResult `json:"results"`
	// Semantic is "on" (used), "off" (not configured or text mode),
	// "empty" (nothing embedded yet: run bookshelf embed) or "unavailable"
	// (the embedder failed; results are full-text only).
	Semantic      string `json:"semantic"`
	SemanticError string `json:"semantic_error,omitempty"`
}

// Search runs a search and returns only the results; see SearchDetailed.
func (s *Service) Search(ctx context.Context, o SearchOptions) ([]SearchResult, error) {
	res, err := s.SearchDetailed(ctx, o)
	return res.Results, err
}

// SearchDetailed searches book metadata, tables of contents and the user's
// notes (a book also surfaces when only its notes match).
//
// Full text: Query accepts FTS5 syntax ("hilbert space" OR "inner product",
// prefix*, NEAR, title:...). Plain words are matched all together, then any
// of them if that finds nothing.
//
// Semantic (when an embedder is set and the library is embedded): the query
// is matched by meaning against books and chapter-level entries. In hybrid
// mode both rankings are fused with Reciprocal Rank Fusion, so books found
// either way surface, and those found both ways rank first.
func (s *Service) SearchDetailed(ctx context.Context, o SearchOptions) (SearchResponse, error) {
	resp := SearchResponse{Results: []SearchResult{}, Semantic: "off"}
	o.Query = strings.TrimSpace(o.Query)
	if o.Query == "" {
		return resp, errors.New("empty search query")
	}
	if o.Limit <= 0 {
		o.Limit = 10
	}
	if o.EntriesPerBook <= 0 {
		o.EntriesPerBook = 5
	}
	if o.Filter.Kind == "" {
		o.Filter.Kind = KindAny // search looks at papers too
	}
	allowed, err := s.ListBooks(ctx, o.Filter)
	if err != nil {
		return resp, err
	}
	summary := make(map[uuid.UUID]BookSummary, len(allowed))
	for _, b := range allowed {
		summary[b.ID] = b
	}

	type group struct {
		res      SearchResult
		ftsScore float64
		entries  []store.SearchHit
		text     bool
		meaning  bool
		semBest  float64
		// Positions (1-based) of each entry within this book's text and
		// semantic hits, to order the entries shown when both took part.
		entryText, entrySem map[uuid.UUID]int
		// The user's notes that matched, in the order first found.
		notes     map[uuid.UUID]*noteRefT
		noteOrder []uuid.UUID
		noteN     int // text-matched notes, for the breadth bonus
		noteSem   int // semantic note hits seen so far
	}
	groups := map[uuid.UUID]*group{}
	get := func(id uuid.UUID) *group {
		g := groups[id]
		if g == nil {
			g = &group{res: SearchResult{Book: summary[id]}, entryText: map[uuid.UUID]int{}, entrySem: map[uuid.UUID]int{}, notes: map[uuid.UUID]*noteRefT{}}
			groups[id] = g
		}
		return g
	}
	noteRef := func(g *group, id uuid.UUID) *noteRefT {
		r := g.notes[id]
		if r == nil {
			r = &noteRefT{}
			g.notes[id] = r
			g.noteOrder = append(g.noteOrder, id)
		}
		return r
	}
	hasEntry := func(g *group, id uuid.UUID) bool {
		return slices.ContainsFunc(g.entries, func(h store.SearchHit) bool { return h.TocEntryID.UUID.UUID == id })
	}

	// Full-text ranking. A loose match (any of the words, after all of them
	// found nothing) counts for less when fused with the semantic ranking.
	textWeight := 1.0
	if o.Mode != "meaning" {
		hits, loose, err := s.match(ctx, o.Query)
		if loose {
			textWeight = 0.5
		}
		if err != nil {
			return resp, err
		}
		for _, h := range hits {
			id := h.BookID.UUID
			if _, ok := summary[id]; !ok {
				continue
			}
			g := get(id)
			if !g.text {
				g.text, g.ftsScore = true, h.Score
			}
			if h.TocEntryID.Valid {
				g.entries = append(g.entries, h)
				g.entryText[h.TocEntryID.UUID.UUID] = len(g.entries)
			} else {
				g.res.BookMatch = true
				g.res.Snippet = h.Snippet
			}
		}
		// Notes found by all the words (a loose match on notes would surface
		// books on one stray word; meaning covers those).
		nhits, nloose, err := matchFTS(o.Query, func(m string, limit int) ([]store.NoteHit, error) {
			return store.SearchNotes(ctx, s.st.DB, m, limit)
		})
		if err != nil {
			return resp, err
		}
		if !nloose {
			for _, h := range nhits {
				id := h.BookID.UUID
				if _, ok := summary[id]; !ok {
					continue
				}
				g := get(id)
				if !g.text || h.Score < g.ftsScore {
					g.text, g.ftsScore = true, h.Score
				}
				r := noteRef(g, h.NoteID.UUID)
				r.textPos, r.snippet = len(g.noteOrder), h.Snippet
				g.noteN++
			}
		}
		for _, g := range groups {
			n := len(g.entries) + g.noteN
			if g.res.BookMatch {
				n++
			}
			// bm25 is negative (lower is better); breadth of matches adds a bonus.
			g.ftsScore = -g.ftsScore * (1 + 0.15*float64(min(n-1, 4)))
		}
	}

	// Semantic ranking.
	if o.Mode != "text" && s.embedder != nil {
		hits, err := s.semantic(ctx, o.Query, 400)
		switch {
		case err != nil:
			resp.Semantic, resp.SemanticError = "unavailable", err.Error()
		case len(hits) == 0:
			resp.Semantic = "empty"
		default:
			resp.Semantic = "on"
			// Keep what is reasonably close: relative to the best match.
			cut := hits[0].sim - 0.12
			for _, h := range hits {
				if h.sim < cut {
					break
				}
				if _, ok := summary[h.book]; !ok {
					continue
				}
				g := get(h.book)
				if !g.meaning {
					g.meaning, g.semBest = true, h.sim
				}
				if h.note != (uuid.UUID{}) {
					r := noteRef(g, h.note)
					if r.semPos == 0 {
						g.noteSem++
						r.semPos = g.noteSem
					}
					continue
				}
				if h.entry == (uuid.UUID{}) {
					continue
				}
				if _, seen := g.entrySem[h.entry]; !seen {
					g.entrySem[h.entry] = len(g.entrySem) + 1
				}
				if !hasEntry(g, h.entry) {
					g.entries = append(g.entries, store.SearchHit{
						BookID: dbID(h.book), TocEntryID: dbtype.Some(dbID(h.entry)), Score: h.sim,
					})
				}
			}
		}
	}

	ranked := make([]*group, 0, len(groups))
	for _, g := range groups {
		ranked = append(ranked, g)
	}
	if resp.Semantic == "on" {
		// Reciprocal Rank Fusion of the two rankings.
		rank := func(keep func(*group) bool, score func(*group) float64) map[*group]int {
			var list []*group
			for _, g := range ranked {
				if keep(g) {
					list = append(list, g)
				}
			}
			slices.SortStableFunc(list, func(a, b *group) int { return cmp.Compare(score(b), score(a)) })
			m := make(map[*group]int, len(list))
			for i, g := range list {
				m[g] = i + 1
			}
			return m
		}
		textRank := rank(func(g *group) bool { return g.text }, func(g *group) float64 { return g.ftsScore })
		semRank := rank(func(g *group) bool { return g.meaning }, func(g *group) float64 { return g.semBest })
		const k = 60
		fuse := func(textPos, semPos int, inText, inSem bool) float64 {
			score := 0.0
			if inText {
				score += textWeight / float64(k+textPos)
			}
			if inSem {
				score += 1 / float64(k+semPos)
			}
			return score
		}
		for _, g := range ranked {
			tr, inText := textRank[g]
			sr, inSem := semRank[g]
			g.res.Score = math.Round(fuse(tr, sr, inText, inSem)*10000) / 100
			// Show the entries found both ways first, then by fused rank.
			entryScore := func(h store.SearchHit) float64 {
				id := h.TocEntryID.UUID.UUID
				tp, okT := g.entryText[id]
				sp, okS := g.entrySem[id]
				return fuse(tp, sp, okT, okS)
			}
			slices.SortStableFunc(g.entries, func(a, b store.SearchHit) int {
				return cmp.Compare(entryScore(b), entryScore(a))
			})
			slices.SortStableFunc(g.noteOrder, func(a, b uuid.UUID) int {
				ra, rb := g.notes[a], g.notes[b]
				return cmp.Compare(fuse(rb.textPos, rb.semPos, rb.textPos > 0, rb.semPos > 0), fuse(ra.textPos, ra.semPos, ra.textPos > 0, ra.semPos > 0))
			})
			switch {
			case g.text && g.meaning:
				g.res.Match = "both"
			case g.text:
				g.res.Match = "text"
			default:
				g.res.Match = "meaning"
			}
		}
	} else {
		for _, g := range ranked {
			g.res.Score = math.Round(g.ftsScore*100) / 100
		}
	}
	slices.SortStableFunc(ranked, func(a, b *group) int {
		if c := cmp.Compare(b.res.Score, a.res.Score); c != 0 {
			return c
		}
		// Ties (common in fusion: 1st+2nd vs 2nd+1st) go to the closer meaning.
		if a.meaning != b.meaning {
			if a.meaning {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(b.semBest, a.semBest); c != 0 {
			return c
		}
		return cmp.Compare(strings.ToLower(a.res.Book.Title), strings.ToLower(b.res.Book.Title))
	})
	ranked = ranked[:min(o.Limit, len(ranked))]

	for _, g := range ranked {
		if len(g.entries) > o.EntriesPerBook {
			g.res.More = len(g.entries) - o.EntriesPerBook
			g.entries = g.entries[:o.EntriesPerBook]
		}
		if err := s.fillEntries(ctx, &g.res, g.entries); err != nil {
			return resp, err
		}
		if len(g.noteOrder) > notesPerBook {
			g.res.MoreNotes = len(g.noteOrder) - notesPerBook
			g.noteOrder = g.noteOrder[:notesPerBook]
		}
		if err := s.fillNotes(ctx, &g.res, g.noteOrder, g.notes); err != nil {
			return resp, err
		}
		resp.Results = append(resp.Results, g.res)
	}
	return resp, nil
}

// match runs the catalog FTS query with the fallbacks described in Search.
// loose reports that it fell back to matching any of the words.
func (s *Service) match(ctx context.Context, query string) (hits []store.SearchHit, loose bool, err error) {
	return matchFTS(query, func(m string, limit int) ([]store.SearchHit, error) {
		return store.SearchFTS(ctx, s.st.DB, m, limit)
	})
}

// matchFTS runs query through run with the fallbacks: FTS5 syntax as given,
// else all the plain words, else any of them.
func matchFTS[T any](query string, run func(match string, limit int) ([]T, error)) (hits []T, loose bool, err error) {
	const rawLimit = 2000
	if !isPlain(query) {
		hits, err := run(query, rawLimit)
		if err == nil {
			return hits, false, nil
		}
		// Invalid FTS syntax: fall back to plain words.
	}
	words := plainWords(query)
	if len(words) == 0 {
		return nil, false, nil
	}
	hits, err = run(strings.Join(words, " "), rawLimit)
	if err != nil || len(hits) > 0 || len(words) == 1 {
		return hits, false, err
	}
	hits, err = run(strings.Join(words, " OR "), rawLimit)
	return hits, true, err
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

// noteRefT tracks how one note matched: its position in the text and
// semantic rankings of its book (0 = not found that way).
type noteRefT struct {
	textPos, semPos int
	snippet         string
}

// fillNotes turns the matched notes of a result into NoteHits.
func (s *Service) fillNotes(ctx context.Context, res *SearchResult, order []uuid.UUID, refs map[uuid.UUID]*noteRefT) error {
	if len(order) == 0 {
		return nil
	}
	type entry struct{ label, title string }
	var entries map[uuid.UUID]entry
	for _, id := range order {
		n, err := s.st.GetNote(ctx, dbID(id))
		if err != nil {
			continue // deleted since it was indexed
		}
		var label, title string
		if n.TocEntryID.Valid {
			if entries == nil {
				rows, err := s.st.ListToc(ctx, dbID(res.Book.ID))
				if err != nil {
					return err
				}
				entries = make(map[uuid.UUID]entry, len(rows))
				for _, r := range rows {
					entries[r.ID.UUID] = entry{r.Label.String, r.Title}
				}
			}
			e := entries[n.TocEntryID.UUID.UUID]
			label, title = e.label, e.title
		}
		snip := refs[id].snippet
		if snip == "" { // found by meaning only: the start of the note
			text := n.Body
			if n.BodyEn.String != "" {
				text = n.BodyEn.String
			}
			snip = strings.NewReplacer("[", "(", "]", ")").Replace(truncate(text, 220))
		}
		res.Notes = append(res.Notes, NoteHit{
			ID: n.ID.UUID, Lang: n.Lang, EntryLabel: label, EntryTitle: title, Page: int(n.Page.Int64),
			Snippet: snip, CreatedAt: n.CreatedAt,
		})
	}
	return nil
}

func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
