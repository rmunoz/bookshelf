package catalog

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/db"
)

// ProgressState says what happened to a part of a book.
type ProgressState string

// Progress states. Pending is the absence of a mark.
const (
	ProgressDone    ProgressState = "done"
	ProgressSkipped ProgressState = "skipped"
	ProgressPending ProgressState = "pending"
)

// Progress is how far the user got in a book.
type Progress struct {
	// Percent of the pages of the body (chapters, without front matter,
	// appendices and back matter) that are done, leaving skipped ones out.
	// Exercise sections do not count. Entries without pages count one each.
	Percent int `json:"percent"`
	// Done and Skipped hold every TOC entry in that state, including those
	// that inherit it from a parent or complete through their children.
	Done    []uuid.UUID `json:"done"`
	Skipped []uuid.UUID `json:"skipped"`
	// Ready holds the open follow-ups whose target a change just completed,
	// to be asked about: nothing closes them by itself.
	Ready []FollowUp `json:"follow_ups,omitempty"`
}

// ProgressMark marks parts of a book.
type ProgressMark struct {
	Entries []string // TOC entry ids, labels or titles; none means the whole book
	State   ProgressState
	Date    string // YYYY-MM-DD or YYYY-MM; default today
}

type mark struct {
	state ProgressState
	date  string
}

type marks map[uuid.UUID]mark // the zero UUID is the whole book

func (s *Service) marks(ctx context.Context, book uuid.UUID) (marks, error) {
	rows, err := s.st.ListProgress(ctx, dbID(book))
	if err != nil {
		return nil, err
	}
	m := marks{}
	for _, r := range rows {
		var id uuid.UUID
		if r.EntryKey != "" {
			if id, err = uuid.Parse(r.EntryKey); err != nil {
				return nil, err
			}
		}
		m[id] = mark{ProgressState(r.State), r.MarkedOn}
	}
	return m, nil
}

// isBody reports whether an entry is part of the reading: it counts towards
// progress and can be suggested next.
func isBody(e TOCEntry) bool {
	return e.Kind != "front" && e.Kind != "back" && e.Kind != "appendix" && !isExercises(e)
}

// isExercises reports whether an entry is the exercise set of a chapter, which
// can be marked but never holds the chapter open.
func isExercises(e TOCEntry) bool {
	if e.Kind != "section" && e.Kind != "" {
		return false
	}
	title := strings.TrimSpace(e.Title)
	return strings.EqualFold(title, "exercises") || strings.EqualFold(title, "problems")
}

// tally is the outcome of one entry and everything under it.
type tally struct {
	done, total float64 // pages; skipped ones are in neither
	state       ProgressState
	date        string // of the latest mark that completed it
}

// walkProgress computes the state of every entry under es. inherited is the
// mark of an ancestor; visit is called for each entry.
func walkProgress(toc, es []TOCEntry, m marks, inherited mark, visit func(TOCEntry, tally)) []tally {
	out := make([]tally, len(es))
	for i, e := range es {
		own := inherited
		if own.state == "" {
			own = m[e.ID]
		}
		var t tally
		children := walkProgress(toc, e.Children, m, own, visit)
		pages := 1.0
		if e.PageStart > 0 {
			end := e.PageEnd
			if end == 0 {
				end = endPage(toc, e)
			}
			if end >= e.PageStart {
				pages = float64(end - e.PageStart + 1)
			}
		}
		var done, total, all float64
		open, finished := 0, 0
		for j, c := range children {
			if !isBody(e.Children[j]) {
				continue
			}
			done, total = done+c.done, total+c.total
			all++
			switch c.state {
			case ProgressDone:
				finished++
				t.date = max(t.date, c.date)
			case ProgressSkipped:
			default:
				open++
			}
		}
		switch {
		case own.state != "":
			t.state, t.date = own.state, own.date
		case all > 0 && open == 0 && finished > 0:
			t.state = ProgressDone
		case all > 0 && open == 0:
			t.state = ProgressSkipped
		}
		switch {
		case t.state == ProgressSkipped:
		case t.state == ProgressDone && total == 0:
			t.done, t.total = pages, pages
		case t.state == ProgressDone:
			// Skipped parts keep their share out of the total.
			share := 1.0
			if own.state == "" {
				share = sumShare(children, e.Children)
			}
			t.done, t.total = pages*share, pages*share
		case total > 0:
			t.done, t.total = pages*done/total, pages
		default:
			t.total = pages
		}
		out[i] = t
		visit(e, t)
	}
	return out
}

// sumShare is the fraction of body children that are not skipped.
func sumShare(ts []tally, es []TOCEntry) float64 {
	var kept, all float64
	for i, t := range ts {
		if !isBody(es[i]) {
			continue
		}
		all++
		if t.state != ProgressSkipped {
			kept++
		}
	}
	if all == 0 {
		return 1
	}
	return kept / all
}

// progressOf summarizes the marks of a book.
func progressOf(toc []TOCEntry, m marks) (Progress, map[uuid.UUID]tally, tally) {
	p := Progress{Done: []uuid.UUID{}, Skipped: []uuid.UUID{}}
	states := map[uuid.UUID]tally{}
	top := walkProgress(toc, toc, m, m[uuid.UUID{}], func(e TOCEntry, t tally) {
		states[e.ID] = t
		switch t.state {
		case ProgressDone:
			p.Done = append(p.Done, e.ID)
		case ProgressSkipped:
			p.Skipped = append(p.Skipped, e.ID)
		}
	})
	var book tally
	open, finished, body := 0, 0, 0
	for i, t := range top {
		if !isBody(toc[i]) {
			continue
		}
		body++
		book.done, book.total = book.done+t.done, book.total+t.total
		switch t.state {
		case ProgressDone:
			finished++
			book.date = max(book.date, t.date)
		case ProgressSkipped:
		default:
			open++
		}
	}
	if w, ok := m[uuid.UUID{}]; ok {
		book.state, book.date = w.state, w.date
	} else if body > 0 && open == 0 && finished > 0 {
		book.state = ProgressDone
	}
	switch {
	case book.state == ProgressDone:
		p.Percent = 100
	case book.total > 0:
		p.Percent = min(int(100*book.done/book.total), 99)
	}
	return p, states, book
}

// BookProgress returns how far the user got in a book; nil when nothing in it
// is marked.
func (s *Service) BookProgress(ctx context.Context, id uuid.UUID) (*Progress, error) {
	m, err := s.marks(ctx, id)
	if err != nil || len(m) == 0 {
		return nil, err
	}
	b, err := s.GetBook(ctx, id)
	if err != nil {
		return nil, err
	}
	p, _, _ := progressOf(b.TOC, m)
	return &p, nil
}

// MarkProgress records what the user finished, skipped or wants pending again,
// and returns the book's progress. Marking something done in a book that is
// not being read logs it as reading. Nothing changes when an entry is unknown.
func (s *Service) MarkProgress(ctx context.Context, bookID uuid.UUID, ch ProgressMark) (Progress, error) {
	switch ch.State {
	case ProgressDone, ProgressSkipped, ProgressPending:
	default:
		return Progress{}, fmt.Errorf("invalid state %q (done, skipped, pending)", ch.State)
	}
	if ch.Date == "" {
		ch.Date = s.now().Format(time.DateOnly)
	}
	if !dateRE.MatchString(ch.Date) {
		return Progress{}, fmt.Errorf("date %q: want YYYY-MM-DD or YYYY-MM", ch.Date)
	}
	b, err := s.GetBook(ctx, bookID)
	if err != nil {
		return Progress{}, err
	}
	var targets []uuid.UUID
	for _, ref := range ch.Entries {
		if strings.TrimSpace(ref) == "" {
			targets = append(targets, uuid.UUID{})
			continue
		}
		e, ok := resolveEntry(b.TOC, ref)
		if !ok {
			return Progress{}, fmt.Errorf("no TOC entry %q in %q: %w", ref, b.Title, ErrNotFound)
		}
		targets = append(targets, e.ID)
	}
	if len(targets) == 0 {
		targets = []uuid.UUID{{}}
	}
	m, err := s.marks(ctx, bookID)
	if err != nil {
		return Progress{}, err
	}
	old := marks{}
	for k, v := range m {
		old[k] = v
	}
	for _, t := range targets {
		setMark(b.TOC, m, t, ch.State, ch.Date)
	}
	err = s.st.InTx(ctx, func(tx store.Tx) error {
		key := func(id uuid.UUID) string {
			if id == (uuid.UUID{}) {
				return ""
			}
			return id.String()
		}
		for id := range old {
			if _, ok := m[id]; !ok {
				if err := tx.DeleteProgress(ctx, db.DeleteProgressParams{BookID: dbID(bookID), EntryKey: key(id)}); err != nil {
					return err
				}
			}
		}
		// The log keeps the day each part was first finished; undoing or
		// skipping a part takes back its own days and those around it.
		for _, t := range targets {
			if ch.State == ProgressDone {
				if len(ch.Date) == len(time.DateOnly) {
					if err := tx.LogDone(ctx, db.LogDoneParams{BookID: dbID(bookID), EntryKey: key(t), DoneOn: ch.Date}); err != nil {
						return err
					}
				}
				continue
			}
			undone := []uuid.UUID{{}} // the whole book no longer holds
			if t == (uuid.UUID{}) {
				for id := range entryIndex(b.TOC) {
					undone = append(undone, id)
				}
			} else {
				related, _ := lineage(b.TOC, t)
				for id := range related {
					undone = append(undone, id)
				}
			}
			for _, id := range undone {
				if err := tx.UnlogDone(ctx, db.UnlogDoneParams{BookID: dbID(bookID), EntryKey: key(id)}); err != nil {
					return err
				}
			}
		}
		for id, v := range m {
			if old[id] != v {
				if err := tx.SetProgress(ctx, db.SetProgressParams{BookID: dbID(bookID), EntryKey: key(id), State: string(v.state), MarkedOn: v.date}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return Progress{}, err
	}
	if ch.State == ProgressDone {
		readings, err := s.Readings(ctx, bookID)
		if err != nil {
			return Progress{}, err
		}
		if len(readings) == 0 || readings[0].Status == ReadingWant {
			if _, err := s.SetReading(ctx, bookID, ReadingChange{Status: ReadingNow, Date: ch.Date}); err != nil {
				return Progress{}, err
			}
		}
	}
	p, _, _ := progressOf(b.TOC, m)
	p.Ready, err = s.readyFollowUps(ctx, b, old, m)
	return p, err
}

// setMark puts one entry (or the book) in a state. Marks below it are dropped;
// a different mark above it is pushed down to the siblings, so that they keep
// it.
func setMark(toc []TOCEntry, m marks, target uuid.UUID, state ProgressState, date string) {
	var drop func([]TOCEntry)
	drop = func(es []TOCEntry) {
		for _, e := range es {
			delete(m, e.ID)
			drop(e.Children)
		}
	}
	var path []TOCEntry // from the top to the target
	var find func([]TOCEntry) bool
	find = func(es []TOCEntry) bool {
		for _, e := range es {
			path = append(path, e)
			if e.ID == target || find(e.Children) {
				return true
			}
			path = path[:len(path)-1]
		}
		return false
	}
	if target == (uuid.UUID{}) {
		drop(toc)
		delete(m, target)
	} else {
		if !find(toc) {
			return
		}
		parent, siblings := uuid.UUID{}, toc
		for _, e := range path {
			if above, ok := m[parent]; ok && above.state != state {
				delete(m, parent)
				for _, c := range siblings {
					if c.ID != e.ID {
						m[c.ID] = above
					}
				}
				m[e.ID] = above
			}
			parent, siblings = e.ID, e.Children
		}
		last := path[len(path)-1]
		drop(last.Children)
		delete(m, last.ID)
		// Already covered by the same mark above: nothing to add.
		for _, e := range path[:len(path)-1] {
			if m[e.ID].state == state {
				return
			}
		}
		if m[uuid.UUID{}].state == state {
			return
		}
	}
	if state != ProgressPending {
		m[target] = mark{state, date}
	}
}
