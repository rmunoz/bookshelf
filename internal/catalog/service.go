package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/db"
	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// ErrNotFound is returned when a book, topic or area does not exist.
var ErrNotFound = errors.New("not found")

// ValidationError lists every problem found in a document.
type ValidationError struct{ Problems []string }

func (e *ValidationError) Error() string {
	return "invalid book document:\n  - " + strings.Join(e.Problems, "\n  - ")
}

// Service implements the catalog use cases on top of a store.
type Service struct {
	st  *store.Store
	now func() time.Time

	embedder Embedder // optional: enables semantic search
	vecs     vectorCache

	extract PDFTextExtractor // PDF page text for the page index; nil = pdftotext
}

// New returns a Service backed by st.
func New(st *store.Store) *Service {
	return &Service{st: st, now: func() time.Time { return time.Now().UTC() }}
}

// Store exposes the underlying store (for backups and maintenance).
func (s *Service) Store() *store.Store { return s.st }

// --- conversions -----------------------------------------------------------

func dbID(u uuid.UUID) dbtype.UUID { return dbtype.UUID{UUID: u} }

func ns(s string) sql.NullString {
	s = strings.TrimSpace(s)
	return sql.NullString{String: s, Valid: s != ""}
}

func ni(n int) sql.NullInt64 { return sql.NullInt64{Int64: int64(n), Valid: n != 0} }

func nullInt(p *int) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*p), Valid: true}
}

func notFound(err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s: %w", what, ErrNotFound)
	}
	return err
}

// ShortID is the compact identifier shown in tables: the random tail of the
// UUIDv7. FindBook accepts it.
func ShortID(id uuid.UUID) string {
	s := id.String()
	return s[len(s)-8:]
}

// --- reads -----------------------------------------------------------------

// GetBook returns the full document of a book, including TOC and relations.
func (s *Service) GetBook(ctx context.Context, id uuid.UUID) (Book, error) {
	return loadBook(ctx, s.st.Queries, id)
}

// FindBook resolves a reference: a full UUID, an ISBN, or a unique suffix of
// an ID (at least 6 characters, as shown by ShortID).
func (s *Service) FindBook(ctx context.Context, ref string) (Book, error) {
	ref = strings.TrimSpace(ref)
	if id, err := uuid.Parse(ref); err == nil {
		return s.GetBook(ctx, id)
	}
	if n := NormalizeISBN(ref); ValidISBN13(n) || ValidISBN10(n) {
		row, err := s.st.GetBookByISBN(ctx, ns(n))
		if err == nil {
			return s.GetBook(ctx, row.ID.UUID)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Book{}, err
		}
	}
	if len(ref) >= 6 {
		rows, err := s.st.ListBooks(ctx)
		if err != nil {
			return Book{}, err
		}
		var matches []uuid.UUID
		for _, r := range rows {
			if strings.HasSuffix(r.ID.String(), strings.ToLower(ref)) {
				matches = append(matches, r.ID.UUID)
			}
		}
		switch len(matches) {
		case 1:
			return s.GetBook(ctx, matches[0])
		case 0:
		default:
			return Book{}, fmt.Errorf("book reference %q is ambiguous (%d matches)", ref, len(matches))
		}
	}
	return Book{}, fmt.Errorf("book %q: %w", ref, ErrNotFound)
}

func loadBook(ctx context.Context, q *db.Queries, id uuid.UUID) (Book, error) {
	row, err := q.GetBook(ctx, dbID(id))
	if err != nil {
		return Book{}, notFound(err, "book "+id.String())
	}
	areas, err := q.ListAreas(ctx)
	if err != nil {
		return Book{}, err
	}
	b := Book{
		ID:            row.ID.UUID,
		Title:         row.Title,
		Subtitle:      row.Subtitle.String,
		Edition:       row.Edition.String,
		Publisher:     row.Publisher.String,
		PublishedYear: int(row.PublishedYear.Int64),
		ISBN13:        row.Isbn13.String,
		ISBN10:        row.Isbn10.String,
		Language:      row.Language,
		PageCount:     int(row.PageCount.Int64),
		Level:         Level(row.Level.String),
		Description:   row.Description.String,
		Prerequisites: row.Prerequisites.String,
		SourceURL:     row.SourceUrl.String,
		NeedsReview:   row.NeedsReview,
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
		AddedAt:       addedAt(row),
		Authors:       []Contributor{},
		Topics:        []string{},
		Copies:        []Copy{},
	}
	for _, a := range areas {
		if a.ID == row.AreaID {
			b.Area = a.Slug
		}
	}
	if row.ReviewNotes.Valid {
		b.ReviewNotes = strings.Split(row.ReviewNotes.String, "\n")
	}
	if row.SeriesID.Valid {
		sr, err := q.GetSeries(ctx, row.SeriesID.UUID)
		if err != nil {
			return Book{}, err
		}
		b.Series = &SeriesRef{Name: sr.Name, Position: row.SeriesPosition.Float64}
	}

	authors, err := q.ListBookAuthors(ctx, row.ID)
	if err != nil {
		return Book{}, err
	}
	for _, a := range authors {
		b.Authors = append(b.Authors, Contributor{Name: a.Name, Role: a.Role})
	}

	topics, err := q.ListBookTopics(ctx, row.ID)
	if err != nil {
		return Book{}, err
	}
	for _, t := range topics {
		b.Topics = append(b.Topics, t.Slug)
		if t.IsPrimary {
			b.PrimaryTopic = t.Slug
		}
	}

	copies, err := q.ListCopies(ctx, row.ID)
	if err != nil {
		return Book{}, err
	}
	for _, c := range copies {
		b.Copies = append(b.Copies, Copy{
			Format: Format(c.Format), FilePath: c.FilePath.String, URL: c.Url.String,
			AcquiredOn: c.AcquiredOn.String, Notes: c.Notes.String,
		})
		if c.PageOffset.Valid {
			off := int(c.PageOffset.Int64)
			b.Copies[len(b.Copies)-1].PageOffset = &off
		}
	}

	switch w, err := q.GetWish(ctx, row.ID); {
	case err == nil:
		b.Wish = &Wish{Priority: w.Priority, Note: w.Note.String, AddedOn: w.AddedOn}
	case !errors.Is(err, sql.ErrNoRows):
		return Book{}, err
	}

	switch p, err := q.GetPaper(ctx, row.ID); {
	case err == nil:
		b.Paper = paperFrom(p)
	case !errors.Is(err, sql.ErrNoRows):
		return Book{}, err
	}

	toc, err := q.ListToc(ctx, row.ID)
	if err != nil {
		return Book{}, err
	}
	b.TOC = buildTOCTree(toc)

	out, err := q.ListOutgoingRelations(ctx, row.ID)
	if err != nil {
		return Book{}, err
	}
	for _, r := range out {
		b.Relations = append(b.Relations, Relation{Kind: RelationKind(r.Kind), BookID: r.BookID.UUID, Note: r.Note.String, Title: r.Title})
	}
	in, err := q.ListIncomingRelations(ctx, row.ID)
	if err != nil {
		return Book{}, err
	}
	for _, r := range in {
		b.IncomingRelations = append(b.IncomingRelations, Relation{Kind: RelationKind(r.Kind), BookID: r.BookID.UUID, Note: r.Note.String, Title: r.Title})
	}
	links, err := q.ListRelationLinks(ctx, row.ID)
	if err != nil {
		return Book{}, err
	}
	for _, l := range links {
		rels, other := b.Relations, l.ToBookID.UUID
		if l.ToBookID == row.ID {
			rels, other = b.IncomingRelations, l.FromBookID.UUID
		}
		for i := range rels {
			if rels[i].BookID == other && string(rels[i].Kind) == l.Kind {
				rels[i].Links = append(rels[i].Links, ChapterLink{FromEntry: parseEntryKey(l.FromEntry), ToEntry: parseEntryKey(l.ToEntry), Note: l.Note})
			}
		}
	}
	return b, nil
}

func paperFrom(p db.Paper) *Paper {
	return &Paper{Venue: p.Venue.String, DOI: p.Doi.String, ArXiv: p.Arxiv.String, EPrint: p.Eprint.String}
}

// buildTOCTree turns pre-ordered flat entries into a tree.
func buildTOCTree(rows []db.TocEntry) []TOCEntry {
	type node struct {
		e        TOCEntry
		children []*node
	}
	var roots []*node
	byID := map[uuid.UUID]*node{}
	for _, r := range rows {
		n := &node{e: TOCEntry{
			ID: r.ID.UUID, Kind: r.Kind, Label: r.Label.String, Title: r.Title,
			PageStart: int(r.PageStart.Int64), PageEnd: int(r.PageEnd.Int64),
		}}
		byID[r.ID.UUID] = n
		if p, ok := byID[r.ParentID.UUID.UUID]; r.ParentID.Valid && ok {
			p.children = append(p.children, n)
		} else {
			roots = append(roots, n)
		}
	}
	var conv func([]*node) []TOCEntry
	conv = func(ns []*node) []TOCEntry {
		if len(ns) == 0 {
			return nil
		}
		out := make([]TOCEntry, len(ns))
		for i, n := range ns {
			out[i] = n.e
			out[i].Children = conv(n.children)
		}
		return out
	}
	return conv(roots)
}

// --- writes ----------------------------------------------------------------

// SaveResult reports the outcome of a write.
type SaveResult struct {
	ID       uuid.UUID `json:"id"`
	Warnings []string  `json:"warnings,omitempty"`
}

// AddBook validates and stores a new book. A missing ID is generated.
func (s *Service) AddBook(ctx context.Context, b Book) (SaveResult, error) {
	if b.ID == uuid.Nil() {
		b.ID = uuid.NewV7()
	}
	return s.save(ctx, b, true)
}

// UpdateBook replaces a stored book with the given full document.
func (s *Service) UpdateBook(ctx context.Context, b Book) (SaveResult, error) {
	if b.ID == uuid.Nil() {
		return SaveResult{}, &ValidationError{Problems: []string{"id is required to update a book"}}
	}
	return s.save(ctx, b, false)
}

// DeleteBook removes a book and everything that belongs to it.
func (s *Service) DeleteBook(ctx context.Context, id uuid.UUID) error {
	return s.st.InTx(ctx, func(tx store.Tx) error {
		if _, err := tx.GetBook(ctx, dbID(id)); err != nil {
			return notFound(err, "book "+id.String())
		}
		if err := store.DeleteSearchRows(ctx, tx, dbID(id)); err != nil {
			return err
		}
		if err := tx.DeleteBook(ctx, dbID(id)); err != nil {
			return err
		}
		return tx.DeleteOrphanAuthors(ctx)
	})
}

func (s *Service) save(ctx context.Context, b Book, create bool) (SaveResult, error) {
	res := SaveResult{ID: b.ID}
	err := s.st.InTx(ctx, func(tx store.Tx) error {
		v, err := s.validate(ctx, tx.Queries, &b, create)
		if err != nil {
			return err
		}
		res.Warnings = v.warnings
		now := s.now()

		var seriesID dbtype.NullUUID
		var seriesPos sql.NullFloat64
		if b.Series != nil {
			sid, err := s.ensureSeries(ctx, tx.Queries, b.Series.Name, now)
			if err != nil {
				return err
			}
			seriesID = dbtype.Some(sid)
			seriesPos = sql.NullFloat64{Float64: b.Series.Position, Valid: b.Series.Position != 0}
		}

		id := dbID(b.ID)
		// Buying a wished book is when it arrives.
		bought := false
		if !create && b.Wish == nil {
			switch _, err := tx.GetWish(ctx, id); {
			case err == nil:
				bought = true
			case !errors.Is(err, sql.ErrNoRows):
				return err
			}
		}
		if create {
			err = tx.CreateBook(ctx, db.CreateBookParams{
				ID: id, Title: b.Title, Subtitle: ns(b.Subtitle), AreaID: v.areaID,
				Publisher: ns(b.Publisher), PublishedYear: ni(b.PublishedYear), Edition: ns(b.Edition),
				Isbn13: ns(b.ISBN13), Isbn10: ns(b.ISBN10), Language: b.Language, PageCount: ni(b.PageCount),
				Level: ns(string(b.Level)), Description: ns(b.Description), Prerequisites: ns(b.Prerequisites),
				SeriesID: seriesID, SeriesPosition: seriesPos, SourceUrl: ns(b.SourceURL),
				NeedsReview: b.NeedsReview, ReviewNotes: ns(strings.Join(b.ReviewNotes, "\n")),
				CreatedAt: now, UpdatedAt: now, AddedAt: sql.NullTime{Time: now, Valid: true},
			})
		} else {
			err = tx.UpdateBook(ctx, db.UpdateBookParams{
				ID: id, Title: b.Title, Subtitle: ns(b.Subtitle), AreaID: v.areaID,
				Publisher: ns(b.Publisher), PublishedYear: ni(b.PublishedYear), Edition: ns(b.Edition),
				Isbn13: ns(b.ISBN13), Isbn10: ns(b.ISBN10), Language: b.Language, PageCount: ni(b.PageCount),
				Level: ns(string(b.Level)), Description: ns(b.Description), Prerequisites: ns(b.Prerequisites),
				SeriesID: seriesID, SeriesPosition: seriesPos, SourceUrl: ns(b.SourceURL),
				NeedsReview: b.NeedsReview, ReviewNotes: ns(strings.Join(b.ReviewNotes, "\n")),
				UpdatedAt: now,
			})
		}
		if err == nil && bought {
			err = tx.SetAddedAt(ctx, db.SetAddedAtParams{ID: id, AddedAt: sql.NullTime{Time: now, Valid: true}})
		}
		if err != nil {
			return fmt.Errorf("store book: %w", err)
		}

		if err := s.replaceChildren(ctx, tx, b, v, now); err != nil {
			return err
		}
		if err := tx.DeleteOrphanAuthors(ctx); err != nil {
			return err
		}
		return indexBook(ctx, tx, b.ID)
	})
	return res, err
}

func (s *Service) replaceChildren(ctx context.Context, tx store.Tx, b Book, v validated, now time.Time) error {
	id := dbID(b.ID)

	if err := tx.DeleteBookAuthors(ctx, id); err != nil {
		return err
	}
	for i, a := range b.Authors {
		aid, err := s.ensureAuthor(ctx, tx.Queries, a.Name, now)
		if err != nil {
			return err
		}
		if err := tx.AddBookAuthor(ctx, db.AddBookAuthorParams{BookID: id, AuthorID: aid, Role: a.Role, Position: int64(i)}); err != nil {
			return fmt.Errorf("author %q: %w", a.Name, err)
		}
	}

	if err := tx.DeleteBookTopics(ctx, id); err != nil {
		return err
	}
	for i, slug := range b.Topics {
		if err := tx.AddBookTopic(ctx, db.AddBookTopicParams{BookID: id, TopicID: v.topicIDs[i], IsPrimary: slug == b.PrimaryTopic}); err != nil {
			return err
		}
	}

	if err := tx.DeletePaper(ctx, id); err != nil {
		return err
	}
	if p := b.Paper; p != nil {
		if err := tx.SavePaper(ctx, db.SavePaperParams{BookID: id, Venue: ns(p.Venue), Doi: ns(p.DOI), Arxiv: ns(p.ArXiv), Eprint: ns(p.EPrint)}); err != nil {
			return err
		}
	}
	if err := tx.DeleteWish(ctx, id); err != nil {
		return err
	}
	if w := b.Wish; w != nil {
		if err := tx.SaveWish(ctx, db.SaveWishParams{BookID: id, Priority: w.Priority, Note: ns(w.Note), AddedOn: w.AddedOn}); err != nil {
			return err
		}
	}
	if err := tx.DeleteCopies(ctx, id); err != nil {
		return err
	}
	for _, c := range b.Copies {
		if err := tx.AddCopy(ctx, db.AddCopyParams{
			ID: dbtype.NewV7(), BookID: id, Format: string(c.Format), FilePath: ns(c.FilePath),
			Url: ns(c.URL), AcquiredOn: ns(c.AcquiredOn), Notes: ns(c.Notes), CreatedAt: now,
			PageOffset: nullInt(c.PageOffset),
		}); err != nil {
			return err
		}
	}

	// TOC entries keep their IDs across updates when the document carries
	// them, so references to entries (embeddings, notes) survive edits.
	if err := tx.DeleteToc(ctx, id); err != nil {
		return err
	}
	ordinal := 0
	var insert func(entries []TOCEntry, parent dbtype.NullUUID, depth int) error
	insert = func(entries []TOCEntry, parent dbtype.NullUUID, depth int) error {
		for _, e := range entries {
			eid := e.ID
			if eid == uuid.Nil() {
				eid = uuid.NewV7()
			}
			if err := tx.AddTocEntry(ctx, db.AddTocEntryParams{
				ID: dbID(eid), BookID: id, ParentID: parent, Ordinal: int64(ordinal), Depth: int64(depth),
				Kind: e.Kind, Label: ns(e.Label), Title: e.Title, PageStart: ni(e.PageStart), PageEnd: ni(e.PageEnd),
			}); err != nil {
				return fmt.Errorf("toc entry %q: %w", e.Title, err)
			}
			ordinal++
			if err := insert(e.Children, dbtype.Some(dbID(eid)), depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := insert(b.TOC, dbtype.NullUUID{}, 0); err != nil {
		return err
	}

	if err := tx.DeleteOutgoingRelations(ctx, id); err != nil {
		return err
	}
	for _, r := range b.Relations {
		if err := tx.AddRelation(ctx, db.AddRelationParams{
			FromBookID: id, ToBookID: dbID(r.BookID), Kind: string(r.Kind), Note: ns(r.Note), CreatedAt: now,
		}); err != nil {
			return fmt.Errorf("relation to %s: %w", r.BookID, err)
		}
		for _, l := range r.Links {
			if err := saveLink(ctx, tx.Queries, b.ID, r.Kind, r.BookID, l, now); err != nil {
				return fmt.Errorf("chapter link to %s: %w", r.BookID, err)
			}
		}
	}
	return nil
}

func (s *Service) ensureAuthor(ctx context.Context, q *db.Queries, name string, now time.Time) (dbtype.UUID, error) {
	a, err := q.GetAuthorByName(ctx, name)
	if err == nil {
		return a.ID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return dbtype.UUID{}, err
	}
	id := dbtype.NewV7()
	return id, q.CreateAuthor(ctx, db.CreateAuthorParams{ID: id, Name: name, SortName: sortName(name), CreatedAt: now})
}

func (s *Service) ensureSeries(ctx context.Context, q *db.Queries, name string, now time.Time) (dbtype.UUID, error) {
	sr, err := q.GetSeriesByName(ctx, name)
	if err == nil {
		return sr.ID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return dbtype.UUID{}, err
	}
	id := dbtype.NewV7()
	return id, q.CreateSeries(ctx, db.CreateSeriesParams{ID: id, Name: name, CreatedAt: now})
}

// sortName turns "Sheldon Axler" into "Axler, Sheldon".
func sortName(name string) string {
	parts := strings.Fields(name)
	if len(parts) < 2 {
		return name
	}
	return parts[len(parts)-1] + ", " + strings.Join(parts[:len(parts)-1], " ")
}
