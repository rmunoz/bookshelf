package catalog_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

// conceptEmbedder is a fake model: each dimension is a concept, and a text
// scores on a concept when it mentions any of its words. Queries can so
// match texts that share no words with them.
type conceptEmbedder struct {
	calls, texts int
	fail         bool
}

var concepts = [][]string{
	{"inner", "orthonormal", "angle", "hilbert", "geometry"},
	{"vector", "linear", "matrix", "space"},
	{"algorithm", "sorting", "graph"},
	{"functional", "operator", "banach"},
}

func (c *conceptEmbedder) ModelName() string { return "concepts" }

func (c *conceptEmbedder) Embed(_ context.Context, texts []string, _ bool) ([][]float32, error) {
	if c.fail {
		return nil, errors.New("connection refused")
	}
	c.calls++
	c.texts += len(texts)
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v := make([]float32, len(concepts)+1)
		v[len(concepts)] = 0.05 // never all-zero
		low := strings.ToLower(t)
		for d, words := range concepts {
			for _, w := range words {
				v[d] += float32(strings.Count(low, w))
			}
		}
		out[i] = v
	}
	return out, nil
}

func TestEmbedAndHybridSearch(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	seedTopics(t, s)
	ax := add(t, s, axler())
	add(t, s, kreyszig())
	add(t, s, simpleBook("Algorithms", "computer-science", "algorithms"))

	emb := &conceptEmbedder{}
	s.SetEmbedder(emb)

	// Nothing embedded yet: search still works, full-text only.
	res, err := s.SearchDetailed(ctx, catalog.SearchOptions{Query: "inner product"})
	if err != nil || res.Semantic != "empty" || len(res.Results) == 0 {
		t.Fatalf("before embedding: %+v %v", res, err)
	}

	st, err := s.EmbedLibrary(ctx, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 3 books + Axler's 2 chapters and 4 sections + Kreyszig's chapter and 2 sections.
	if st.Items != 12 || st.Embedded != 12 {
		t.Fatalf("embed stats = %+v", st)
	}
	again, err := s.EmbedLibrary(ctx, false, nil)
	if err != nil || again.Embedded != 0 || again.Unchanged != 12 {
		t.Fatalf("second embed = %+v %v", again, err)
	}

	// "angle" appears in no title: only meaning can find it.
	res, err = s.SearchDetailed(ctx, catalog.SearchOptions{Query: "angle"})
	if err != nil || res.Semantic != "on" || len(res.Results) == 0 {
		t.Fatalf("semantic search: %+v %v", res, err)
	}
	top := res.Results[0]
	if top.Book.ID != ax || top.Match != "meaning" || len(top.Entries) == 0 || !strings.Contains(top.Entries[0].Title, "Inner") && !strings.Contains(top.Entries[0].Title, "Orthonormal") {
		t.Fatalf("top result = %+v", top)
	}

	// Text mode ignores vectors.
	res, err = s.SearchDetailed(ctx, catalog.SearchOptions{Query: "angle", Mode: "text"})
	if err != nil || res.Semantic != "off" || len(res.Results) != 0 {
		t.Fatalf("text mode: %+v %v", res, err)
	}

	// Found both ways ranks as "both".
	res, _ = s.SearchDetailed(ctx, catalog.SearchOptions{Query: "orthonormal"})
	if res.Results[0].Book.ID != ax || res.Results[0].Match != "both" {
		t.Fatalf("hybrid: %+v", res.Results[0])
	}

	// Editing a book re-embeds only what changed.
	b, _ := s.GetBook(ctx, ax)
	b.Description = "Now with a description about matrices."
	if _, err := s.UpdateBook(ctx, b); err != nil {
		t.Fatal(err)
	}
	st, err = s.EmbedLibrary(ctx, false, nil)
	if err != nil || st.Embedded != 1 {
		t.Fatalf("incremental embed = %+v %v", st, err)
	}

	// Deleting a book removes its vectors.
	if err := s.DeleteBook(ctx, ax); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := s.EmbeddingStatus(ctx); n != 5 {
		t.Fatalf("vectors after delete = %d, want 5", n)
	}

	// A failing embedder degrades to full text.
	emb.fail = true
	res, err = s.SearchDetailed(ctx, catalog.SearchOptions{Query: "functional"})
	if err != nil || res.Semantic != "unavailable" || len(res.Results) != 1 {
		t.Fatalf("degraded: %+v %v", res, err)
	}
}
