package catalog

import (
	"cmp"
	"context"
	"slices"
)

// continueNotes is how many of a book's latest notes ContinueItem carries.
const continueNotes = 3

// ContinueItem is a book being read, with what is needed to pick it up again.
type ContinueItem struct {
	ShelfItem
	// Next is the first pending entry after the last one done; nil when
	// nothing is marked or nothing is left.
	Next *TOCEntry `json:"next,omitempty"`
	// Chapter is the chapter holding Next, when Next is one of its sections.
	Chapter *TOCEntry `json:"chapter,omitempty"`
	// Notes are the latest ones, newest first, out of NoteCount.
	Notes     []Note `json:"notes"`
	NoteCount int    `json:"note_count"`
	// Links are the chapter links of the chapter to read next.
	Links []BookLink `json:"links,omitempty"`
}

// ContinueReading lists the books being read, most recently updated first.
func (s *Service) ContinueReading(ctx context.Context) ([]ContinueItem, error) {
	shelf, err := s.ReadingLog(ctx, ReadingNow)
	if err != nil {
		return nil, err
	}
	out := make([]ContinueItem, len(shelf))
	for i, it := range shelf {
		notes, err := s.Notes(ctx, it.Book.ID)
		if err != nil {
			return nil, err
		}
		slices.Reverse(notes)
		c := ContinueItem{ShelfItem: it, NoteCount: len(notes), Notes: notes[:min(len(notes), continueNotes)]}
		m, err := s.marks(ctx, it.Book.ID)
		if err != nil {
			return nil, err
		}
		if len(m) > 0 {
			b, err := s.GetBook(ctx, it.Book.ID)
			if err != nil {
				return nil, err
			}
			c.Next, c.Chapter = nextEntry(b.TOC, m)
			if ahead := cmp.Or(c.Chapter, c.Next); ahead != nil {
				links, err := s.BookLinks(ctx, b.ID)
				if err != nil {
					return nil, err
				}
				// nextEntry returns copies without children.
				if e, ok := findEntry(b.TOC, ahead.ID); ok {
					c.Links = LinksUnder(links, e)
				}
			}
		}
		out[i] = c
	}
	return out, nil
}

// nextEntry returns where to go on: the first untouched body entry after the
// last one done, in reading order, or else the first untouched one. The
// chapter is returned too when the entry is inside it. Both are copies
// without children.
func nextEntry(toc []TOCEntry, m marks) (next, chapter *TOCEntry) {
	_, states, book := progressOf(toc, m)
	if book.state != "" {
		return nil, nil
	}
	type spot struct{ entry, chapter *TOCEntry }
	var first, after *spot
	// walk reports whether anything under es is done or skipped.
	var walk func(es []TOCEntry, ch *TOCEntry) bool
	walk = func(es []TOCEntry, ch *TOCEntry) bool {
		touched := false
		for _, e := range es {
			if !isBody(e) {
				continue
			}
			children := e.Children
			e.Children = nil
			inside := ch
			if inside == nil && (e.Kind == "chapter" || e.Kind == "") {
				inside = &e
			}
			switch states[e.ID].state {
			case ProgressDone:
				touched, after = true, nil
			case ProgressSkipped:
				touched = true
			default:
				here := &spot{entry: &e}
				if ch != nil {
					here.chapter = ch
				}
				// An entry is a candidate only if nothing inside it is marked;
				// otherwise the candidate is one of its children.
				prevFirst, prevAfter := first, after
				if first == nil {
					first = here
				}
				if after == nil {
					after = here
				}
				if walk(children, inside) {
					touched = true
					if first == here {
						first = prevFirst
					}
					if after == here {
						after = prevAfter
					}
				}
			}
		}
		return touched
	}
	walk(toc, nil)
	if after == nil {
		after = first
	}
	if after == nil {
		return nil, nil
	}
	return after.entry, after.chapter
}
