package catalog_test

import (
	"testing"
	"time"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func TestActivity(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	b := simpleBook("Ciphers", "computer-science", "algorithms")
	b.TOC = []catalog.TOCEntry{{Kind: "chapter", Label: "1", Title: "One", Children: []catalog.TOCEntry{{Label: "1.1", Title: "A"}, {Label: "1.2", Title: "B"}}}}
	id := add(t, s, b)
	if _, err := s.SavePath(ctx, catalog.PathInput{Title: "Secrets", Steps: []catalog.StepInput{{Title: "S", Items: []catalog.ItemInput{{Book: id.String(), Entry: "1"}}}}}); err != nil {
		t.Fatal(err)
	}
	mark := func(entry string, state catalog.ProgressState, date string) {
		t.Helper()
		if _, err := s.MarkProgress(ctx, id, catalog.ProgressMark{Entries: []string{entry}, State: state, Date: date}); err != nil {
			t.Fatal(err)
		}
	}
	// Marking the chapter later keeps the days of its sections.
	mark("1.1", catalog.ProgressDone, "2026-03-01")
	mark("1", catalog.ProgressDone, "2026-03-05")
	if _, err := s.AddNote(ctx, id, catalog.NoteInput{Body: "hello"}); err != nil {
		t.Fatal(err)
	}
	days, err := s.Activity(ctx, "2026-01-01")
	if err != nil || len(days) != 3 {
		t.Fatalf("days = %+v %v", days, err)
	}
	first, second, today := days[0], days[1], days[2]
	if first.Date != "2026-03-01" || first.Books[0].Sections != 1 || first.Books[0].Paths[0] != "Secrets" || second.Books[0].Chapters != 1 {
		t.Fatalf("progress days = %+v %+v", first, second)
	}
	if today.Date != time.Now().Format(time.DateOnly) || today.Books[0].Notes != 1 || today.Count != 1 {
		t.Fatalf("today = %+v", today)
	}
	// Undoing a section also undoes the chapter that held it.
	mark("1.1", catalog.ProgressPending, "")
	if days, err = s.Activity(ctx, "2026-01-01"); err != nil || len(days) != 1 {
		t.Fatalf("after undo = %+v %v", days, err)
	}
}
