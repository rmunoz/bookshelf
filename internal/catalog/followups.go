package catalog

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/db"
	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// A follow-up is something the user said they wanted to come back to, with
// what they own that covers it. Like notes it is usage, not catalog.

// FollowUpKind says what coming back means.
type FollowUpKind string

// Follow-up kinds.
const (
	FollowUpDeeper   FollowUpKind = "deeper"   // go deeper into a topic
	FollowUpQuestion FollowUpKind = "question" // an open question
	FollowUpPractice FollowUpKind = "practice" // exercises, drawing something
)

// FollowUpKinds lists the valid kinds.
var FollowUpKinds = []FollowUpKind{FollowUpDeeper, FollowUpQuestion, FollowUpPractice}

// FollowUpStatus says whether a follow-up is still pending.
type FollowUpStatus string

// Follow-up statuses.
const (
	FollowUpOpen    FollowUpStatus = "open"
	FollowUpDone    FollowUpStatus = "done"
	FollowUpDropped FollowUpStatus = "dropped"
)

// FollowUpTarget is what covers a follow-up.
type FollowUpTarget struct {
	BookID uuid.UUID `json:"book_id"`
	Title  string    `json:"title"`
	Entry  *EntryRef `json:"entry,omitempty"` // nil for the whole book or paper
	Wished bool      `json:"wished,omitzero"` // on the wish list, not owned
}

// FollowUp is one thing to come back to.
type FollowUp struct {
	ID        uuid.UUID    `json:"id"`
	BookID    uuid.UUID    `json:"book_id"` // where it came from
	BookTitle string       `json:"book_title"`
	Entry     *EntryRef    `json:"entry,omitempty"`
	NoteID    uuid.UUID    `json:"note_id,omitzero"`
	Kind      FollowUpKind `json:"kind"`
	Text      string       `json:"text"`
	// Target is nil when nothing in the library covers it.
	Target     *FollowUpTarget `json:"target,omitempty"`
	Status     FollowUpStatus  `json:"status"`
	Resolution string          `json:"resolution,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	ClosedOn   string          `json:"closed_on,omitempty"`
}

// FollowUpInput is a follow-up as it is written: books, entries and notes are
// references.
type FollowUpInput struct {
	Book        string `json:"book" jsonschema:"book it came from: id, short id or ISBN"`
	Entry       string `json:"entry,omitempty" jsonschema:"chapter or section it came from: entry id, label or exact title; default the note's"`
	Note        string `json:"note_id,omitempty" jsonschema:"id of the note that says it"`
	Kind        string `json:"kind" jsonschema:"deeper (go further into a topic), question (open question) or practice (exercises, drawing something)"`
	Text        string `json:"text" jsonschema:"one line in English saying what to come back to"`
	TargetBook  string `json:"target_book,omitempty" jsonschema:"book or paper that covers it; empty when nothing owned does"`
	TargetEntry string `json:"target_entry,omitempty" jsonschema:"chapter or section of target_book; empty for all of it"`
}

// FollowUpFilter selects follow-ups.
type FollowUpFilter struct {
	Status FollowUpStatus // empty for every status
	Book   uuid.UUID      // from or about this book; zero for all
}

// FollowUpChange closes, reopens or repoints a follow-up.
type FollowUpChange struct {
	Status     FollowUpStatus // empty to leave it
	Resolution string         // how it was settled, optional
	Date       string         // YYYY-MM-DD or YYYY-MM; default today
	// TargetBook repoints it, with TargetEntry; "none" removes the target.
	TargetBook  string
	TargetEntry string
}

// target resolves what a follow-up points to.
func (s *Service) target(ctx context.Context, book, entry string) (id, entryID dbtype.NullUUID, err error) {
	if strings.TrimSpace(book) == "" {
		if strings.TrimSpace(entry) != "" {
			err = errors.New("a target entry needs a target book")
		}
		return id, entryID, err
	}
	b, err := s.FindBook(ctx, book)
	if err != nil {
		return id, entryID, fmt.Errorf("target %q: %w", book, err)
	}
	id = dbtype.Some(dbID(b.ID))
	if strings.TrimSpace(entry) == "" {
		return id, entryID, nil
	}
	e, ok := resolveEntry(b.TOC, entry)
	if !ok {
		return id, entryID, fmt.Errorf("no TOC entry %q in %q: %w", entry, b.Title, ErrNotFound)
	}
	return id, dbtype.Some(dbID(e.ID)), nil
}

func (s *Service) followUpParams(ctx context.Context, in FollowUpInput) (db.AddFollowUpParams, error) {
	var p db.AddFollowUpParams
	kind := FollowUpKind(strings.ToLower(strings.TrimSpace(in.Kind)))
	if !slices.Contains(FollowUpKinds, kind) {
		return p, fmt.Errorf("invalid follow-up kind %q (want %v)", in.Kind, FollowUpKinds)
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return p, errors.New("a follow-up needs a text")
	}
	b, err := s.FindBook(ctx, in.Book)
	if err != nil {
		return p, fmt.Errorf("book %q: %w", in.Book, err)
	}
	p = db.AddFollowUpParams{ID: dbtype.NewV7(), BookID: dbID(b.ID), Kind: string(kind), Body: text, CreatedAt: s.now()}
	entry := strings.TrimSpace(in.Entry)
	if strings.TrimSpace(in.Note) != "" {
		id, err := s.FindNote(ctx, in.Note)
		if err != nil {
			return p, err
		}
		notes, err := s.Notes(ctx, b.ID)
		if err != nil {
			return p, err
		}
		i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == id })
		if i < 0 {
			return p, fmt.Errorf("note %q is not on %q: %w", in.Note, b.Title, ErrNotFound)
		}
		p.NoteID = dbtype.Some(dbID(id))
		if entry == "" && notes[i].EntryID != (uuid.UUID{}) {
			entry = notes[i].EntryID.String()
		}
	}
	if entry != "" {
		e, ok := resolveEntry(b.TOC, entry)
		if !ok {
			return p, fmt.Errorf("no TOC entry %q in %q: %w", entry, b.Title, ErrNotFound)
		}
		p.TocEntryID = dbtype.Some(dbID(e.ID))
	}
	p.TargetBookID, p.TargetEntryID, err = s.target(ctx, in.TargetBook, in.TargetEntry)
	return p, err
}

// AddFollowUps records several follow-ups, all or none.
func (s *Service) AddFollowUps(ctx context.Context, in []FollowUpInput) ([]FollowUp, error) {
	if len(in) == 0 {
		return nil, errors.New("no follow-ups given")
	}
	params := make([]db.AddFollowUpParams, len(in))
	for i, f := range in {
		var err error
		if params[i], err = s.followUpParams(ctx, f); err != nil {
			return nil, fmt.Errorf("follow-up %d: %w", i+1, err)
		}
	}
	err := s.st.InTx(ctx, func(tx store.Tx) error {
		for _, p := range params {
			if err := tx.AddFollowUp(ctx, p); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	all, err := s.FollowUps(ctx, FollowUpFilter{})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(f FollowUp) bool {
		return !slices.ContainsFunc(params, func(p db.AddFollowUpParams) bool { return p.ID.UUID == f.ID })
	}), nil
}

// FollowUps lists follow-ups, oldest first.
func (s *Service) FollowUps(ctx context.Context, filter FollowUpFilter) ([]FollowUp, error) {
	rows, err := s.st.ListFollowUps(ctx)
	if err != nil {
		return nil, err
	}
	books := map[uuid.UUID]Book{}
	book := func(id uuid.UUID) (Book, error) {
		if b, ok := books[id]; ok {
			return b, nil
		}
		b, err := s.GetBook(ctx, id)
		books[id] = b
		return b, err
	}
	ref := func(b Book, id dbtype.NullUUID) *EntryRef {
		if !id.Valid {
			return nil
		}
		// An entry dropped from the TOC reads as the whole book.
		e, ok := entryIndex(b.TOC)[id.UUID.UUID]
		if !ok {
			return nil
		}
		return &EntryRef{ID: e.ID, Label: e.Label, Title: e.Title, PageStart: e.PageStart}
	}
	out := []FollowUp{}
	for _, r := range rows {
		if filter.Status != "" && r.Status != string(filter.Status) {
			continue
		}
		if filter.Book != (uuid.UUID{}) && r.BookID.UUID != filter.Book && (!r.TargetBookID.Valid || r.TargetBookID.UUID.UUID != filter.Book) {
			continue
		}
		b, err := book(r.BookID.UUID)
		if err != nil {
			return nil, err
		}
		f := FollowUp{
			ID: r.ID.UUID, BookID: b.ID, BookTitle: b.Title, Entry: ref(b, r.TocEntryID), Kind: FollowUpKind(r.Kind),
			Text: r.Body, Status: FollowUpStatus(r.Status), Resolution: r.Resolution.String,
			CreatedAt: r.CreatedAt, ClosedOn: r.ClosedOn.String,
		}
		if r.NoteID.Valid {
			f.NoteID = r.NoteID.UUID.UUID
		}
		if r.TargetBookID.Valid {
			t, err := book(r.TargetBookID.UUID.UUID)
			if err != nil {
				return nil, err
			}
			f.Target = &FollowUpTarget{BookID: t.ID, Title: t.Title, Entry: ref(t, r.TargetEntryID), Wished: t.Wish != nil}
		}
		out = append(out, f)
	}
	return out, nil
}

// FindFollowUp resolves a follow-up by full id or by a unique id suffix (≥ 6
// chars).
func (s *Service) FindFollowUp(ctx context.Context, ref string) (uuid.UUID, error) {
	ref = strings.ToLower(strings.TrimSpace(ref))
	rows, err := s.st.ListFollowUps(ctx)
	if err != nil {
		return uuid.UUID{}, err
	}
	var match []uuid.UUID
	for _, r := range rows {
		if len(ref) >= 6 && strings.HasSuffix(r.ID.UUID.String(), ref) {
			match = append(match, r.ID.UUID)
		}
	}
	switch len(match) {
	case 1:
		return match[0], nil
	case 0:
		return uuid.UUID{}, fmt.Errorf("follow-up %q: %w", ref, ErrNotFound)
	}
	return uuid.UUID{}, fmt.Errorf("follow-up %q is ambiguous", ref)
}

// UpdateFollowUp closes, reopens or repoints a follow-up and returns it.
func (s *Service) UpdateFollowUp(ctx context.Context, id uuid.UUID, ch FollowUpChange) (FollowUp, error) {
	switch ch.Status {
	case "", FollowUpOpen, FollowUpDone, FollowUpDropped:
	default:
		return FollowUp{}, fmt.Errorf("invalid follow-up status %q (open, done, dropped)", ch.Status)
	}
	if ch.Date == "" {
		ch.Date = s.now().Format(time.DateOnly)
	}
	if !dateRE.MatchString(ch.Date) {
		return FollowUp{}, fmt.Errorf("date %q: want YYYY-MM-DD or YYYY-MM", ch.Date)
	}
	rows, err := s.st.ListFollowUps(ctx)
	if err != nil {
		return FollowUp{}, err
	}
	i := slices.IndexFunc(rows, func(r db.FollowUp) bool { return r.ID.UUID == id })
	if i < 0 {
		return FollowUp{}, fmt.Errorf("follow-up %s: %w", id, ErrNotFound)
	}
	r := rows[i]
	p := db.UpdateFollowUpParams{
		ID: r.ID, Status: r.Status, Resolution: r.Resolution, ClosedOn: r.ClosedOn,
		TargetBookID: r.TargetBookID, TargetEntryID: r.TargetEntryID,
	}
	if ch.Status != "" {
		p.Status = string(ch.Status)
		if ch.Status == FollowUpOpen {
			p.Resolution, p.ClosedOn = ns(""), ns("")
		} else {
			p.ClosedOn = ns(ch.Date)
		}
	}
	if note := strings.TrimSpace(ch.Resolution); note != "" {
		p.Resolution = ns(note)
	}
	switch {
	case ch.TargetBook == "none":
		p.TargetBookID, p.TargetEntryID = dbtype.NullUUID{}, dbtype.NullUUID{}
	case ch.TargetBook != "" || ch.TargetEntry != "":
		if p.TargetBookID, p.TargetEntryID, err = s.target(ctx, ch.TargetBook, ch.TargetEntry); err != nil {
			return FollowUp{}, err
		}
	}
	if err := s.st.UpdateFollowUp(ctx, p); err != nil {
		return FollowUp{}, err
	}
	all, err := s.FollowUps(ctx, FollowUpFilter{})
	if err != nil {
		return FollowUp{}, err
	}
	return all[slices.IndexFunc(all, func(f FollowUp) bool { return f.ID == id })], nil
}

// FollowUpsUnder keeps the follow-ups that come from, or point to, root or
// something below it in the given book.
func FollowUpsUnder(all []FollowUp, book uuid.UUID, root TOCEntry) []FollowUp {
	in := entryIndex([]TOCEntry{root})
	has := func(e *EntryRef) bool {
		if e == nil {
			return false
		}
		_, ok := in[e.ID]
		return ok
	}
	var out []FollowUp
	for _, f := range all {
		if (f.BookID == book && has(f.Entry)) || (f.Target != nil && f.Target.BookID == book && has(f.Target.Entry)) {
			out = append(out, f)
		}
	}
	return out
}

// readyFollowUps returns the open follow-ups whose target in b is done with
// the new marks and was not with the old ones.
func (s *Service) readyFollowUps(ctx context.Context, b Book, old, now marks) ([]FollowUp, error) {
	open, err := s.FollowUps(ctx, FollowUpFilter{Status: FollowUpOpen, Book: b.ID})
	if err != nil {
		return nil, err
	}
	_, before, wholeBefore := progressOf(b.TOC, old)
	_, after, wholeAfter := progressOf(b.TOC, now)
	var out []FollowUp
	for _, f := range open {
		if f.Target == nil || f.Target.BookID != b.ID {
			continue
		}
		was, is := wholeBefore.state, wholeAfter.state
		if f.Target.Entry != nil {
			was, is = before[f.Target.Entry.ID].state, after[f.Target.Entry.ID].state
		}
		if was != ProgressDone && is == ProgressDone {
			out = append(out, f)
		}
	}
	return out, nil
}
