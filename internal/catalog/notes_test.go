package catalog_test

import (
	"strings"
	"testing"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func TestNoteLanguageAndValidation(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	ax := add(t, s, axler())

	// Spanish note with an English rendering; defaults for the rest.
	n, err := s.AddNote(ctx, ax, catalog.NoteInput{
		Entry: "6B", Body: "Las bases ortonormales simplifican los adjuntos.", Lang: "ES",
		BodyEN: "Orthonormal bases simplify adjoints.", Source: "voice", Page: 12,
	})
	if err != nil || n.Lang != "es" || n.Source != "voice" || n.Page != 12 {
		t.Fatalf("note = %+v %v", n, err)
	}
	// English notes never keep a rendering; the source defaults to typed.
	e, err := s.AddNote(ctx, ax, catalog.NoteInput{Body: "Plain English.", BodyEN: "ignored"})
	if err != nil || e.Lang != "en" || e.BodyEN != "" || e.Source != "typed" {
		t.Fatalf("english note = %+v %v", e, err)
	}
	for _, bad := range []catalog.NoteInput{
		{Body: "x", Lang: "spanish"}, {Body: "x", Source: "carrier pigeon"}, {Body: "  "}, {Body: "x", Page: -1},
	} {
		if _, err := s.AddNote(ctx, ax, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}

	notes, err := s.Notes(ctx, ax)
	if err != nil || len(notes) != 2 || notes[0].BodyEN == "" || notes[0].Body != "Las bases ortonormales simplifican los adjuntos." {
		t.Fatalf("notes = %+v %v", notes, err)
	}

	if err := s.UpdateNote(ctx, n.ID, catalog.NoteInput{Body: "Las bases ortonormales facilitan los adjuntos.", Lang: "es", BodyEN: "Orthonormal bases make adjoints easy."}); err != nil {
		t.Fatal(err)
	}
	notes, _ = s.Notes(ctx, ax)
	if notes[0].BodyEN != "Orthonormal bases make adjoints easy." || notes[0].Source != "voice" || notes[0].EntryLabel != "6B" {
		t.Fatalf("after update = %+v", notes[0])
	}
}

// Notes are found by words (original and English rendering) and by meaning,
// and a book surfaces when only its notes match.
func TestNoteSearch(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	ax := add(t, s, axler())
	other := add(t, s, simpleBook("Algorithms", "computer-science", "algorithms"))

	n, err := s.AddNote(ctx, ax, catalog.NoteInput{
		Entry: "6B", Body: "Me sorprende que la proyección ortogonal minimice la distancia.", Lang: "es",
		BodyEN: "I am surprised that orthogonal projection minimizes the distance.", Source: "voice",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddNote(ctx, other, catalog.NoteInput{Body: "Sorting is boring."}); err != nil {
		t.Fatal(err)
	}

	// English words reach the Spanish note through its rendering; Spanish
	// words (with accents folded) through the original.
	for _, q := range []string{"orthogonal projection", "proyeccion ortogonal"} {
		res, err := s.SearchDetailed(ctx, catalog.SearchOptions{Query: q})
		if err != nil || len(res.Results) != 1 || res.Results[0].Book.ID != ax {
			t.Fatalf("%q: %+v %v", q, res, err)
		}
		r := res.Results[0]
		if len(r.Notes) != 1 || r.Notes[0].ID != n.ID || r.Notes[0].Lang != "es" || r.Notes[0].EntryLabel != "6B" ||
			!strings.Contains(r.Notes[0].Snippet, "[") {
			t.Fatalf("%q: notes = %+v", q, r.Notes)
		}
	}
	// One stray word of several does not surface a book through its notes.
	res, _ := s.SearchDetailed(ctx, catalog.SearchOptions{Query: "projection banana", Mode: "text"})
	if len(res.Results) != 0 {
		t.Fatalf("loose note match surfaced %+v", res.Results)
	}

	// Meaning: the vector comes from the English rendering, so a Spanish
	// note with no English words is found by an English concept.
	sig, err := s.AddNote(ctx, other, catalog.NoteInput{
		Body: "Una señal con ruido necesita un filtro que se adapte.", Lang: "es",
		BodyEN: "A noisy signal needs an adaptive kalman filter.",
	})
	if err != nil {
		t.Fatal(err)
	}
	s.SetEmbedder(&conceptEmbedder{})
	st, err := s.EmbedLibrary(ctx, false, nil)
	if err != nil || st.Embedded != st.Items {
		t.Fatalf("embed = %+v %v", st, err)
	}
	res, err = s.SearchDetailed(ctx, catalog.SearchOptions{Query: "kalman", Mode: "meaning"})
	if err != nil || len(res.Results) == 0 || res.Results[0].Book.ID != other ||
		len(res.Results[0].Notes) != 1 || res.Results[0].Notes[0].ID != sig.ID || res.Results[0].Match != "meaning" {
		t.Fatalf("meaning: %+v %v", res, err)
	}

	// Editing the note re-embeds only it, and deleting it removes it from search.
	if err := s.UpdateNote(ctx, n.ID, catalog.NoteInput{Body: "Cambio de idea sobre las matrices.", Lang: "es", BodyEN: "Changed my mind about matrices."}); err != nil {
		t.Fatal(err)
	}
	st, _ = s.EmbedLibrary(ctx, false, nil)
	if st.Embedded != 1 {
		t.Fatalf("incremental embed = %+v", st)
	}
	if res, _ := s.SearchDetailed(ctx, catalog.SearchOptions{Query: "orthogonal projection", Mode: "text"}); len(res.Results) != 0 {
		t.Fatalf("old text still found: %+v", res.Results)
	}
	if err := s.DeleteNote(ctx, n.ID); err != nil {
		t.Fatal(err)
	}
	if res, _ := s.SearchDetailed(ctx, catalog.SearchOptions{Query: "matrices", Mode: "text"}); len(res.Results) != 0 && len(res.Results[0].Notes) != 0 {
		t.Fatalf("deleted note still found: %+v", res.Results[0].Notes)
	}
	// Deleting a book cascades to its notes (and their index rows and vectors).
	if _, err := s.AddNote(ctx, other, catalog.NoteInput{Body: "Quicksort is not boring after all."}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBook(ctx, other); err != nil {
		t.Fatal(err)
	}
	if res, _ := s.SearchDetailed(ctx, catalog.SearchOptions{Query: "quicksort", Mode: "text"}); len(res.Results) != 0 {
		t.Fatalf("note of a deleted book found: %+v", res.Results)
	}
}
