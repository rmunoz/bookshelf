package catalog_test

import (
	"testing"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func TestLearningPath(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	ax := add(t, s, axler())
	other := add(t, s, simpleBook("Algorithms", "computer-science", "algorithms"))

	in := catalog.PathInput{
		Title: "Inner products", Goal: "Adjoints", Gaps: []string{"compact operators"},
		Steps: []catalog.StepInput{
			{Title: "Spaces", Items: []catalog.ItemInput{{Book: ax.String(), Entry: "6B"}, {Book: other.String(), Companion: true}}},
			{Title: "More", Items: []catalog.ItemInput{{Task: "Read FIPS 203", URL: "https://csrc.nist.gov/pubs/fips/203/final"}}},
		},
	}
	p, err := s.SavePath(ctx, in)
	if err != nil || p.Total != 2 || p.Done != 0 || p.Next == nil || p.Next.EntryLabel != "6B" || len(p.Gaps) != 1 {
		t.Fatalf("saved = %+v %v", p, err)
	}

	// A step number marks its required items, not the companions.
	p, err = s.MarkPath(ctx, p.ID, catalog.ProgressChange{Items: []string{"1"}, Done: true, Date: "2026-12-01"})
	if err != nil || p.Done != 1 || p.Next.Step != 2 || p.Steps[0].Items[1].DoneOn != "" {
		t.Fatalf("marked = %+v %v", p, err)
	}
	// Unknown references change nothing.
	if _, err := s.MarkPath(ctx, p.ID, catalog.ProgressChange{Items: []string{"2", "9"}, Done: true}); err == nil {
		t.Fatal("accepted an unknown step")
	}

	// Editing keeps the progress of items that stay.
	in.ID = "Inner products"
	in.Steps[0], in.Steps[1] = in.Steps[1], in.Steps[0]
	edited, err := s.SavePath(ctx, in)
	if err != nil || edited.ID != p.ID || edited.Done != 1 || edited.Steps[1].Done != 1 || edited.Next.Step != 1 {
		t.Fatalf("edited = %+v %v", edited, err)
	}

	short := p.ID.String()[28:]
	if id, err := s.FindPath(ctx, short); err != nil || id != p.ID {
		t.Fatalf("find by suffix: %v %v", id, err)
	}
	all, err := s.Paths(ctx)
	if err != nil || len(all) != 1 || all[0].Steps != nil || all[0].Done != 1 {
		t.Fatalf("paths = %+v %v", all, err)
	}

	for _, bad := range []catalog.PathInput{
		{Title: "x"},
		{Title: "x", Steps: []catalog.StepInput{{Title: "s", Items: []catalog.ItemInput{{Task: "t", URL: "javascript:alert(1)"}}}}},
		{Title: "x", Steps: []catalog.StepInput{{Title: "s", Items: []catalog.ItemInput{{}}}}},
		{Steps: in.Steps},
		{Title: "x", Steps: []catalog.StepInput{{Title: "s", Items: []catalog.ItemInput{{Book: ax.String(), Entry: "99"}}}}},
	} {
		if _, err := s.SavePath(ctx, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}

	if err := s.DeletePath(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.Paths(ctx); len(all) != 0 {
		t.Fatalf("after delete = %+v", all)
	}
}
