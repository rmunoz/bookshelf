package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/db"
	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// Usage — what the user reads and writes about their books — is kept apart
// from the catalog (what they own): it lives in its own tables and is not
// part of the book document or of export/import.

// ReadingStatus is where a book stands for the user.
type ReadingStatus string

const (
	ReadingWant      ReadingStatus = "want"      // on the to-read pile
	ReadingNow       ReadingStatus = "reading"   // in progress
	ReadingFinished  ReadingStatus = "finished"  // read cover to cover (or as far as intended)
	ReadingAbandoned ReadingStatus = "abandoned" // stopped for good
	ReadingReference ReadingStatus = "reference" // consulted, not read linearly
)

// ReadingStatuses lists the valid statuses.
var ReadingStatuses = []ReadingStatus{ReadingWant, ReadingNow, ReadingFinished, ReadingAbandoned, ReadingReference}

// Reading is one pass through a book. Re-reading a book starts a new one.
type Reading struct {
	ID         uuid.UUID     `json:"id"`
	BookID     uuid.UUID     `json:"book_id"`
	Status     ReadingStatus `json:"status"`
	StartedOn  string        `json:"started_on,omitempty"`
	FinishedOn string        `json:"finished_on,omitempty"`
	Rating     int           `json:"rating,omitzero"` // 1–5
	UpdatedAt  time.Time     `json:"updated_at"`
}

// ReadingChange updates where a book stands.
type ReadingChange struct {
	Status ReadingStatus
	// Date is when it happened (YYYY-MM-DD or YYYY-MM); default today. It is
	// the start date for "reading" and the end date for "finished" and
	// "abandoned".
	Date   string
	Rating int  // 1–5; 0 keeps the current rating
	New    bool // start a new reading (a re-read) instead of updating the latest
}

var dateRE = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])(-(0[1-9]|[12]\d|3[01]))?$`)

func readingFrom(r db.Reading) Reading {
	return Reading{
		ID: r.ID.UUID, BookID: r.BookID.UUID, Status: ReadingStatus(r.Status),
		StartedOn: r.StartedOn.String, FinishedOn: r.FinishedOn.String,
		Rating: int(r.Rating.Int64), UpdatedAt: r.UpdatedAt,
	}
}

// SetReading records a change of reading status for a book and returns the
// resulting reading. It updates the latest reading while it is still open
// (want or reading), and otherwise starts a new one — unless the latest is
// already closed with the same status, which is treated as a correction.
func (s *Service) SetReading(ctx context.Context, bookID uuid.UUID, ch ReadingChange) (Reading, error) {
	if !slices.Contains(ReadingStatuses, ch.Status) {
		return Reading{}, fmt.Errorf("unknown reading status %q (want %v)", ch.Status, ReadingStatuses)
	}
	if ch.Date == "" {
		ch.Date = s.now().Format(time.DateOnly)
	}
	if !dateRE.MatchString(ch.Date) {
		return Reading{}, fmt.Errorf("date %q: want YYYY-MM-DD or YYYY-MM", ch.Date)
	}
	if ch.Rating < 0 || ch.Rating > 5 {
		return Reading{}, errors.New("rating must be between 1 and 5")
	}
	var out Reading
	err := s.st.InTx(ctx, func(tx store.Tx) error {
		if _, err := tx.GetBook(ctx, dbID(bookID)); err != nil {
			return notFound(err, "book")
		}
		rows, err := tx.ListBookReadings(ctx, dbID(bookID))
		if err != nil {
			return err
		}
		now := s.now()
		var cur db.Reading
		update := false
		if len(rows) > 0 && !ch.New {
			cur = rows[0]
			open := cur.Status == string(ReadingWant) || cur.Status == string(ReadingNow)
			update = open || cur.Status == string(ch.Status)
		}
		if !update {
			cur = db.Reading{ID: dbtype.NewV7(), BookID: dbID(bookID), CreatedAt: now}
		}
		prev := cur.Status
		cur.Status = string(ch.Status)
		switch ch.Status {
		case ReadingNow:
			if !cur.StartedOn.Valid || prev != string(ReadingNow) {
				cur.StartedOn = ns(ch.Date)
			}
			cur.FinishedOn = sql.NullString{}
		case ReadingFinished, ReadingAbandoned:
			cur.FinishedOn = ns(ch.Date)
		}
		if ch.Rating > 0 {
			cur.Rating = sql.NullInt64{Int64: int64(ch.Rating), Valid: true}
		}
		cur.UpdatedAt = now
		if update {
			err = tx.UpdateReading(ctx, db.UpdateReadingParams{
				Status: cur.Status, StartedOn: cur.StartedOn, FinishedOn: cur.FinishedOn,
				Rating: cur.Rating, UpdatedAt: now, ID: cur.ID,
			})
		} else {
			err = tx.AddReading(ctx, db.AddReadingParams{
				ID: cur.ID, BookID: cur.BookID, Status: cur.Status, StartedOn: cur.StartedOn,
				FinishedOn: cur.FinishedOn, Rating: cur.Rating, CreatedAt: now, UpdatedAt: now,
			})
		}
		out = readingFrom(cur)
		return err
	})
	return out, err
}

// Readings returns a book's readings, newest first.
func (s *Service) Readings(ctx context.Context, bookID uuid.UUID) ([]Reading, error) {
	rows, err := s.st.ListBookReadings(ctx, dbID(bookID))
	if err != nil {
		return nil, err
	}
	out := make([]Reading, len(rows))
	for i, r := range rows {
		out[i] = readingFrom(r)
	}
	return out, nil
}

// DeleteReading removes one reading (e.g. one recorded by mistake).
func (s *Service) DeleteReading(ctx context.Context, id uuid.UUID) error {
	n, err := s.st.DeleteReading(ctx, dbID(id))
	if err == nil && n == 0 {
		err = fmt.Errorf("reading %s: %w", id, ErrNotFound)
	}
	return err
}

// ShelfItem is a book with its latest reading.
type ShelfItem struct {
	Book    BookSummary `json:"book"`
	Reading Reading     `json:"reading"`
	// Percent read, for books being read with something marked.
	Percent *int `json:"percent,omitempty"`
}

// ReadingLog lists books by their latest reading, most recently updated
// first, optionally only those with the given status.
func (s *Service) ReadingLog(ctx context.Context, status ReadingStatus) ([]ShelfItem, error) {
	books, err := s.summaries(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]BookSummary, len(books))
	for _, b := range books {
		byID[b.ID] = b
	}
	rows, err := s.st.ListLatestReadings(ctx)
	if err != nil {
		return nil, err
	}
	out := []ShelfItem{}
	for _, r := range rows {
		if status != "" && r.Status != string(status) {
			continue
		}
		item := ShelfItem{Book: byID[r.BookID.UUID], Reading: readingFrom(r)}
		if r.Status == string(ReadingNow) {
			p, err := s.BookProgress(ctx, r.BookID.UUID)
			if err != nil {
				return nil, err
			}
			if p != nil {
				item.Percent = &p.Percent
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// Note is something the user wrote about a book or one of its TOC entries.
type Note struct {
	ID         uuid.UUID `json:"id"`
	BookID     uuid.UUID `json:"book_id"`
	BookTitle  string    `json:"book_title,omitempty"`
	EntryID    uuid.UUID `json:"entry_id,omitzero"`
	EntryLabel string    `json:"entry_label,omitempty"`
	EntryTitle string    `json:"entry_title,omitempty"`
	// Body is the user's own words in their original language (Lang), only
	// cleaned up for punctuation. BodyEN is an English rendering made when
	// the note was saved, empty for English notes; it only serves search.
	Body      string    `json:"body"`
	Lang      string    `json:"lang"`
	BodyEN    string    `json:"body_en,omitempty"`
	Source    string    `json:"source"`        // typed, voice or other
	Page      int       `json:"page,omitzero"` // printed page the note refers to
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// NoteInput is what the user wrote and how it should be filed.
type NoteInput struct {
	Entry  string // TOC entry: id, label ("3.2") or exact title; empty for the whole book
	Body   string // the note in its original language
	Lang   string // language of Body (ISO 639-1, e.g. "es"); default "en"
	BodyEN string // English rendering when Lang is not "en"
	Source string // typed (default), voice or other
	Page   int    // printed page, optional
}

var noteSources = []string{"typed", "voice", "other"}

// normalize validates and cleans an input; the zero values get defaults.
func (in *NoteInput) normalize() error {
	in.Body = strings.TrimSpace(in.Body)
	if in.Body == "" {
		return errors.New("empty note")
	}
	in.Lang = strings.ToLower(strings.TrimSpace(in.Lang))
	if in.Lang == "" {
		in.Lang = "en"
	}
	if l := len(in.Lang); l < 2 || l > 3 || strings.Trim(in.Lang, "abcdefghijklmnopqrstuvwxyz") != "" {
		return fmt.Errorf("invalid note language %q (use an ISO 639-1 code such as en or es)", in.Lang)
	}
	in.BodyEN = strings.TrimSpace(in.BodyEN)
	if in.Lang == "en" {
		in.BodyEN = "" // the body is already English
	}
	in.Source = strings.ToLower(strings.TrimSpace(in.Source))
	if in.Source == "" {
		in.Source = "typed"
	}
	if !slices.Contains(noteSources, in.Source) {
		return fmt.Errorf("invalid note source %q (typed, voice or other)", in.Source)
	}
	if in.Page < 0 {
		return errors.New("invalid page")
	}
	return nil
}

// searchText is the text a note is embedded and shown in search from: the
// English rendering when there is one, else the body.
func (n Note) searchText() string {
	if n.BodyEN != "" {
		return n.BodyEN
	}
	return n.Body
}

func noteFromRow(r db.Note, b Book, entries map[uuid.UUID]TOCEntry) Note {
	n := Note{
		ID: r.ID.UUID, BookID: b.ID, BookTitle: b.Title, Body: r.Body, Lang: r.Lang, BodyEN: r.BodyEn.String,
		Source: r.Source, Page: int(r.Page.Int64), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.TocEntryID.Valid {
		if e, ok := entries[r.TocEntryID.UUID.UUID]; ok {
			n.EntryID, n.EntryLabel, n.EntryTitle = e.ID, e.Label, e.Title
		}
	}
	return n
}

// resolveEntry finds a TOC entry of a book by id, label ("3.2") or exact
// title (case-insensitive).
func resolveEntry(toc []TOCEntry, ref string) (TOCEntry, bool) {
	ref = strings.TrimSpace(ref)
	id, idErr := uuid.Parse(ref)
	var found TOCEntry
	var walk func([]TOCEntry) bool
	walk = func(es []TOCEntry) bool {
		for _, e := range es {
			if (idErr == nil && e.ID == id) || (e.Label != "" && e.Label == ref) || strings.EqualFold(e.Title, ref) {
				found = e
				return true
			}
			if walk(e.Children) {
				return true
			}
		}
		return false
	}
	ok := walk(toc)
	return found, ok
}

func entryIndex(toc []TOCEntry) map[uuid.UUID]TOCEntry {
	m := map[uuid.UUID]TOCEntry{}
	var walk func([]TOCEntry)
	walk = func(es []TOCEntry) {
		for _, e := range es {
			m[e.ID] = e
			walk(e.Children)
		}
	}
	walk(toc)
	return m
}

// AddNote adds a note to a book, attached to a TOC entry when in.Entry is
// not empty (an entry id, label such as "3.2", or exact title).
func (s *Service) AddNote(ctx context.Context, bookID uuid.UUID, in NoteInput) (Note, error) {
	if err := in.normalize(); err != nil {
		return Note{}, err
	}
	b, err := s.GetBook(ctx, bookID)
	if err != nil {
		return Note{}, err
	}
	n := Note{
		ID: uuid.NewV7(), BookID: b.ID, BookTitle: b.Title, Body: in.Body, Lang: in.Lang, BodyEN: in.BodyEN,
		Source: in.Source, Page: in.Page,
	}
	var entryID dbtype.NullUUID
	if strings.TrimSpace(in.Entry) != "" {
		e, ok := resolveEntry(b.TOC, in.Entry)
		if !ok {
			return Note{}, fmt.Errorf("no TOC entry %q in %q: %w", in.Entry, b.Title, ErrNotFound)
		}
		entryID = dbtype.Some(dbID(e.ID))
		n.EntryID, n.EntryLabel, n.EntryTitle = e.ID, e.Label, e.Title
	}
	now := s.now()
	n.CreatedAt, n.UpdatedAt = now, now
	err = s.st.AddNote(ctx, db.AddNoteParams{
		ID: dbID(n.ID), BookID: dbID(b.ID), TocEntryID: entryID, Body: n.Body, Lang: n.Lang,
		BodyEn: ns(n.BodyEN), Source: n.Source, Page: ni(n.Page), CreatedAt: now, UpdatedAt: now,
	})
	return n, err
}

// Notes returns a book's notes, oldest first, with their TOC entries.
func (s *Service) Notes(ctx context.Context, bookID uuid.UUID) ([]Note, error) {
	b, err := s.GetBook(ctx, bookID)
	if err != nil {
		return nil, err
	}
	rows, err := s.st.ListBookNotes(ctx, dbID(bookID))
	if err != nil {
		return nil, err
	}
	entries := entryIndex(b.TOC)
	out := make([]Note, len(rows))
	for i, r := range rows {
		out[i] = noteFromRow(r, b, entries)
	}
	return out, nil
}

// RecentNotes returns the latest notes across all books.
func (s *Service) RecentNotes(ctx context.Context, limit int) ([]Note, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.st.ListRecentNotes(ctx, int64(limit))
	if err != nil {
		return nil, err
	}
	out := make([]Note, len(rows))
	for i, r := range rows {
		out[i] = Note{
			ID: r.ID.UUID, BookID: r.BookID.UUID, BookTitle: r.BookTitle, Body: r.Body, Lang: r.Lang, BodyEN: r.BodyEn.String,
			Source: r.Source, Page: int(r.Page.Int64), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
		if r.TocEntryID.Valid && r.EntryTitle != "" {
			out[i].EntryID, out[i].EntryLabel, out[i].EntryTitle = r.TocEntryID.UUID.UUID, r.EntryLabel, r.EntryTitle
		}
	}
	return out, nil
}

// FindNote resolves a note by full id or by a unique id suffix (≥ 6 chars).
func (s *Service) FindNote(ctx context.Context, ref string) (uuid.UUID, error) {
	if id, err := uuid.Parse(ref); err == nil {
		return id, nil
	}
	ref = strings.ToLower(strings.TrimSpace(ref))
	if len(ref) < 6 {
		return uuid.UUID{}, fmt.Errorf("note %q: %w", ref, ErrNotFound)
	}
	notes, err := s.RecentNotes(ctx, 100000)
	if err != nil {
		return uuid.UUID{}, err
	}
	var match []uuid.UUID
	for _, n := range notes {
		if strings.HasSuffix(n.ID.String(), ref) {
			match = append(match, n.ID)
		}
	}
	switch len(match) {
	case 1:
		return match[0], nil
	case 0:
		return uuid.UUID{}, fmt.Errorf("note %q: %w", ref, ErrNotFound)
	}
	return uuid.UUID{}, fmt.Errorf("note %q is ambiguous", ref)
}

// UpdateNote replaces a note's text, language and English rendering (its
// entry, source and page stay as they were).
func (s *Service) UpdateNote(ctx context.Context, id uuid.UUID, in NoteInput) error {
	if err := in.normalize(); err != nil {
		return err
	}
	n, err := s.st.UpdateNote(ctx, db.UpdateNoteParams{
		Body: in.Body, Lang: in.Lang, BodyEn: ns(in.BodyEN), UpdatedAt: s.now(), ID: dbID(id),
	})
	if err == nil && n == 0 {
		err = fmt.Errorf("note %s: %w", id, ErrNotFound)
	}
	return err
}

// DeleteNote removes a note.
func (s *Service) DeleteNote(ctx context.Context, id uuid.UUID) error {
	n, err := s.st.DeleteNote(ctx, dbID(id))
	if err == nil && n == 0 {
		err = fmt.Errorf("note %s: %w", id, ErrNotFound)
	}
	return err
}
