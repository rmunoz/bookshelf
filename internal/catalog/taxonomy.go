package catalog

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/db"
	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

var slugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Slugify turns a name into a slug: "Functional Analysis" → "functional-analysis".
func Slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// --- areas -----------------------------------------------------------------

// ListAreas returns all areas with their book counts.
func (s *Service) ListAreas(ctx context.Context) ([]Area, error) {
	rows, err := s.st.ListAreas(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := s.st.CountBooksPerArea(ctx)
	if err != nil {
		return nil, err
	}
	n := map[dbtype.UUID]int{}
	for _, c := range counts {
		n[c.AreaID] = int(c.Books)
	}
	out := make([]Area, len(rows))
	for i, r := range rows {
		out[i] = Area{Slug: r.Slug, Name: r.Name, Description: r.Description.String, Books: n[r.ID]}
	}
	return out, nil
}

// AddArea adds a new area. Areas are meant to stay few; add them deliberately.
func (s *Service) AddArea(ctx context.Context, a Area) error {
	a.Name = strings.TrimSpace(a.Name)
	if a.Slug == "" {
		a.Slug = Slugify(a.Name)
	}
	if a.Name == "" || !slugRE.MatchString(a.Slug) {
		return fmt.Errorf("area needs a name and a valid slug (got %q)", a.Slug)
	}
	return s.st.CreateArea(ctx, db.CreateAreaParams{
		ID: dbtype.NewV7(), Slug: a.Slug, Name: a.Name, Description: ns(a.Description), CreatedAt: s.now(),
	})
}

// --- topics ----------------------------------------------------------------

// ListTopics returns the topics, optionally of one area, sorted by name.
func (s *Service) ListTopics(ctx context.Context, area string) ([]Topic, error) {
	areas, err := s.st.ListAreas(ctx)
	if err != nil {
		return nil, err
	}
	areaSlug := map[dbtype.UUID]string{}
	for _, a := range areas {
		areaSlug[a.ID] = a.Slug
	}
	rows, err := s.st.ListTopics(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := s.st.CountBooksPerTopic(ctx)
	if err != nil {
		return nil, err
	}
	n := map[dbtype.UUID]int{}
	for _, c := range counts {
		n[c.TopicID] = int(c.Books)
	}
	topicSlug := map[dbtype.UUID]string{}
	for _, r := range rows {
		topicSlug[r.ID] = r.Slug
	}
	var out []Topic
	for _, r := range rows {
		t := Topic{
			Slug: r.Slug, Name: r.Name, Area: areaSlug[r.AreaID], Description: r.Description.String, Books: n[r.ID],
		}
		if r.ParentID.Valid {
			t.Parent = topicSlug[r.ParentID.UUID]
		}
		if area == "" || t.Area == area {
			out = append(out, t)
		}
	}
	return out, nil
}

// TopicTree returns the topics of an area (or all) as a forest.
func (s *Service) TopicTree(ctx context.Context, area string) ([]Topic, error) {
	flat, err := s.ListTopics(ctx, area)
	if err != nil {
		return nil, err
	}
	return topicForest(flat, ""), nil
}

func topicForest(flat []Topic, parent string) []Topic {
	var out []Topic
	for _, t := range flat {
		if t.Parent == parent {
			t.Children = topicForest(flat, t.Slug)
			out = append(out, t)
		}
	}
	return out
}

// TopicDescendants returns slug and the slugs of all topics below it.
func (s *Service) TopicDescendants(ctx context.Context, slug string) ([]string, error) {
	flat, err := s.ListTopics(ctx, "")
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(flat, func(t Topic) bool { return t.Slug == slug }) {
		return nil, fmt.Errorf("topic %q: %w", slug, ErrNotFound)
	}
	out := []string{slug}
	for i := 0; i < len(out); i++ {
		for _, t := range flat {
			if t.Parent == out[i] {
				out = append(out, t.Slug)
			}
		}
	}
	return out, nil
}

// AddTopic creates a topic. Slug defaults to Slugify(Name). A parent must
// belong to the same area.
func (s *Service) AddTopic(ctx context.Context, t Topic) (Topic, error) {
	t.Name = strings.TrimSpace(t.Name)
	if t.Slug == "" {
		t.Slug = Slugify(t.Name)
	}
	if t.Name == "" {
		return t, errors.New("topic name is required")
	}
	if !slugRE.MatchString(t.Slug) {
		return t, fmt.Errorf("invalid topic slug %q (lowercase words separated by dashes)", t.Slug)
	}
	err := s.st.InTx(ctx, func(tx store.Tx) error {
		if _, err := tx.GetTopicBySlug(ctx, t.Slug); err == nil {
			return fmt.Errorf("topic %q already exists", t.Slug)
		}
		areaID, parentID, err := resolveTopicPlace(ctx, tx.Queries, t.Area, t.Parent)
		if err != nil {
			return err
		}
		now := s.now()
		return tx.CreateTopic(ctx, db.CreateTopicParams{
			ID: dbtype.NewV7(), AreaID: areaID, ParentID: parentID, Slug: t.Slug, Name: t.Name,
			Description: ns(t.Description), CreatedAt: now, UpdatedAt: now,
		})
	})
	return t, err
}

func resolveTopicPlace(ctx context.Context, q *db.Queries, area, parent string) (dbtype.UUID, dbtype.NullUUID, error) {
	a, err := q.GetAreaBySlug(ctx, area)
	if err != nil {
		return dbtype.UUID{}, dbtype.NullUUID{}, notFound(err, fmt.Sprintf("area %q", area))
	}
	if parent == "" {
		return a.ID, dbtype.NullUUID{}, nil
	}
	p, err := q.GetTopicBySlug(ctx, parent)
	if err != nil {
		return dbtype.UUID{}, dbtype.NullUUID{}, notFound(err, fmt.Sprintf("parent topic %q", parent))
	}
	if p.AreaID != a.ID {
		return dbtype.UUID{}, dbtype.NullUUID{}, fmt.Errorf("parent topic %q belongs to another area", parent)
	}
	return a.ID, dbtype.Some(p.ID), nil
}

// TopicChange describes an update to a topic. Nil fields are left unchanged.
// Parent set to "" moves the topic to the top level of its area.
type TopicChange struct {
	Slug        *string `json:"slug,omitempty"`
	Name        *string `json:"name,omitempty"`
	Area        *string `json:"area,omitempty"`
	Parent      *string `json:"parent,omitempty"`
	Description *string `json:"description,omitempty"`
}

// UpdateTopic renames, re-describes or moves a topic.
func (s *Service) UpdateTopic(ctx context.Context, slug string, ch TopicChange) error {
	return s.st.InTx(ctx, func(tx store.Tx) error {
		cur, err := tx.GetTopicBySlug(ctx, slug)
		if err != nil {
			return notFound(err, fmt.Sprintf("topic %q", slug))
		}
		all, err := tx.ListTopics(ctx)
		if err != nil {
			return err
		}
		areas, err := tx.ListAreas(ctx)
		if err != nil {
			return err
		}
		curArea := ""
		for _, a := range areas {
			if a.ID == cur.AreaID {
				curArea = a.Slug
			}
		}
		curParent := ""
		for _, t := range all {
			if cur.ParentID.Valid && t.ID == cur.ParentID.UUID {
				curParent = t.Slug
			}
		}

		p := db.UpdateTopicParams{
			ID: cur.ID, AreaID: cur.AreaID, ParentID: cur.ParentID, Slug: cur.Slug, Name: cur.Name,
			Description: cur.Description, UpdatedAt: s.now(),
		}
		if ch.Slug != nil {
			if !slugRE.MatchString(*ch.Slug) {
				return fmt.Errorf("invalid topic slug %q", *ch.Slug)
			}
			p.Slug = *ch.Slug
		}
		if ch.Name != nil {
			p.Name = strings.TrimSpace(*ch.Name)
		}
		if ch.Description != nil {
			p.Description = ns(*ch.Description)
		}
		if ch.Area != nil || ch.Parent != nil {
			area, parent := curArea, curParent
			if ch.Area != nil {
				area = *ch.Area
				if ch.Parent == nil {
					parent = ""
				}
			}
			if ch.Parent != nil {
				parent = *ch.Parent
			}
			if area != curArea && slices.ContainsFunc(all, func(t db.Topic) bool { return t.ParentID.Valid && t.ParentID.UUID == cur.ID }) {
				return fmt.Errorf("topic %q has subtopics; move them first or merge", slug)
			}
			if parent == slug {
				return errors.New("a topic cannot be its own parent")
			}
			// Refuse cycles: the new parent must not be below this topic.
			for anc := parent; anc != ""; {
				if anc == slug {
					return fmt.Errorf("cannot move %q below its own descendant %q", slug, parent)
				}
				next := ""
				for _, t := range all {
					if t.Slug == anc && t.ParentID.Valid {
						for _, u := range all {
							if u.ID == t.ParentID.UUID {
								next = u.Slug
							}
						}
					}
				}
				anc = next
			}
			p.AreaID, p.ParentID, err = resolveTopicPlace(ctx, tx.Queries, area, parent)
			if err != nil {
				return err
			}
		}
		if err := tx.UpdateTopic(ctx, p); err != nil {
			return err
		}
		return reindexTopicBooks(ctx, tx, cur.ID)
	})
}

// MergeTopic retags every book of from with into, moves from's subtopics
// under into, and deletes from.
func (s *Service) MergeTopic(ctx context.Context, from, into string) error {
	if from == into {
		return errors.New("cannot merge a topic into itself")
	}
	return s.st.InTx(ctx, func(tx store.Tx) error {
		f, err := tx.GetTopicBySlug(ctx, from)
		if err != nil {
			return notFound(err, fmt.Sprintf("topic %q", from))
		}
		t, err := tx.GetTopicBySlug(ctx, into)
		if err != nil {
			return notFound(err, fmt.Sprintf("topic %q", into))
		}
		bookIDs, err := tx.ListBookIDsForTopic(ctx, f.ID)
		if err != nil {
			return err
		}
		for _, bid := range bookIDs {
			cur, err := tx.ListBookTopics(ctx, bid)
			if err != nil {
				return err
			}
			if err := tx.DeleteBookTopics(ctx, bid); err != nil {
				return err
			}
			var done []dbtype.UUID
			primarySet := false
			for _, bt := range cur {
				id := bt.TopicID
				if id == f.ID {
					id = t.ID
				}
				if slices.Contains(done, id) {
					continue
				}
				done = append(done, id)
				primary := bt.IsPrimary && !primarySet
				primarySet = primarySet || primary
				if err := tx.AddBookTopic(ctx, db.AddBookTopicParams{BookID: bid, TopicID: id, IsPrimary: primary}); err != nil {
					return err
				}
			}
		}
		if err := tx.ReparentTopics(ctx, db.ReparentTopicsParams{
			NewParentID: dbtype.Some(t.ID), UpdatedAt: s.now(), OldParentID: dbtype.Some(f.ID),
		}); err != nil {
			return err
		}
		if err := tx.DeleteTopic(ctx, f.ID); err != nil {
			return err
		}
		for _, bid := range bookIDs {
			if err := indexBook(ctx, tx, bid.UUID); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteTopic removes an unused topic (no books, no subtopics).
func (s *Service) DeleteTopic(ctx context.Context, slug string) error {
	return s.st.InTx(ctx, func(tx store.Tx) error {
		t, err := tx.GetTopicBySlug(ctx, slug)
		if err != nil {
			return notFound(err, fmt.Sprintf("topic %q", slug))
		}
		books, err := tx.ListBookIDsForTopic(ctx, t.ID)
		if err != nil {
			return err
		}
		if len(books) > 0 {
			return fmt.Errorf("topic %q is used by %d books; merge it instead", slug, len(books))
		}
		all, err := tx.ListTopics(ctx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(all, func(x db.Topic) bool { return x.ParentID.Valid && x.ParentID.UUID == t.ID }) {
			return fmt.Errorf("topic %q has subtopics", slug)
		}
		return tx.DeleteTopic(ctx, t.ID)
	})
}

func reindexTopicBooks(ctx context.Context, tx store.Tx, topicID dbtype.UUID) error {
	ids, err := tx.ListBookIDsForTopic(ctx, topicID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := indexBook(ctx, tx, id.UUID); err != nil {
			return err
		}
	}
	return nil
}

// --- relations -------------------------------------------------------------

// Relate adds (or updates the note of) a relation between two books.
func (s *Service) Relate(ctx context.Context, from uuid.UUID, kind RelationKind, to uuid.UUID, note string) error {
	if !slices.Contains(RelationKinds, kind) {
		return fmt.Errorf("invalid relation kind %q", kind)
	}
	if from == to {
		return errors.New("a book cannot relate to itself")
	}
	return s.st.InTx(ctx, func(tx store.Tx) error {
		for _, id := range []uuid.UUID{from, to} {
			if _, err := tx.GetBook(ctx, dbID(id)); err != nil {
				return notFound(err, "book "+id.String())
			}
		}
		return tx.AddRelation(ctx, db.AddRelationParams{
			FromBookID: dbID(from), ToBookID: dbID(to), Kind: string(kind), Note: ns(note), CreatedAt: s.now(),
		})
	})
}

// Unrelate removes a relation.
func (s *Service) Unrelate(ctx context.Context, from uuid.UUID, kind RelationKind, to uuid.UUID) error {
	n, err := s.st.DeleteRelation(ctx, db.DeleteRelationParams{FromBookID: dbID(from), ToBookID: dbID(to), Kind: string(kind)})
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("relation: %w", ErrNotFound)
	}
	return nil
}
