package catalog_test

import (
	"testing"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func TestFollowUps(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	b := simpleBook("Ciphers", "computer-science", "algorithms")
	b.TOC = []catalog.TOCEntry{
		{Kind: "chapter", Label: "1", Title: "One", Children: []catalog.TOCEntry{
			{Label: "1.1", Title: "A"}, {Label: "1.2", Title: "B"}, {Title: "Problems"},
		}},
		{Kind: "chapter", Label: "2", Title: "Two"},
	}
	id := add(t, s, b)
	note, err := s.AddNote(ctx, id, catalog.NoteInput{Entry: "1.1", Body: "I want the exercises"})
	if err != nil {
		t.Fatal(err)
	}

	// One bad input records nothing.
	good := catalog.FollowUpInput{Book: id.String(), Note: note.ID.String(), Kind: "practice", Text: "Do the problems", TargetBook: id.String(), TargetEntry: "Problems"}
	if _, err := s.AddFollowUps(ctx, []catalog.FollowUpInput{good, {Book: id.String(), Kind: "later", Text: "x"}}); err == nil {
		t.Fatal("bad kind accepted")
	}
	got, err := s.AddFollowUps(ctx, []catalog.FollowUpInput{
		good,
		{Book: id.String(), Entry: "1.2", Kind: "deeper", Text: "Chapter two", TargetBook: id.String(), TargetEntry: "2"},
		{Book: id.String(), Kind: "question", Text: "Nothing covers this"},
	})
	if err != nil || len(got) != 3 {
		t.Fatalf("add: %+v %v", got, err)
	}
	if got[0].Entry == nil || got[0].Entry.Label != "1.1" || got[0].NoteID != note.ID || got[2].Target != nil {
		t.Fatalf("follow-ups = %+v", got)
	}

	// Finishing the target asks about it, once, and closes nothing.
	p, err := s.MarkProgress(ctx, id, catalog.ProgressMark{Entries: []string{"2"}, State: catalog.ProgressDone})
	if err != nil || len(p.Ready) != 1 || p.Ready[0].ID != got[1].ID {
		t.Fatalf("ready = %+v %v", p.Ready, err)
	}
	p, err = s.MarkProgress(ctx, id, catalog.ProgressMark{Entries: []string{"2"}, State: catalog.ProgressDone})
	if err != nil || len(p.Ready) != 0 {
		t.Fatalf("asked twice: %+v %v", p.Ready, err)
	}

	f, err := s.UpdateFollowUp(ctx, got[1].ID, catalog.FollowUpChange{Status: catalog.FollowUpDone, Resolution: "read it"})
	if err != nil || f.ClosedOn == "" || f.Resolution != "read it" || f.Target == nil {
		t.Fatalf("close: %+v %v", f, err)
	}
	open, err := s.FollowUps(ctx, catalog.FollowUpFilter{Status: catalog.FollowUpOpen, Book: id})
	if err != nil || len(open) != 2 {
		t.Fatalf("open = %d %v", len(open), err)
	}
	f, err = s.UpdateFollowUp(ctx, got[1].ID, catalog.FollowUpChange{Status: catalog.FollowUpOpen, TargetBook: "none"})
	if err != nil || f.ClosedOn != "" || f.Resolution != "" || f.Target != nil {
		t.Fatalf("reopen: %+v %v", f, err)
	}

	// Deleting the note keeps the follow-up.
	if err := s.DeleteNote(ctx, note.ID); err != nil {
		t.Fatal(err)
	}
	all, err := s.FollowUps(ctx, catalog.FollowUpFilter{})
	if err != nil || len(all) != 3 || all[0].NoteID != (catalog.FollowUp{}).NoteID {
		t.Fatalf("after note delete: %+v %v", all, err)
	}
}
