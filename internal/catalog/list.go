package catalog

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store/db"
	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// Filter narrows book listings. Zero values mean "any".
type Filter struct {
	Area        string `json:"area,omitempty"`
	Topic       string `json:"topic,omitempty"` // includes subtopics
	Level       Level  `json:"level,omitempty"`
	Format      Format `json:"format,omitempty"`
	NeedsReview bool   `json:"needs_review,omitempty"`
	Text        string `json:"text,omitempty"` // case-insensitive substring of title, subtitle or author
	// Reading filters by the status of the latest reading; "none" means
	// books never logged.
	Reading ReadingStatus `json:"reading,omitempty"`
	// Wished lists the wish list instead of the library.
	Wished    bool   `json:"wished,omitempty"`
	Publisher string `json:"publisher,omitempty"` // case-insensitive substring
	// Kind is "" for books, KindPaper for papers or KindAny for both.
	Kind string `json:"kind,omitempty"`
	// Sort is "" for by title or SortAdded for newest first.
	Sort string `json:"sort,omitempty"`
}

// SortAdded orders a listing by AddedAt, newest first.
const SortAdded = "added"

// Kinds of catalog entry, besides the default (books).
const (
	KindPaper = "paper"
	KindAny   = "any"
)

// Priorities of a wish, highest first.
var Priorities = []string{"high", "medium", "low"}

// ListBooks returns book summaries matching f, in the order f.Sort asks for.
func (s *Service) ListBooks(ctx context.Context, f Filter) ([]BookSummary, error) {
	if f.Sort != "" && f.Sort != SortAdded {
		return nil, &ValidationError{Problems: []string{fmt.Sprintf("sort %q: want %q or nothing (by title)", f.Sort, SortAdded)}}
	}
	all, err := s.summaries(ctx)
	if err != nil {
		return nil, err
	}
	var topics []string
	if f.Topic != "" {
		if topics, err = s.TopicDescendants(ctx, f.Topic); err != nil {
			return nil, err
		}
	}
	text := strings.ToLower(strings.TrimSpace(f.Text))
	out := []BookSummary{}
	for _, b := range all {
		switch {
		case f.Wished != (b.Wish != nil),
			f.Kind != KindAny && (f.Kind == KindPaper) != (b.Paper != nil),
			f.Publisher != "" && !strings.Contains(strings.ToLower(b.Publisher), strings.ToLower(strings.TrimSpace(f.Publisher))),
			f.Area != "" && b.Area != f.Area,
			f.Level != "" && b.Level != f.Level,
			f.Format != "" && !slices.Contains(b.Formats, f.Format),
			f.NeedsReview && !b.NeedsReview,
			topics != nil && !slices.ContainsFunc(b.Topics, func(t string) bool { return slices.Contains(topics, t) }),
			text != "" && !matchesText(b, text),
			f.Reading == "none" && b.Reading != "",
			f.Reading != "" && f.Reading != "none" && b.Reading != f.Reading:
			continue
		}
		out = append(out, b)
	}
	if f.Sort == SortAdded {
		// Stable, so books added together stay in title order.
		slices.SortStableFunc(out, func(a, b BookSummary) int { return b.AddedAt.Compare(a.AddedAt) })
	}
	return out, nil
}

func matchesText(b BookSummary, text string) bool {
	if strings.Contains(strings.ToLower(b.Title+" "+b.Subtitle), text) {
		return true
	}
	return slices.ContainsFunc(b.Authors, func(a string) bool { return strings.Contains(strings.ToLower(a), text) })
}

// addedAt falls back to the creation date for rows written without it.
func addedAt(b db.Book) time.Time {
	if b.AddedAt.Valid {
		return b.AddedAt.Time
	}
	return b.CreatedAt
}

// summaries loads every book in compact form. With a few thousand books at
// most, loading everything and filtering in memory is simpler and fast.
func (s *Service) summaries(ctx context.Context) ([]BookSummary, error) {
	books, err := s.st.ListBooks(ctx)
	if err != nil {
		return nil, err
	}
	areas, err := s.st.ListAreas(ctx)
	if err != nil {
		return nil, err
	}
	authors, err := s.st.ListAllBookAuthors(ctx)
	if err != nil {
		return nil, err
	}
	topics, err := s.st.ListAllBookTopics(ctx)
	if err != nil {
		return nil, err
	}
	copies, err := s.st.ListAllCopies(ctx)
	if err != nil {
		return nil, err
	}
	tocCounts, err := s.st.CountTocEntries(ctx)
	if err != nil {
		return nil, err
	}
	readings, err := s.st.ListLatestReadings(ctx)
	if err != nil {
		return nil, err
	}
	noteCounts, err := s.st.CountNotesPerBook(ctx)
	if err != nil {
		return nil, err
	}

	wishes, err := s.st.ListWishes(ctx)
	if err != nil {
		return nil, err
	}

	papers, err := s.st.ListPapers(ctx)
	if err != nil {
		return nil, err
	}

	areaSlug := map[dbtype.UUID]string{}
	for _, a := range areas {
		areaSlug[a.ID] = a.Slug
	}
	byID := make(map[dbtype.UUID]*BookSummary, len(books))
	out := make([]BookSummary, len(books))
	for i, b := range books {
		out[i] = BookSummary{
			ID: b.ID.UUID, Title: b.Title, Subtitle: b.Subtitle.String, Edition: b.Edition.String,
			PublishedYear: int(b.PublishedYear.Int64), ISBN13: b.Isbn13.String, Area: areaSlug[b.AreaID], Level: Level(b.Level.String),
			NeedsReview: b.NeedsReview, Publisher: b.Publisher.String, Authors: []string{}, Topics: []string{}, Formats: []Format{},
			AddedAt: addedAt(b),
		}
		byID[b.ID] = &out[i]
	}
	for _, a := range authors {
		if b := byID[a.BookID]; b != nil {
			b.Authors = append(b.Authors, a.Name)
		}
	}
	for _, t := range topics {
		if b := byID[t.BookID]; b != nil {
			b.Topics = append(b.Topics, t.Slug)
		}
	}
	for _, c := range copies {
		if b := byID[c.BookID]; b != nil && !slices.Contains(b.Formats, Format(c.Format)) {
			b.Formats = append(b.Formats, Format(c.Format))
		}
	}
	for _, w := range wishes {
		if b := byID[w.BookID]; b != nil {
			b.Wish = &Wish{Priority: w.Priority, Note: w.Note.String, AddedOn: w.AddedOn}
		}
	}
	for _, p := range papers {
		if b := byID[p.BookID]; b != nil {
			b.Paper = paperFrom(p)
		}
	}
	for _, c := range tocCounts {
		if b := byID[c.BookID]; b != nil {
			b.TOCEntries = int(c.Entries)
		}
	}
	for _, r := range readings {
		if b := byID[r.BookID]; b != nil {
			b.Reading = ReadingStatus(r.Status)
		}
	}
	for _, c := range noteCounts {
		if b := byID[c.BookID]; b != nil {
			b.Notes = int(c.Notes)
		}
	}
	slices.SortStableFunc(out, func(a, b BookSummary) int {
		return cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
	return out, nil
}

// Summary returns the compact form of one book.
func (s *Service) Summary(ctx context.Context, id uuid.UUID) (BookSummary, error) {
	b, err := s.GetBook(ctx, id)
	if err != nil {
		return BookSummary{}, err
	}
	return SummaryOf(b), nil
}

// SummaryOf returns the compact form of a full document.
func SummaryOf(b Book) BookSummary {
	sum := BookSummary{
		ID: b.ID, Title: b.Title, Subtitle: b.Subtitle, Edition: b.Edition, PublishedYear: b.PublishedYear, ISBN13: b.ISBN13,
		Publisher: b.Publisher, Wish: b.Wish, Paper: b.Paper, AddedAt: b.AddedAt,
		Area: b.Area, Topics: b.Topics, Level: b.Level, NeedsReview: b.NeedsReview,
		Authors: []string{}, Formats: []Format{},
	}
	for _, a := range b.Authors {
		sum.Authors = append(sum.Authors, a.Name)
	}
	for _, c := range b.Copies {
		if !slices.Contains(sum.Formats, c.Format) {
			sum.Formats = append(sum.Formats, c.Format)
		}
	}
	var count func([]TOCEntry) int
	count = func(es []TOCEntry) int {
		n := len(es)
		for _, e := range es {
			n += count(e.Children)
		}
		return n
	}
	sum.TOCEntries = count(b.TOC)
	return sum
}

// Stats is an overview of the catalog.
type Stats struct {
	Books         int            `json:"books"`
	ByArea        map[string]int `json:"by_area"`
	ByLevel       map[string]int `json:"by_level"`
	ByFormat      map[string]int `json:"by_format"`
	WithTOC       int            `json:"with_toc"`
	NeedsReview   int            `json:"needs_review"`
	Topics        int            `json:"topics"`
	UnusedTopics  int            `json:"unused_topics"`
	WithoutTopics int            `json:"without_topics"`
	Wishlist      int            `json:"wishlist"` // not counted in the above
	Papers        int            `json:"papers"`   // not counted in the above
}

// Stats computes catalog statistics.
func (s *Service) Stats(ctx context.Context) (Stats, error) {
	books, err := s.summaries(ctx)
	if err != nil {
		return Stats{}, err
	}
	topics, err := s.ListTopics(ctx, "")
	if err != nil {
		return Stats{}, err
	}
	wished := len(books)
	books = slices.DeleteFunc(books, func(b BookSummary) bool { return b.Wish != nil })
	all := len(books)
	books = slices.DeleteFunc(books, func(b BookSummary) bool { return b.Paper != nil })
	st := Stats{
		Papers:   all - len(books),
		Wishlist: wished - len(books), Books: len(books), ByArea: map[string]int{}, ByLevel: map[string]int{}, ByFormat: map[string]int{},
		Topics: len(topics),
	}
	for _, b := range books {
		st.ByArea[b.Area]++
		if b.Level != "" {
			st.ByLevel[string(b.Level)]++
		}
		for _, f := range b.Formats {
			st.ByFormat[string(f)]++
		}
		if b.TOCEntries > 0 {
			st.WithTOC++
		}
		if b.NeedsReview {
			st.NeedsReview++
		}
		if len(b.Topics) == 0 {
			st.WithoutTopics++
		}
	}
	for _, t := range topics {
		if t.Books == 0 {
			st.UnusedTopics++
		}
	}
	return st, nil
}
