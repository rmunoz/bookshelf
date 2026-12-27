package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/db"
	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// A learning path is an ordered plan through chapters of owned books, plus
// any tasks of its own. Like readings and notes it is usage, not catalog: it
// is not exported.

// PathInput is a path as it is written: books and TOC entries are references.
type PathInput struct {
	ID    string      `json:"id,omitempty" jsonschema:"id of the path to replace; empty to create one"`
	Title string      `json:"title" jsonschema:"short name, e.g. \"Cryptography\""`
	Goal  string      `json:"goal,omitempty" jsonschema:"what the user will understand or be able to do"`
	Gaps  []string    `json:"gaps,omitempty" jsonschema:"what no owned book covers well"`
	Steps []StepInput `json:"steps" jsonschema:"ordered by dependency"`
}

// StepInput is one coherent block of a path.
type StepInput struct {
	Title    string      `json:"title"`
	Goal     string      `json:"goal,omitempty"`
	Estimate string      `json:"estimate,omitempty" jsonschema:"rough duration, e.g. \"2 weeks\""`
	Items    []ItemInput `json:"items" jsonschema:"what to read, in order: one item per chapter or section"`
}

// ItemInput points at a chapter or section of a book, or a whole book, or
// describes a task that is not in any owned book.
type ItemInput struct {
	Book      string `json:"book,omitempty" jsonschema:"book id, short id or ISBN"`
	Task      string `json:"task,omitempty" jsonschema:"instead of book: something else to do, e.g. an exercise set or a standard to read online"`
	URL       string `json:"url,omitempty" jsonschema:"http(s) link for a task"`
	Entry     string `json:"entry,omitempty" jsonschema:"TOC entry id (preferred), label or exact title; empty for the whole book"`
	Companion bool   `json:"companion,omitempty" jsonschema:"optional extra reading, not counted in progress"`
	Note      string `json:"note,omitempty"`
}

// Path is a stored learning path with the user's progress.
type Path struct {
	ID    uuid.UUID  `json:"id"`
	Title string     `json:"title"`
	Goal  string     `json:"goal,omitempty"`
	Gaps  []string   `json:"gaps,omitempty"`
	Steps []PathStep `json:"steps,omitempty"`
	// Done and Total count the items that are not companions.
	Done  int `json:"done"`
	Total int `json:"total"`
	// Next is the first pending item; nil when the path is complete.
	Next      *PathItem `json:"next,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Ready holds the open follow-ups a change just made ready to close.
	Ready []FollowUp `json:"follow_ups,omitempty"`
}

// PathStep is one block of a path.
type PathStep struct {
	Number   int        `json:"number"` // from 1
	Title    string     `json:"title"`
	Goal     string     `json:"goal,omitempty"`
	Estimate string     `json:"estimate,omitempty"`
	Items    []PathItem `json:"items"`
	Done     int        `json:"done"`
	Total    int        `json:"total"`
}

// PathItem is something to read.
type PathItem struct {
	ID         uuid.UUID `json:"id"`
	Step       int       `json:"step"`
	BookID     uuid.UUID `json:"book_id,omitzero"`
	BookTitle  string    `json:"book_title,omitempty"`
	Task       string    `json:"task,omitempty"` // set instead of a book
	URL        string    `json:"url,omitempty"`
	EntryID    uuid.UUID `json:"entry_id,omitzero"`
	EntryLabel string    `json:"entry_label,omitempty"`
	EntryTitle string    `json:"entry_title,omitempty"`
	PageStart  int       `json:"page_start,omitzero"` // printed pages
	PageEnd    int       `json:"page_end,omitzero"`
	// PDFPage is where the entry starts in the user's PDF, when there is one
	// with a known page offset.
	PDFPage   int    `json:"pdf_page,omitzero"`
	Paper     bool   `json:"paper,omitempty"`
	Companion bool   `json:"companion,omitempty"`
	Note      string `json:"note,omitempty"`
	DoneOn    string `json:"done_on,omitempty"`
	// Skipped items were left out on purpose and do not count.
	Skipped bool `json:"skipped,omitempty"`
}

type resolvedItem struct {
	book      dbtype.NullUUID
	task      string
	url       string
	entry     dbtype.NullUUID
	companion bool
	note      string
}

// itemKey identifies what an item reads, so progress survives an edit.
func itemKey(book, entry dbtype.NullUUID, task string) string {
	if !book.Valid {
		return "task/" + task
	}
	if entry.Valid {
		return book.UUID.UUID.String() + "/" + entry.UUID.UUID.String()
	}
	return book.UUID.UUID.String()
}

// taskItem validates an item that is not read from a book.
func taskItem(it ItemInput) (resolvedItem, error) {
	r := resolvedItem{task: strings.TrimSpace(it.Task), url: strings.TrimSpace(it.URL), companion: it.Companion, note: it.Note}
	switch {
	case r.task == "":
		return r, errors.New("an item needs a book or a task")
	case strings.TrimSpace(it.Entry) != "":
		return r, errors.New("a task cannot have a TOC entry")
	}
	if r.url != "" {
		if u, err := url.Parse(r.url); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return r, fmt.Errorf("task link %q: want an http(s) URL", r.url)
		}
	}
	return r, nil
}

// SavePath creates a path, or replaces the one named by in.ID. Items that
// stay in a replaced path keep their progress.
func (s *Service) SavePath(ctx context.Context, in PathInput) (Path, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return Path{}, errors.New("a path needs a title")
	}
	if len(in.Steps) == 0 {
		return Path{}, errors.New("a path needs at least one step")
	}
	books := map[string]Book{}
	steps := make([][]resolvedItem, len(in.Steps))
	for i, st := range in.Steps {
		if strings.TrimSpace(st.Title) == "" {
			return Path{}, fmt.Errorf("step %d needs a title", i+1)
		}
		if len(st.Items) == 0 {
			return Path{}, fmt.Errorf("step %d has nothing to read", i+1)
		}
		for _, it := range st.Items {
			if strings.TrimSpace(it.Book) == "" {
				r, err := taskItem(it)
				if err != nil {
					return Path{}, fmt.Errorf("step %d: %w", i+1, err)
				}
				steps[i] = append(steps[i], r)
				continue
			}
			if it.Task != "" || it.URL != "" {
				return Path{}, fmt.Errorf("step %d: an item is either a book or a task", i+1)
			}
			b, ok := books[it.Book]
			if !ok {
				var err error
				if b, err = s.FindBook(ctx, it.Book); err != nil {
					return Path{}, fmt.Errorf("step %d, book %q: %w", i+1, it.Book, err)
				}
				if b.Wish != nil {
					return Path{}, fmt.Errorf("step %d: %q is on the wish list, not owned; use a task", i+1, b.Title)
				}
				books[it.Book] = b
			}
			r := resolvedItem{book: dbtype.Some(dbID(b.ID)), companion: it.Companion, note: it.Note}
			if strings.TrimSpace(it.Entry) != "" {
				e, found := resolveEntry(b.TOC, it.Entry)
				if !found {
					return Path{}, fmt.Errorf("step %d: no TOC entry %q in %q: %w", i+1, it.Entry, b.Title, ErrNotFound)
				}
				r.entry = dbtype.Some(dbID(e.ID))
			}
			steps[i] = append(steps[i], r)
		}
	}

	var id uuid.UUID
	if strings.TrimSpace(in.ID) != "" {
		var err error
		if id, err = s.FindPath(ctx, in.ID); err != nil {
			return Path{}, err
		}
	}
	err := s.st.InTx(ctx, func(tx store.Tx) error {
		now := s.now()
		gaps := ns(strings.Join(in.Gaps, "\n"))
		done := map[string]string{}
		if id == (uuid.UUID{}) {
			id = uuid.NewV7()
			if err := tx.AddPath(ctx, db.AddPathParams{ID: dbID(id), Title: in.Title, Goal: ns(in.Goal), Gaps: gaps, CreatedAt: now, UpdatedAt: now}); err != nil {
				return err
			}
		} else {
			old, err := tx.ListPathItems(ctx, dbID(id))
			if err != nil {
				return err
			}
			for _, it := range old {
				if it.DoneOn.Valid {
					done[itemKey(it.BookID, it.TocEntryID, it.Task.String)] = it.DoneOn.String
				}
			}
			if _, err := tx.UpdatePath(ctx, db.UpdatePathParams{Title: in.Title, Goal: ns(in.Goal), Gaps: gaps, UpdatedAt: now, ID: dbID(id)}); err != nil {
				return err
			}
			if err := tx.DeletePathSteps(ctx, dbID(id)); err != nil {
				return err
			}
		}
		for i, st := range in.Steps {
			stepID := dbtype.NewV7()
			if err := tx.AddPathStep(ctx, db.AddPathStepParams{
				ID: stepID, PathID: dbID(id), Position: int64(i + 1),
				Title: strings.TrimSpace(st.Title), Goal: ns(st.Goal), Estimate: ns(st.Estimate),
			}); err != nil {
				return err
			}
			for j, it := range steps[i] {
				if err := tx.AddPathItem(ctx, db.AddPathItemParams{
					ID: dbtype.NewV7(), StepID: stepID, Position: int64(j + 1), BookID: it.book,
					Task: ns(it.task), Url: ns(it.url), TocEntryID: it.entry, Companion: it.companion, Note: ns(it.note),
					DoneOn: ns(done[itemKey(it.book, it.entry, it.task)]),
				}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return Path{}, err
	}
	return s.GetPath(ctx, id)
}

// FindPath resolves a path by id, id suffix (≥ 6 chars) or title.
func (s *Service) FindPath(ctx context.Context, ref string) (uuid.UUID, error) {
	ref = strings.TrimSpace(ref)
	rows, err := s.st.ListPaths(ctx)
	if err != nil {
		return uuid.UUID{}, err
	}
	var match []uuid.UUID
	for _, r := range rows {
		id := r.ID.UUID.String()
		if strings.EqualFold(r.Title, ref) || (len(ref) >= 6 && strings.HasSuffix(id, strings.ToLower(ref))) {
			match = append(match, r.ID.UUID)
		}
	}
	switch len(match) {
	case 1:
		return match[0], nil
	case 0:
		return uuid.UUID{}, fmt.Errorf("learning path %q: %w", ref, ErrNotFound)
	}
	return uuid.UUID{}, fmt.Errorf("learning path %q is ambiguous; use its id", ref)
}

// GetPath returns a path with its steps, items and progress.
func (s *Service) GetPath(ctx context.Context, id uuid.UUID) (Path, error) {
	row, err := s.st.GetPath(ctx, dbID(id))
	if err != nil {
		return Path{}, notFound(err, "learning path")
	}
	return s.loadPath(ctx, row, map[uuid.UUID]Book{})
}

// Paths returns every path with its progress and next item, most recently
// updated first. Steps are left out.
func (s *Service) Paths(ctx context.Context) ([]Path, error) {
	rows, err := s.st.ListPaths(ctx)
	if err != nil {
		return nil, err
	}
	books := map[uuid.UUID]Book{}
	out := make([]Path, len(rows))
	for i, r := range rows {
		p, err := s.loadPath(ctx, r, books)
		if err != nil {
			return nil, err
		}
		p.Steps = nil
		out[i] = p
	}
	return out, nil
}

func (s *Service) loadPath(ctx context.Context, row db.LearningPath, books map[uuid.UUID]Book) (Path, error) {
	p := Path{
		ID: row.ID.UUID, Title: row.Title, Goal: row.Goal.String,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.Gaps.Valid {
		p.Gaps = strings.Split(row.Gaps.String, "\n")
	}
	steps, err := s.st.ListPathSteps(ctx, row.ID)
	if err != nil {
		return Path{}, err
	}
	items, err := s.st.ListPathItems(ctx, row.ID)
	if err != nil {
		return Path{}, err
	}
	index := map[uuid.UUID]int{}
	for i, st := range steps {
		index[st.ID.UUID] = i
		p.Steps = append(p.Steps, PathStep{
			Number: i + 1, Title: st.Title, Goal: st.Goal.String, Estimate: st.Estimate.String, Items: []PathItem{},
		})
	}
	for _, r := range items {
		st := &p.Steps[index[r.StepID.UUID]]
		it := PathItem{
			ID: r.ID.UUID, Step: st.Number, Task: r.Task.String, URL: r.Url.String,
			Companion: r.Companion, Note: r.Note.String, DoneOn: r.DoneOn.String,
		}
		if r.BookID.Valid {
			id := r.BookID.UUID.UUID
			b, ok := books[id]
			if !ok {
				if b, err = s.GetBook(ctx, id); err != nil {
					return Path{}, err
				}
				books[id] = b
			}
			fillFromBook(&it, b, r.TocEntryID)
			m, err := s.marks(ctx, id)
			if err != nil {
				return Path{}, err
			}
			_, states, whole := progressOf(b.TOC, m)
			t := whole
			if it.EntryID != (uuid.UUID{}) {
				t = states[it.EntryID]
			}
			switch t.state {
			case ProgressDone:
				it.DoneOn = t.date
			case ProgressSkipped:
				it.Skipped = true
			}
		}
		st.Items = append(st.Items, it)
		if it.Companion || it.Skipped {
			continue
		}
		st.Total++
		p.Total++
		if it.DoneOn != "" {
			st.Done++
			p.Done++
		} else if p.Next == nil {
			next := it
			p.Next = &next
		}
	}
	return p, nil
}

// fillFromBook adds the book, chapter and pages an item reads.
func fillFromBook(it *PathItem, b Book, entry dbtype.NullUUID) {
	it.BookID, it.BookTitle, it.Paper = b.ID, b.Title, b.Paper != nil
	if entry.Valid {
		// An entry dropped from the TOC reads as the whole book.
		if e, ok := entryIndex(b.TOC)[entry.UUID.UUID]; ok {
			it.EntryID, it.EntryLabel, it.EntryTitle = e.ID, e.Label, e.Title
			it.PageStart, it.PageEnd = e.PageStart, e.PageEnd
			if it.PageEnd == 0 && it.PageStart != 0 {
				it.PageEnd = endPage(b.TOC, e)
			}
		}
	}
	if i := slices.IndexFunc(b.Copies, func(c Copy) bool { return c.Format == FormatPDF && c.FilePath != "" }); i >= 0 {
		if off := b.Copies[i].PageOffset; off != nil && it.PageStart > 0 {
			it.PDFPage = it.PageStart + *off
		}
	}
	if it.Paper && !entry.Valid && slices.ContainsFunc(b.Copies, func(c Copy) bool { return c.Format == FormatPDF && c.FilePath != "" }) {
		it.PDFPage = 1 // a whole paper opens at its first page
	}
}

// ProgressChange marks parts of a path as read or pending.
type ProgressChange struct {
	// Items name what changed: an item id (or suffix), or a step number for
	// every required item of that step.
	Items []string
	Done  bool
	Date  string // YYYY-MM-DD or YYYY-MM; default today
}

// MarkPath records progress and returns the updated path. Nothing changes
// when any reference is unknown.
func (s *Service) MarkPath(ctx context.Context, id uuid.UUID, ch ProgressChange) (Path, error) {
	if len(ch.Items) == 0 {
		return Path{}, errors.New("say which items or steps")
	}
	if ch.Date == "" {
		ch.Date = s.now().Format(time.DateOnly)
	}
	if !dateRE.MatchString(ch.Date) {
		return Path{}, fmt.Errorf("date %q: want YYYY-MM-DD or YYYY-MM", ch.Date)
	}
	p, err := s.GetPath(ctx, id)
	if err != nil {
		return Path{}, err
	}
	var targets []uuid.UUID
	items := map[uuid.UUID]PathItem{}
	for _, st := range p.Steps {
		for _, it := range st.Items {
			items[it.ID] = it
		}
	}
	for _, ref := range ch.Items {
		ref = strings.ToLower(strings.TrimSpace(ref))
		if n, err := strconv.Atoi(ref); err == nil && len(ref) < 6 {
			if n < 1 || n > len(p.Steps) {
				return Path{}, fmt.Errorf("step %d: %w", n, ErrNotFound)
			}
			for _, it := range p.Steps[n-1].Items {
				if !it.Companion {
					targets = append(targets, it.ID)
				}
			}
			continue
		}
		var match []uuid.UUID
		for _, st := range p.Steps {
			for _, it := range st.Items {
				if len(ref) >= 6 && strings.HasSuffix(it.ID.String(), ref) {
					match = append(match, it.ID)
				}
			}
		}
		if len(match) != 1 {
			return Path{}, fmt.Errorf("item %q: %w", ref, ErrNotFound)
		}
		targets = append(targets, match[0])
	}
	date := ""
	if ch.Done {
		date = ch.Date
	}
	// Reading from a book is recorded on the book, shared by every path.
	var ready []FollowUp
	state := ProgressPending
	if ch.Done {
		state = ProgressDone
	}
	for _, t := range targets {
		it := items[t]
		if it.BookID == (uuid.UUID{}) {
			continue
		}
		var entries []string
		if it.EntryID != (uuid.UUID{}) {
			entries = []string{it.EntryID.String()}
		}
		got, err := s.MarkProgress(ctx, it.BookID, ProgressMark{Entries: entries, State: state, Date: ch.Date})
		if err != nil {
			return Path{}, err
		}
		ready = append(ready, got.Ready...)
	}
	err = s.st.InTx(ctx, func(tx store.Tx) error {
		for _, t := range targets {
			if items[t].BookID != (uuid.UUID{}) {
				continue
			}
			if err := tx.SetPathItemDone(ctx, db.SetPathItemDoneParams{DoneOn: ns(date), ID: dbID(t)}); err != nil {
				return err
			}
		}
		return tx.TouchPath(ctx, db.TouchPathParams{UpdatedAt: s.now(), ID: dbID(id)})
	})
	if err != nil {
		return Path{}, err
	}
	out, err := s.GetPath(ctx, id)
	out.Ready = ready
	return out, err
}

// DeletePath removes a path and its progress.
func (s *Service) DeletePath(ctx context.Context, id uuid.UUID) error {
	n, err := s.st.DeletePath(ctx, dbID(id))
	if err == nil && n == 0 {
		err = fmt.Errorf("learning path %s: %w", id, ErrNotFound)
	}
	return err
}
