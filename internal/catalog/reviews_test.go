package catalog_test

import (
	"testing"
	"time"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func TestReviews(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	b := simpleBook("Ciphers", "computer-science", "algorithms")
	b.TOC = []catalog.TOCEntry{{Kind: "chapter", Label: "2", Title: "Streams", Children: []catalog.TOCEntry{{Label: "2.1", Title: "A"}}}}
	id := add(t, s, b).String()

	day := func(offset int) string { return time.Now().UTC().AddDate(0, 0, offset).Format(time.DateOnly) }
	answers := func(outcomes ...string) []catalog.AnswerInput {
		var out []catalog.AnswerInput
		for _, o := range outcomes {
			out = append(out, catalog.AnswerInput{Question: "Why?", Answer: "Porque sí", Lang: "es", Outcome: o, Feedback: "Because.", Section: "2.1"})
		}
		return out
	}

	r, err := s.ScheduleReview(ctx, id, "2", "")
	if err != nil || r.Due != day(7) || r.IsDue || r.Entry == nil || r.Count != 0 {
		t.Fatalf("schedule: %+v %v", r, err)
	}
	if due, err := s.Reviews(ctx, catalog.ReviewFilter{Due: true}); err != nil || len(due) != 0 {
		t.Fatalf("due = %+v %v", due, err)
	}

	// Nothing is stored when one answer is wrong.
	if _, err := s.RecordReview(ctx, id, "2", "", answers("good", "fine")); err == nil {
		t.Fatal("bad outcome accepted")
	}

	// A missed question brings the chapter back in a week, then the gaps grow.
	for i, step := range []struct {
		outcomes []string
		want     string
	}{
		{[]string{"good", "missed"}, day(7)},
		{[]string{"good", "good"}, day(30)},
		{[]string{"partial", "partial"}, day(45)},
		{[]string{"good", "good"}, ""},
	} {
		r, err = s.RecordReview(ctx, id, "2", "", answers(step.outcomes...))
		if err != nil || r.Due != step.want || r.Count != i+1 {
			t.Fatalf("quiz %d: due %q, want %q (%v)", i+1, r.Due, step.want, err)
		}
	}
	if len(r.Sessions) != 4 || r.Sessions[0].Answers[0].Answer != "Porque sí" || r.Sessions[0].Answers[0].Section.Label != "2.1" {
		t.Fatalf("history = %+v", r.Sessions)
	}

	// Overdue reviews come oldest first; dropping one keeps its history.
	if _, err := s.ScheduleReview(ctx, id, "2.1", day(-1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ScheduleReview(ctx, id, "2", day(-10)); err != nil {
		t.Fatal(err)
	}
	due, err := s.Reviews(ctx, catalog.ReviewFilter{Due: true})
	if err != nil || len(due) != 2 || due[0].Entry.Label != "2" || len(due[0].Last.Reread) != 0 || due[0].Sessions != nil {
		t.Fatalf("due = %+v %v", due, err)
	}
	r, err = s.DropReview(ctx, id, "2")
	if err != nil || r.Due != "" || r.Count != 4 {
		t.Fatalf("drop: %+v %v", r, err)
	}
}
