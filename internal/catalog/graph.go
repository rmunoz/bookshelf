package catalog

import (
	"cmp"
	"context"
	"slices"
	"uuid"
)

// How books relate through the topic vocabulary. Two books are close when
// they share topics, or when their topics are near each other in the tree
// (one inside the other, or siblings under the same parent).
const (
	affinitySame     = 1.0
	affinityNested   = 0.6 // one topic is an ancestor of the other
	affinitySibling  = 0.35
	affinityCousin   = 0.15 // same top-level topic
	explicitRelBonus = 1.0
)

// topicIndex answers ancestry questions about the topic tree.
type topicIndex struct {
	byslug map[string]Topic
}

func (s *Service) topicIndex(ctx context.Context) (topicIndex, error) {
	flat, err := s.ListTopics(ctx, "")
	if err != nil {
		return topicIndex{}, err
	}
	ix := topicIndex{byslug: make(map[string]Topic, len(flat))}
	for _, t := range flat {
		ix.byslug[t.Slug] = t
	}
	return ix, nil
}

// ancestors returns the parents of slug, nearest first.
func (ix topicIndex) ancestors(slug string) []string {
	var out []string
	for p := ix.byslug[slug].Parent; p != "" && !slices.Contains(out, p); p = ix.byslug[p].Parent {
		out = append(out, p)
	}
	return out
}

func (ix topicIndex) root(slug string) string {
	if a := ix.ancestors(slug); len(a) > 0 {
		return a[len(a)-1]
	}
	return slug
}

// affinity scores how close two topics are, in [0, 1].
func (ix topicIndex) affinity(t, u string) float64 {
	switch {
	case t == u:
		return affinitySame
	case slices.Contains(ix.ancestors(t), u), slices.Contains(ix.ancestors(u), t):
		return affinityNested
	case ix.byslug[t].Parent != "" && ix.byslug[t].Parent == ix.byslug[u].Parent:
		return affinitySibling
	case ix.root(t) == ix.root(u):
		return affinityCousin
	}
	return 0
}

// similarity is a symmetric score in [0, 1] of how much two topic sets
// overlap: the average, over every topic of both books, of its best match
// in the other book.
func (ix topicIndex) similarity(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	best := func(t string, in []string) float64 {
		m := 0.0
		for _, u := range in {
			m = max(m, ix.affinity(t, u))
		}
		return m
	}
	sum := 0.0
	for _, t := range a {
		sum += best(t, b)
	}
	for _, u := range b {
		sum += best(u, a)
	}
	return sum / float64(len(a)+len(b))
}

// RelatedBook is a book close to another one, with the reasons.
type RelatedBook struct {
	Book         BookSummary `json:"book"`
	Score        float64     `json:"score"`
	Relations    []string    `json:"relations,omitempty"`     // e.g. "prerequisite of this", "follow_up"
	SharedTopics []string    `json:"shared_topics,omitempty"` // topics both books have
	NearTopics   []string    `json:"near_topics,omitempty"`   // the other book's topics near this one's
}

// edge is a stored relation between two books.
type edge struct {
	From, To uuid.UUID
	Kind     RelationKind
	Note     string
}

func (s *Service) allRelations(ctx context.Context) ([]edge, error) {
	rows, err := s.st.ListAllRelations(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]edge, len(rows))
	for i, r := range rows {
		out[i] = edge{From: r.FromBookID.UUID, To: r.ToBookID.UUID, Kind: RelationKind(r.Kind), Note: r.Note.String}
	}
	return out, nil
}

// RelatedBooks ranks the books closest to id: explicit relations first,
// then by topic similarity. limit <= 0 means 12.
func (s *Service) RelatedBooks(ctx context.Context, id uuid.UUID, limit int) ([]RelatedBook, error) {
	if limit <= 0 {
		limit = 12
	}
	books, err := s.summaries(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(books, func(b BookSummary) bool { return b.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	me := books[i]
	ix, err := s.topicIndex(ctx)
	if err != nil {
		return nil, err
	}
	rels, err := s.allRelations(ctx)
	if err != nil {
		return nil, err
	}
	explicit := map[uuid.UUID][]string{}
	for _, r := range rels {
		switch id {
		case r.From:
			explicit[r.To] = append(explicit[r.To], string(r.Kind))
		case r.To:
			explicit[r.From] = append(explicit[r.From], string(r.Kind)+" (incoming)")
		}
	}

	out := []RelatedBook{}
	for _, b := range books {
		if b.ID == id || b.Wish != nil {
			continue
		}
		// A book's neighbors are books, and papers only when related to it.
		if b.Paper != nil && me.Paper == nil && len(explicit[b.ID]) == 0 {
			continue
		}
		rb := RelatedBook{Book: b, Score: ix.similarity(me.Topics, b.Topics), Relations: explicit[b.ID]}
		if len(rb.Relations) > 0 {
			rb.Score += explicitRelBonus
		}
		if rb.Score == 0 {
			continue
		}
		for _, t := range b.Topics {
			if slices.Contains(me.Topics, t) {
				rb.SharedTopics = append(rb.SharedTopics, t)
				continue
			}
			for _, u := range me.Topics {
				if ix.affinity(t, u) >= affinitySibling {
					rb.NearTopics = append(rb.NearTopics, t)
					break
				}
			}
		}
		out = append(out, rb)
	}
	slices.SortStableFunc(out, func(a, b RelatedBook) int { return cmp.Compare(b.Score, a.Score) })
	return out[:min(limit, len(out))], nil
}

// GraphNode is a book or a topic in a library graph.
type GraphNode struct {
	ID     string `json:"id"`   // book UUID or "topic:<slug>"
	Kind   string `json:"kind"` // book or topic
	Label  string `json:"label"`
	Area   string `json:"area"`
	Level  Level  `json:"level,omitempty"`  // books
	Books  int    `json:"books,omitempty"`  // topics: books tagged with it in the graph
	Center bool   `json:"center,omitzero"`  // the book a neighborhood graph is about
	Sub    string `json:"sub,omitempty"`    // books: authors
	Year   int    `json:"year,omitzero"`    // books
	Slug   string `json:"slug,omitempty"`   // topics
	Parent string `json:"parent,omitempty"` // topics: parent slug
}

// GraphEdge links two nodes. Kinds: "tagged" (book → topic), "subtopic"
// (topic → parent), "similar" (book — book, by topics) and the relation
// kinds (book → book).
type GraphEdge struct {
	Source  string  `json:"source"`
	Target  string  `json:"target"`
	Kind    string  `json:"kind"`
	Weight  float64 `json:"weight,omitzero"`
	Primary bool    `json:"primary,omitzero"` // tagged: the book's primary topic
	Note    string  `json:"note,omitempty"`
}

// Graph is a node-link view of (part of) the library.
type Graph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// GraphOptions selects what a graph shows.
type GraphOptions struct {
	Area  string    // only books of this area
	Topic string    // only books tagged with this topic or its subtopics
	Book  uuid.UUID // a neighborhood graph around this book
	// Mode "topics" (default) shows books linked through topic nodes;
	// "books" links books directly, weighted by topic similarity.
	Mode string
	// MinSimilarity drops weaker "similar" edges (books mode). Default 0.3.
	MinSimilarity float64
	// Neighbors is how many related books a neighborhood graph includes
	// (default 15).
	Neighbors int
}

// Graph builds a node-link view of the library for visualization.
func (s *Service) Graph(ctx context.Context, o GraphOptions) (Graph, error) {
	if o.MinSimilarity <= 0 {
		o.MinSimilarity = 0.3
	}
	if o.Neighbors <= 0 {
		o.Neighbors = 15
	}
	ix, err := s.topicIndex(ctx)
	if err != nil {
		return Graph{}, err
	}
	rels, err := s.allRelations(ctx)
	if err != nil {
		return Graph{}, err
	}

	var books []BookSummary
	if o.Book != (uuid.UUID{}) {
		me, err := s.Summary(ctx, o.Book)
		if err != nil {
			return Graph{}, err
		}
		related, err := s.RelatedBooks(ctx, o.Book, o.Neighbors)
		if err != nil {
			return Graph{}, err
		}
		books = append(books, me)
		for _, r := range related {
			books = append(books, r.Book)
		}
	} else {
		if books, err = s.ListBooks(ctx, Filter{Area: o.Area, Topic: o.Topic}); err != nil {
			return Graph{}, err
		}
	}

	g := Graph{Nodes: []GraphNode{}, Edges: []GraphEdge{}}
	inGraph := map[uuid.UUID]bool{}
	for _, b := range books {
		inGraph[b.ID] = true
		g.Nodes = append(g.Nodes, GraphNode{
			ID: b.ID.String(), Kind: "book", Label: b.Title, Area: b.Area, Level: b.Level,
			Center: b.ID == o.Book, Sub: joinNames(b.Authors), Year: b.PublishedYear,
		})
	}

	if o.Mode == "books" {
		for i, a := range books {
			for _, b := range books[i+1:] {
				if w := ix.similarity(a.Topics, b.Topics); w >= o.MinSimilarity {
					g.Edges = append(g.Edges, GraphEdge{Source: a.ID.String(), Target: b.ID.String(), Kind: "similar", Weight: round2(w)})
				}
			}
		}
	} else {
		topicBooks := map[string]int{}
		var addTopic func(slug string)
		added := map[string]bool{}
		addTopic = func(slug string) {
			if added[slug] {
				return
			}
			t, ok := ix.byslug[slug]
			if !ok {
				return
			}
			added[slug] = true
			if t.Parent != "" {
				addTopic(t.Parent)
				g.Edges = append(g.Edges, GraphEdge{Source: "topic:" + slug, Target: "topic:" + t.Parent, Kind: "subtopic"})
			}
		}
		for _, b := range books {
			for i, t := range b.Topics {
				addTopic(t)
				topicBooks[t]++
				g.Edges = append(g.Edges, GraphEdge{Source: b.ID.String(), Target: "topic:" + t, Kind: "tagged", Primary: i == 0})
			}
		}
		slugs := make([]string, 0, len(added))
		for slug := range added {
			slugs = append(slugs, slug)
		}
		slices.Sort(slugs)
		for _, slug := range slugs {
			t := ix.byslug[slug]
			g.Nodes = append(g.Nodes, GraphNode{
				ID: "topic:" + slug, Kind: "topic", Label: t.Name, Area: t.Area,
				Books: topicBooks[slug], Slug: slug, Parent: t.Parent,
			})
		}
	}

	for _, r := range rels {
		if inGraph[r.From] && inGraph[r.To] {
			g.Edges = append(g.Edges, GraphEdge{Source: r.From.String(), Target: r.To.String(), Kind: string(r.Kind), Note: r.Note})
		}
	}
	return g, nil
}

func joinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	case 2:
		return names[0] + " & " + names[1]
	}
	return names[0] + " et al."
}

func round2(f float64) float64 { return float64(int(f*100+0.5)) / 100 }
