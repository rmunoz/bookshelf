package catalog_test

import (
	"testing"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func TestProgress(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	b := simpleBook("Progress", "computer-science", "algorithms")
	b.TOC = []catalog.TOCEntry{
		{Kind: "front", Title: "Preface", PageStart: 1, PageEnd: 10},
		{Kind: "chapter", Label: "1", Title: "One", PageStart: 11, PageEnd: 40, Children: []catalog.TOCEntry{
			{Label: "1.1", Title: "A", PageStart: 11, PageEnd: 20},
			{Label: "1.2", Title: "B", PageStart: 21, PageEnd: 40},
		}},
		{Kind: "chapter", Label: "2", Title: "Two", PageStart: 41, PageEnd: 110},
		{Kind: "back", Title: "Index", PageStart: 111, PageEnd: 120},
	}
	id := add(t, s, b)

	mark := func(state catalog.ProgressState, want int, entries ...string) catalog.Progress {
		t.Helper()
		p, err := s.MarkProgress(ctx, id, catalog.ProgressMark{Entries: entries, State: state})
		if err != nil || p.Percent != want {
			t.Fatalf("%s %v: %d%% %v, want %d%%", state, entries, p.Percent, err, want)
		}
		return p
	}
	mark(catalog.ProgressDone, 10, "1.1")
	if r, err := s.Readings(ctx, id); err != nil || len(r) != 1 || r[0].Status != catalog.ReadingNow {
		t.Fatalf("readings = %+v %v", r, err)
	}
	if p := mark(catalog.ProgressDone, 30, "1.2"); len(p.Done) != 3 {
		t.Fatalf("chapter not complete: %v", p.Done)
	}
	mark(catalog.ProgressPending, 10, "1.2")
	mark(catalog.ProgressDone, 30, "1")
	// Undoing one section of a finished chapter keeps the others.
	mark(catalog.ProgressPending, 20, "1.1")
	mark(catalog.ProgressSkipped, 66, "2") // 20 of the 30 pages left
	mark(catalog.ProgressPending, 0, "")
	mark(catalog.ProgressDone, 100)
	mark(catalog.ProgressPending, 70, "1")

	// A path shares the record.
	mark(catalog.ProgressPending, 0)
	path, err := s.SavePath(ctx, catalog.PathInput{Title: "p", Steps: []catalog.StepInput{{Title: "s", Items: []catalog.ItemInput{
		{Book: id.String(), Entry: "1"}, {Book: id.String(), Entry: "2"},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	mark(catalog.ProgressDone, 30, "1")
	path, err = s.GetPath(ctx, path.ID)
	if err != nil || path.Done != 1 || path.Total != 2 {
		t.Fatalf("path = %d/%d %v", path.Done, path.Total, err)
	}
	path, err = s.MarkPath(ctx, path.ID, catalog.ProgressChange{Items: []string{path.Next.ID.String()}, Done: true})
	if p, _ := s.BookProgress(ctx, id); err != nil || path.Done != 2 || p.Percent != 100 {
		t.Fatalf("after path mark: %d done, %+v %v", path.Done, p, err)
	}
}

func TestProgressExercisesDoNotBlock(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	b := simpleBook("Exercises", "computer-science", "algorithms")
	b.TOC = []catalog.TOCEntry{
		{Kind: "chapter", Label: "1", Title: "One", PageStart: 1, PageEnd: 30, Children: []catalog.TOCEntry{
			{Label: "1.1", Title: "A", PageStart: 1, PageEnd: 10},
			{Label: "1.2", Title: "B", PageStart: 11, PageEnd: 20},
			{Title: "Problems", PageStart: 21, PageEnd: 30},
		}},
		// A chapter that happens to be called Problems is still reading.
		{Kind: "chapter", Label: "2", Title: "Problems", PageStart: 31, PageEnd: 60},
	}
	id := add(t, s, b)
	mark := func(entries ...string) catalog.Progress {
		t.Helper()
		p, err := s.MarkProgress(ctx, id, catalog.ProgressMark{Entries: entries, State: catalog.ProgressDone})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	mark("1.1")
	// Chapter 1 and both its sections; its exercises stay pending.
	if p := mark("1.2"); len(p.Done) != 3 || p.Percent != 50 {
		t.Fatalf("chapter not complete: %d%% %v", p.Percent, p.Done)
	}
	// The exercises can still be marked.
	// By title, the section comes before the chapter of the same name.
	if p := mark("Problems"); len(p.Done) != 4 || p.Percent != 50 {
		t.Fatalf("exercises: %d%% %v", p.Percent, p.Done)
	}
}
