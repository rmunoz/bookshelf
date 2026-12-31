package catalog

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"
)

// ActivityDay is what the user did on one day.
type ActivityDay struct {
	Date  string         `json:"date"`  // YYYY-MM-DD
	Count int            `json:"count"` // parts finished, notes, quizzes and tasks
	Books []ActivityBook `json:"books,omitempty"`
	Tasks []ActivityTask `json:"tasks,omitempty"`
}

// ActivityBook is the day's work on one book or paper.
type ActivityBook struct {
	BookID uuid.UUID `json:"book_id"`
	Title  string    `json:"title"`
	// Whole says the book or paper itself was marked as finished.
	Whole    bool     `json:"whole,omitzero"`
	Chapters int      `json:"chapters,omitzero"`
	Sections int      `json:"sections,omitzero"`
	Notes    int      `json:"notes,omitzero"`
	Quizzes  int      `json:"quizzes,omitzero"`
	Paths    []string `json:"paths,omitempty"` // learning paths the finished parts belong to
}

// ActivityTask is a finished learning path task that is not in a book.
type ActivityTask struct {
	Task string `json:"task"`
	Path string `json:"path"`
}

// pathCover is a part of a book that a learning path asks for.
type pathCover struct {
	book, entry uuid.UUID // zero entry: the whole book
	path        string
}

func (s *Service) pathCovers(ctx context.Context) ([]pathCover, error) {
	paths, err := s.Paths(ctx)
	if err != nil {
		return nil, err
	}
	var out []pathCover
	for _, p := range paths {
		full, err := s.GetPath(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		for _, st := range full.Steps {
			for _, it := range st.Items {
				if it.BookID != (uuid.UUID{}) {
					out = append(out, pathCover{it.BookID, it.EntryID, full.Title})
				}
			}
		}
	}
	return out, nil
}

// lineage returns an entry with everything above and below it.
func lineage(toc []TOCEntry, id uuid.UUID) (map[uuid.UUID]bool, int) {
	for _, e := range toc {
		if e.ID == id {
			out := map[uuid.UUID]bool{}
			for k := range entryIndex([]TOCEntry{e}) {
				out[k] = true
			}
			return out, 0
		}
		if found, depth := lineage(e.Children, id); found != nil {
			found[e.ID] = true
			return found, depth + 1
		}
	}
	return nil, 0
}

// Activity returns the days since from (YYYY-MM-DD) on which something was
// finished, written down or answered, oldest first.
func (s *Service) Activity(ctx context.Context, from string) ([]ActivityDay, error) {
	if err := checkDate(from); err != nil {
		return nil, err
	}
	done, err := s.st.ListDoneLog(ctx, from)
	if err != nil {
		return nil, err
	}
	notes, err := s.st.ListNoteTimes(ctx)
	if err != nil {
		return nil, err
	}
	quizzes, err := s.st.ListQuizDays(ctx, from)
	if err != nil {
		return nil, err
	}
	tasks, err := s.st.ListTaskDays(ctx, ns(from))
	if err != nil {
		return nil, err
	}
	covers, err := s.pathCovers(ctx)
	if err != nil {
		return nil, err
	}

	days := map[string]*ActivityDay{}
	day := func(date string) *ActivityDay {
		if days[date] == nil {
			days[date] = &ActivityDay{Date: date}
		}
		days[date].Count++
		return days[date]
	}
	books := map[uuid.UUID]Book{}
	// work returns the day's record of a book, counting one more thing on it.
	work := func(date string, id uuid.UUID) (*ActivityBook, Book, error) {
		b, ok := books[id]
		if !ok {
			if b, err = s.GetBook(ctx, id); err != nil {
				return nil, b, err
			}
			books[id] = b
		}
		d := day(date)
		i := slices.IndexFunc(d.Books, func(w ActivityBook) bool { return w.BookID == id })
		if i < 0 {
			i = len(d.Books)
			d.Books = append(d.Books, ActivityBook{BookID: id, Title: b.Title})
		}
		return &d.Books[i], b, nil
	}

	for _, r := range done {
		w, b, err := work(r.DoneOn, r.BookID.UUID)
		if err != nil {
			return nil, err
		}
		var related map[uuid.UUID]bool // nil for the whole book
		if id, err := uuid.Parse(r.EntryKey); err == nil {
			found, depth := lineage(b.TOC, id)
			if related = found; related == nil {
				related = map[uuid.UUID]bool{}
			}
			if depth == 0 {
				w.Chapters++
			} else {
				w.Sections++
			}
		} else {
			w.Whole = true
		}
		for _, c := range covers {
			if c.book == b.ID && (related == nil || c.entry == (uuid.UUID{}) || related[c.entry]) && !slices.Contains(w.Paths, c.path) {
				w.Paths = append(w.Paths, c.path)
			}
		}
	}
	for _, n := range notes {
		date := n.CreatedAt.Local().Format(time.DateOnly)
		if date < from {
			continue
		}
		w, _, err := work(date, n.BookID.UUID)
		if err != nil {
			return nil, err
		}
		w.Notes++
	}
	for _, q := range quizzes {
		w, _, err := work(q.ReviewedOn, q.BookID.UUID)
		if err != nil {
			return nil, err
		}
		w.Quizzes++
	}
	for _, t := range tasks {
		d := day(t.DoneOn.String)
		d.Tasks = append(d.Tasks, ActivityTask{Task: t.Task.String, Path: t.Title})
	}

	out := []ActivityDay{}
	for _, d := range days {
		out = append(out, *d)
	}
	slices.SortFunc(out, func(a, b ActivityDay) int { return cmp.Compare(a.Date, b.Date) })
	return out, nil
}
