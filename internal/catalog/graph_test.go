package catalog_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func add(t *testing.T, s *catalog.Service, b catalog.Book) uuid.UUID {
	t.Helper()
	res, err := s.AddBook(t.Context(), b)
	if err != nil {
		t.Fatal(err)
	}
	return res.ID
}

func simpleBook(title, area string, topics ...string) catalog.Book {
	return catalog.Book{
		Title: title, Authors: []catalog.Contributor{{Name: "A. Author"}}, Area: area, Topics: topics,
		Copies: []catalog.Copy{{Format: catalog.FormatPhysical}},
	}
}

func TestRelatedBooks(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	ax := add(t, s, axler())
	kr := add(t, s, kreyszig())
	an := add(t, s, simpleBook("Principles of Mathematical Analysis", "mathematics", "analysis"))
	al := add(t, s, simpleBook("Algorithms", "computer-science", "algorithms"))
	if err := s.Relate(ctx, ax, catalog.RelPrerequisite, an, ""); err != nil {
		t.Fatal(err)
	}

	rel, err := s.RelatedBooks(ctx, kr, 0)
	if err != nil {
		t.Fatal(err)
	}
	ids := func(rs []catalog.RelatedBook) []uuid.UUID {
		var out []uuid.UUID
		for _, r := range rs {
			out = append(out, r.Book.ID)
		}
		return out
	}
	// Axler shares linear-algebra; Rudin's analysis is the parent of
	// functional-analysis; the algorithms book is unrelated.
	if got := ids(rel); !slices.Equal(got, []uuid.UUID{ax, an}) {
		t.Fatalf("related to Kreyszig = %v, want [axler analysis]", got)
	}
	if !slices.Equal(rel[0].SharedTopics, []string{"linear-algebra"}) || !slices.Equal(rel[1].NearTopics, []string{"analysis"}) {
		t.Errorf("reasons = %+v / %+v", rel[0], rel[1])
	}

	// An explicit relation ranks first even without shared topics.
	rel, err = s.RelatedBooks(ctx, an, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rel[0].Book.ID != ax || len(rel[0].Relations) != 1 || rel[0].Relations[0] != "prerequisite (incoming)" {
		t.Errorf("related to analysis[0] = %+v", rel[0])
	}
	if slices.Contains(ids(rel), al) {
		t.Error("algorithms book should not be related to analysis")
	}
}

func TestGraph(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	ax := add(t, s, axler())
	kr := add(t, s, kreyszig())
	add(t, s, simpleBook("Algorithms", "computer-science", "algorithms"))
	if err := s.Relate(ctx, ax, catalog.RelPrerequisite, kr, ""); err != nil {
		t.Fatal(err)
	}

	kinds := func(g catalog.Graph) map[string]int {
		m := map[string]int{}
		for _, n := range g.Nodes {
			m["node:"+n.Kind]++
		}
		for _, e := range g.Edges {
			m[e.Kind]++
		}
		return m
	}

	g, err := s.Graph(ctx, catalog.GraphOptions{Area: "mathematics"})
	if err != nil {
		t.Fatal(err)
	}
	// 2 books; topics linear-algebra, functional-analysis and its parent analysis.
	want := map[string]int{"node:book": 2, "node:topic": 3, "tagged": 3, "subtopic": 1, "prerequisite": 1}
	if got := kinds(g); !mapsEqual(got, want) {
		t.Errorf("topics graph = %v, want %v", got, want)
	}

	g, err = s.Graph(ctx, catalog.GraphOptions{Mode: "books"})
	if err != nil {
		t.Fatal(err)
	}
	want = map[string]int{"node:book": 3, "similar": 1, "prerequisite": 1}
	if got := kinds(g); !mapsEqual(got, want) {
		t.Errorf("books graph = %v, want %v", got, want)
	}

	g, err = s.Graph(ctx, catalog.GraphOptions{Book: kr})
	if err != nil {
		t.Fatal(err)
	}
	centers := 0
	for _, n := range g.Nodes {
		if n.Center {
			centers++
			if n.ID != kr.String() {
				t.Errorf("center = %s", n.ID)
			}
		}
	}
	if centers != 1 || kinds(g)["node:book"] != 2 {
		t.Errorf("neighborhood graph = %v", kinds(g))
	}
}

func mapsEqual(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestReadingsAndNotes(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	ax := add(t, s, axler())
	kr := add(t, s, kreyszig())

	step := func(id uuid.UUID, ch catalog.ReadingChange) catalog.Reading {
		t.Helper()
		r, err := s.SetReading(ctx, id, ch)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	step(ax, catalog.ReadingChange{Status: catalog.ReadingWant, Date: "2026-10-01"})
	r := step(ax, catalog.ReadingChange{Status: catalog.ReadingNow, Date: "2026-11-02"})
	r2 := step(ax, catalog.ReadingChange{Status: catalog.ReadingFinished, Date: "2026-12-03", Rating: 5})
	if r2.ID != r.ID || r2.StartedOn != "2026-11-02" || r2.FinishedOn != "2026-12-03" || r2.Rating != 5 {
		t.Fatalf("finished reading = %+v (started as %+v)", r2, r)
	}
	// A new "reading" after finishing is a re-read.
	r3 := step(ax, catalog.ReadingChange{Status: catalog.ReadingNow, Date: "2027-01"})
	if r3.ID == r2.ID || r3.StartedOn != "2027-01" || r3.Rating != 0 {
		t.Fatalf("re-read = %+v", r3)
	}
	if rs, _ := s.Readings(ctx, ax); len(rs) != 2 {
		t.Fatalf("readings = %+v", rs)
	}
	if _, err := s.SetReading(ctx, ax, catalog.ReadingChange{Status: "skimmed"}); err == nil {
		t.Error("bad status accepted")
	}
	if _, err := s.SetReading(ctx, ax, catalog.ReadingChange{Status: catalog.ReadingNow, Date: "12/2026"}); err == nil {
		t.Error("bad date accepted")
	}

	reading, err := s.ListBooks(ctx, catalog.Filter{Reading: catalog.ReadingNow})
	if err != nil || len(reading) != 1 || reading[0].ID != ax {
		t.Fatalf("reading filter = %+v %v", reading, err)
	}
	if none, _ := s.ListBooks(ctx, catalog.Filter{Reading: "none"}); len(none) != 1 || none[0].ID != kr {
		t.Fatalf("none filter = %+v", none)
	}

	n, err := s.AddNote(ctx, ax, catalog.NoteInput{Entry: "6B", Body: "Orthonormal bases make adjoints easy."})
	if err != nil || n.EntryTitle != "Orthonormal Bases" {
		t.Fatalf("note = %+v %v", n, err)
	}
	if _, err := s.AddNote(ctx, ax, catalog.NoteInput{Entry: "99", Body: "x"}); err == nil {
		t.Error("note on missing entry accepted")
	}
	// Notes survive a TOC rewrite that keeps entry ids.
	b, _ := s.GetBook(ctx, ax)
	b.Level = catalog.LevelIntermediate
	if _, err := s.UpdateBook(ctx, b); err != nil {
		t.Fatal(err)
	}
	notes, err := s.Notes(ctx, ax)
	if err != nil || len(notes) != 1 || notes[0].EntryLabel != "6B" {
		t.Fatalf("notes after update = %+v %v", notes, err)
	}
	id, err := s.FindNote(ctx, catalog.ShortID(n.ID))
	if err != nil || id != n.ID {
		t.Fatalf("find note: %v %v", id, err)
	}
	if err := s.DeleteNote(ctx, id); err != nil {
		t.Fatal(err)
	}
	if sums, _ := s.ListBooks(ctx, catalog.Filter{}); sums[0].Notes+sums[1].Notes != 0 {
		t.Error("note count not updated")
	}
}
