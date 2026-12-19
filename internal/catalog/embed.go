package catalog

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/db"
	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// Embedder turns texts into vectors (a local Ollama model in practice).
type Embedder interface {
	ModelName() string
	// Embed returns one vector per text; query marks search queries, which
	// some models embed differently from documents.
	Embed(ctx context.Context, texts []string, query bool) ([][]float32, error)
}

// SetEmbedder enables semantic search and `embed`. Without one, search is
// full-text only.
func (s *Service) SetEmbedder(e Embedder) { s.embedder = e }

// HasEmbedder reports whether semantic search is configured.
func (s *Service) HasEmbedder() bool { return s.embedder != nil }

// embedItem is one text to embed: a whole book, a chapter-level entry or one
// of the user's notes.
type embedItem struct {
	item, book uuid.UUID
	entry      uuid.UUID // zero for the whole-book vector
	note       uuid.UUID // set for a note
	text       string
}

// embedTexts builds the texts that represent the library: one per book
// (title, authors, topics, description) and one per TOC entry of depth 0
// or 1, with its book, parent and child titles as context (DESIGN.md §6),
// and one per note of the user, from its English rendering when it has one.
func (s *Service) embedTexts(ctx context.Context) ([]embedItem, error) {
	sums, err := s.summaries(ctx)
	if err != nil {
		return nil, err
	}
	ix, err := s.topicIndex(ctx)
	if err != nil {
		return nil, err
	}
	var items []embedItem
	for _, sum := range sums {
		b, err := s.GetBook(ctx, sum.ID)
		if err != nil {
			return nil, err
		}
		var topics []string
		for _, t := range b.Topics {
			topics = append(topics, ix.byslug[t].Name)
		}
		var parts []string
		parts = append(parts, join(": ", b.Title, b.Subtitle))
		if len(sum.Authors) > 0 {
			parts = append(parts, "By "+strings.Join(sum.Authors, ", "))
		}
		if len(topics) > 0 {
			parts = append(parts, "Topics: "+strings.Join(topics, ", "))
		}
		parts = append(parts, b.Description)
		if b.Prerequisites != "" {
			parts = append(parts, "Prerequisites: "+b.Prerequisites)
		}
		var chapters []string
		for _, e := range b.TOC {
			chapters = append(chapters, e.Title)
		}
		if len(chapters) > 0 {
			parts = append(parts, "Contents: "+strings.Join(chapters, "; "))
		}
		items = append(items, embedItem{item: b.ID, book: b.ID, text: join(". ", parts...)})

		var walk func(es []TOCEntry, depth int, parent string)
		walk = func(es []TOCEntry, depth int, parent string) {
			for _, e := range es {
				title := join(" ", e.Label, e.Title)
				head := b.Title + " — " + join(" › ", parent, title)
				var kids []string
				for _, c := range e.Children {
					kids = append(kids, c.Title)
				}
				text := head
				if len(kids) > 0 {
					text += ": " + strings.Join(kids, "; ")
				}
				items = append(items, embedItem{item: e.ID, book: b.ID, entry: e.ID, text: text})
				if depth < 1 {
					walk(e.Children, depth+1, title)
				}
			}
		}
		walk(b.TOC, 0, "")

		notes, err := s.Notes(ctx, b.ID)
		if err != nil {
			return nil, err
		}
		for _, n := range notes {
			head := "Reading note on " + b.Title
			if n.EntryTitle != "" {
				head += " — " + join(" ", n.EntryLabel, n.EntryTitle)
			}
			items = append(items, embedItem{item: n.ID, book: b.ID, entry: n.EntryID, note: n.ID, text: head + ": " + n.searchText()})
		}
	}
	return items, nil
}

func contentHash(model, text string) string {
	h := sha256.Sum256([]byte(model + "\x00" + text))
	return hex.EncodeToString(h[:16])
}

// EmbedStats reports what EmbedLibrary did.
type EmbedStats struct {
	Model     string `json:"model"`
	Items     int    `json:"items"`
	Embedded  int    `json:"embedded"`
	Unchanged int    `json:"unchanged"`
	Removed   int    `json:"removed"`
}

// EmbedLibrary computes missing or stale vectors (by content hash, so only
// changed books and entries are re-embedded) and removes vectors of items
// that no longer exist. progress, if not nil, is called after each batch.
func (s *Service) EmbedLibrary(ctx context.Context, all bool, progress func(done, total int)) (EmbedStats, error) {
	if s.embedder == nil {
		return EmbedStats{}, errors.New("no embedder configured")
	}
	model := s.embedder.ModelName()
	st := EmbedStats{Model: model}
	items, err := s.embedTexts(ctx)
	if err != nil {
		return st, err
	}
	st.Items = len(items)
	rows, err := s.st.ListEmbeddingHashes(ctx)
	if err != nil {
		return st, err
	}
	existing := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		existing[r.ItemID.UUID] = r.ContentHash
	}

	type job struct {
		embedItem
		hash string
	}
	var todo []job
	keep := make(map[uuid.UUID]bool, len(items))
	for _, it := range items {
		keep[it.item] = true
		h := contentHash(model, it.text)
		if !all && existing[it.item] == h {
			st.Unchanged++
			continue
		}
		todo = append(todo, job{it, h})
	}

	const batch = 32
	for start := 0; start < len(todo); start += batch {
		chunk := todo[start:min(start+batch, len(todo))]
		texts := make([]string, len(chunk))
		for i, j := range chunk {
			texts[i] = j.text
		}
		vecs, err := s.embedder.Embed(ctx, texts, false)
		if err != nil {
			return st, err
		}
		err = s.st.InTx(ctx, func(tx store.Tx) error {
			now := s.now()
			for i, j := range chunk {
				v := normalize(vecs[i])
				entry, note := dbtype.NullUUID{}, dbtype.NullUUID{}
				if j.entry != (uuid.UUID{}) {
					entry = dbtype.Some(dbID(j.entry))
				}
				if j.note != (uuid.UUID{}) {
					note = dbtype.Some(dbID(j.note))
				}
				if err := tx.UpsertEmbedding(ctx, db.UpsertEmbeddingParams{
					ItemID: dbID(j.item), BookID: dbID(j.book), TocEntryID: entry, NoteID: note, Model: model,
					Dims: int64(len(v)), ContentHash: j.hash, Vector: encodeVector(v), UpdatedAt: now,
				}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return st, err
		}
		st.Embedded += len(chunk)
		if progress != nil {
			progress(st.Embedded, len(todo))
		}
	}

	for id := range existing {
		if !keep[id] {
			if err := s.st.DeleteEmbedding(ctx, dbID(id)); err != nil {
				return st, err
			}
			st.Removed++
		}
	}
	return st, nil
}

func normalize(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 {
		return v
	}
	inv := float32(1 / math.Sqrt(sum))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * inv
	}
	return out
}

func encodeVector(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return b
}

func decodeVector(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v
}

// vectorCache keeps the vectors in memory between searches; it reloads when
// the embeddings table changes (also from another process).
type vectorCache struct {
	mu    sync.Mutex
	stamp string
	items []vecItem
}

type vecItem struct {
	book, entry, note uuid.UUID
	v                 []float32
}

func (s *Service) vectors(ctx context.Context) ([]vecItem, error) {
	stamp, err := s.st.EmbeddingStamp(ctx)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%s|%d|%s", s.embedder.ModelName(), stamp.N, stamp.Latest)
	c := &s.vecs
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stamp == key {
		return c.items, nil
	}
	rows, err := s.st.ListEmbeddingVectors(ctx, s.embedder.ModelName())
	if err != nil {
		return nil, err
	}
	items := make([]vecItem, len(rows))
	for i, r := range rows {
		items[i] = vecItem{book: r.BookID.UUID, v: decodeVector(r.Vector)}
		if r.TocEntryID.Valid {
			items[i].entry = r.TocEntryID.UUID.UUID
		}
		if r.NoteID.Valid {
			items[i].note = r.NoteID.UUID.UUID
		}
	}
	c.items, c.stamp = items, key
	return items, nil
}

// semHit is a vector match: a whole book (zero entry), a TOC entry or a note.
type semHit struct {
	book, entry, note uuid.UUID
	sim               float64
}

// semantic returns the n items closest in meaning to query. It returns no
// hits (and no error) when nothing has been embedded yet.
func (s *Service) semantic(ctx context.Context, query string, n int) ([]semHit, error) {
	items, err := s.vectors(ctx)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	qv, err := s.embedder.Embed(qctx, []string{query}, true)
	if err != nil {
		return nil, err
	}
	q := normalize(qv[0])
	hits := make([]semHit, 0, len(items))
	for _, it := range items {
		if len(it.v) != len(q) {
			continue
		}
		var dot float32
		for i, x := range it.v {
			dot += x * q[i]
		}
		hits = append(hits, semHit{book: it.book, entry: it.entry, note: it.note, sim: float64(dot)})
	}
	slices.SortFunc(hits, func(a, b semHit) int { return cmp.Compare(b.sim, a.sim) })
	return hits[:min(n, len(hits))], nil
}

// EmbeddingStatus reports how many vectors exist and for which model.
func (s *Service) EmbeddingStatus(ctx context.Context) (count int, model string, err error) {
	stamp, err := s.st.EmbeddingStamp(ctx)
	if err != nil {
		return 0, "", err
	}
	if s.embedder != nil {
		model = s.embedder.ModelName()
	}
	return int(stamp.N), model, nil
}
