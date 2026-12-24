package catalog

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/db"
)

// ChapterLink connects a chapter or section of one book of a relation to one
// of the other. A zero entry stands for the whole book or paper.
type ChapterLink struct {
	FromEntry uuid.UUID `json:"from_entry,omitzero"`
	ToEntry   uuid.UUID `json:"to_entry,omitzero"`
	Note      string    `json:"note"`
}

// EntryRef names a TOC entry.
type EntryRef struct {
	ID        uuid.UUID `json:"id"`
	Label     string    `json:"label,omitempty"`
	Title     string    `json:"title"`
	PageStart int       `json:"page_start,omitzero"`
}

// BookLink is a chapter link seen from one of its two books.
type BookLink struct {
	Entry      *EntryRef    `json:"entry,omitempty"` // in this book
	BookID     uuid.UUID    `json:"book_id"`         // the other book
	Title      string       `json:"title"`
	OtherEntry *EntryRef    `json:"other_entry,omitempty"`
	Kind       RelationKind `json:"kind"`
	Incoming   bool         `json:"incoming,omitzero"` // the relation starts at the other book
	Note       string       `json:"note"`
	// Read says whether the user has read the other side.
	Read bool `json:"read"`
}

// entryKey is how a link stores one of its entries.
func entryKey(id uuid.UUID) string {
	if id == uuid.Nil() {
		return ""
	}
	return id.String()
}

func parseEntryKey(k string) uuid.UUID {
	id, err := uuid.Parse(k)
	if err != nil {
		return uuid.Nil()
	}
	return id
}

func saveLink(ctx context.Context, q *db.Queries, from uuid.UUID, kind RelationKind, to uuid.UUID, l ChapterLink, now time.Time) error {
	return q.SaveRelationLink(ctx, db.SaveRelationLinkParams{
		FromBookID: dbID(from), ToBookID: dbID(to), Kind: string(kind),
		FromEntry: entryKey(l.FromEntry), ToEntry: entryKey(l.ToEntry), Note: l.Note, CreatedAt: now,
	})
}

// linkEnds resolves the entries of a link, given as an id, a label such as
// "3.2" or an exact title; empty means the whole book.
func (s *Service) linkEnds(ctx context.Context, from, to uuid.UUID, fromRef, toRef string) (ChapterLink, error) {
	var l ChapterLink
	if strings.TrimSpace(fromRef) == "" && strings.TrimSpace(toRef) == "" {
		return l, errors.New("a chapter link needs a chapter on at least one side")
	}
	for _, end := range []struct {
		book uuid.UUID
		ref  string
		id   *uuid.UUID
	}{{from, fromRef, &l.FromEntry}, {to, toRef, &l.ToEntry}} {
		b, err := s.GetBook(ctx, end.book)
		if err != nil {
			return l, err
		}
		if strings.TrimSpace(end.ref) == "" {
			continue
		}
		e, ok := resolveEntry(b.TOC, end.ref)
		if !ok {
			return l, fmt.Errorf("no TOC entry %q in %q: %w", end.ref, b.Title, ErrNotFound)
		}
		*end.id = e.ID
	}
	return l, nil
}

// LinkChapters adds (or rewrites the note of) a chapter link, creating the
// relation between the two books when there is none. The relation's own note
// is left alone.
func (s *Service) LinkChapters(ctx context.Context, from uuid.UUID, kind RelationKind, to uuid.UUID, fromRef, toRef, note string) error {
	if !slices.Contains(RelationKinds, kind) {
		return fmt.Errorf("invalid relation kind %q", kind)
	}
	if from == to {
		return errors.New("a book cannot relate to itself")
	}
	if strings.TrimSpace(note) == "" {
		return errors.New("a chapter link needs a note saying how the two connect")
	}
	l, err := s.linkEnds(ctx, from, to, fromRef, toRef)
	if err != nil {
		return err
	}
	l.Note = strings.TrimSpace(note)
	return s.st.InTx(ctx, func(tx store.Tx) error {
		now := s.now()
		if err := tx.EnsureRelation(ctx, db.EnsureRelationParams{FromBookID: dbID(from), ToBookID: dbID(to), Kind: string(kind), CreatedAt: now}); err != nil {
			return err
		}
		return saveLink(ctx, tx.Queries, from, kind, to, l, now)
	})
}

// UnlinkChapters removes one chapter link and keeps the relation.
func (s *Service) UnlinkChapters(ctx context.Context, from uuid.UUID, kind RelationKind, to uuid.UUID, fromRef, toRef string) error {
	l, err := s.linkEnds(ctx, from, to, fromRef, toRef)
	if err != nil {
		return err
	}
	n, err := s.st.DeleteRelationLink(ctx, db.DeleteRelationLinkParams{
		FromBookID: dbID(from), ToBookID: dbID(to), Kind: string(kind),
		FromEntry: entryKey(l.FromEntry), ToEntry: entryKey(l.ToEntry),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("chapter link: %w", ErrNotFound)
	}
	return nil
}

// BookLinks returns the chapter links of a book in both directions, in the
// order of its table of contents, whole-book ones first.
func (s *Service) BookLinks(ctx context.Context, id uuid.UUID) ([]BookLink, error) {
	rows, err := s.st.ListRelationLinks(ctx, dbID(id))
	if err != nil {
		return nil, err
	}
	out := []BookLink{}
	if len(rows) == 0 {
		return out, nil
	}
	me, err := s.GetBook(ctx, id)
	if err != nil {
		return nil, err
	}
	mine := entryIndex(me.TOC)
	order := map[uuid.UUID]int{}
	for i, e := range flattenTOC(me.TOC) {
		order[e.ID] = i + 1
	}
	ref := func(entries map[uuid.UUID]TOCEntry, key string) *EntryRef {
		e, ok := entries[parseEntryKey(key)]
		if !ok {
			return nil
		}
		return &EntryRef{ID: e.ID, Label: e.Label, Title: e.Title, PageStart: e.PageStart}
	}
	for _, r := range rows {
		l := BookLink{Kind: RelationKind(r.Kind), Note: r.Note, Incoming: r.ToBookID.UUID == id}
		here, there, other := r.FromEntry, r.ToEntry, r.ToBookID.UUID
		if l.Incoming {
			here, there, other = r.ToEntry, r.FromEntry, r.FromBookID.UUID
		}
		o, err := s.GetBook(ctx, other)
		if err != nil {
			return nil, err
		}
		l.BookID, l.Title = o.ID, o.Title
		l.Entry, l.OtherEntry = ref(mine, here), ref(entryIndex(o.TOC), there)
		if l.Read, err = s.hasRead(ctx, o, l.OtherEntry); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	at := func(l BookLink) int {
		if l.Entry == nil {
			return 0
		}
		return order[l.Entry.ID]
	}
	slices.SortStableFunc(out, func(a, b BookLink) int { return cmp.Compare(at(a), at(b)) })
	return out, nil
}

// hasRead says whether the user read an entry of a book, or all of it when
// entry is nil.
func (s *Service) hasRead(ctx context.Context, b Book, entry *EntryRef) (bool, error) {
	readings, err := s.Readings(ctx, b.ID)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(readings, func(r Reading) bool { return r.Status == ReadingFinished }) {
		return true, nil
	}
	m, err := s.marks(ctx, b.ID)
	if err != nil || len(m) == 0 {
		return false, err
	}
	p, _, _ := progressOf(b.TOC, m)
	if entry == nil {
		return p.Percent == 100, nil
	}
	return slices.Contains(p.Done, entry.ID), nil
}

// LinksUnder keeps the links of this book that sit in root or below it.
func LinksUnder(links []BookLink, root TOCEntry) []BookLink {
	in := entryIndex([]TOCEntry{root})
	var out []BookLink
	for _, l := range links {
		if l.Entry == nil {
			continue
		}
		if _, ok := in[l.Entry.ID]; ok {
			out = append(out, l)
		}
	}
	return out
}
