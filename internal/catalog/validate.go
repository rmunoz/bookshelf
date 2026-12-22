package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store/db"
	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

type validated struct {
	areaID   dbtype.UUID
	topicIDs []dbtype.UUID // parallel to Book.Topics
	warnings []string
}

// validate normalizes b in place and checks it against the database.
func (s *Service) validate(ctx context.Context, q *db.Queries, b *Book, create bool) (validated, error) {
	var v validated
	var problems []string
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	warn := func(format string, args ...any) { v.warnings = append(v.warnings, fmt.Sprintf(format, args...)) }

	b.Title = strings.TrimSpace(b.Title)
	if b.Title == "" {
		bad("title is required")
	}
	b.Language = strings.TrimSpace(b.Language)
	if b.Language == "" {
		b.Language = "en"
	}

	// Book row existence.
	_, err := q.GetBook(ctx, dbID(b.ID))
	switch {
	case err == nil && create:
		bad("a book with id %s already exists", b.ID)
	case errors.Is(err, sql.ErrNoRows) && !create:
		return v, fmt.Errorf("book %s: %w", b.ID, ErrNotFound)
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return v, err
	}

	// Authors.
	var authors []Contributor
	for _, a := range b.Authors {
		a.Name = strings.Join(strings.Fields(a.Name), " ")
		if a.Name == "" {
			continue
		}
		if a.Role == "" {
			a.Role = "author"
		}
		if !slices.Contains([]string{"author", "editor", "translator"}, a.Role) {
			bad("author %q: invalid role %q (author, editor, translator)", a.Name, a.Role)
		}
		if slices.ContainsFunc(authors, func(x Contributor) bool { return x.Name == a.Name && x.Role == a.Role }) {
			continue
		}
		authors = append(authors, a)
	}
	b.Authors = authors
	if len(b.Authors) == 0 {
		warn("book has no authors")
	}

	// Area.
	b.Area = strings.TrimSpace(b.Area)
	if b.Area == "" {
		bad("area is required")
	} else if a, err := q.GetAreaBySlug(ctx, b.Area); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return v, err
		}
		bad("unknown area %q (see `bookshelf areas`)", b.Area)
	} else {
		v.areaID = a.ID
	}

	// Topics.
	var topics []string
	for _, slug := range b.Topics {
		slug = strings.TrimSpace(slug)
		if slug == "" || slices.Contains(topics, slug) {
			continue
		}
		t, err := q.GetTopicBySlug(ctx, slug)
		if err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				return v, err
			}
			bad("unknown topic %q (create it first with `bookshelf topics add` or the manage_topics tool)", slug)
			continue
		}
		topics = append(topics, slug)
		v.topicIDs = append(v.topicIDs, t.ID)
	}
	b.Topics = topics
	b.PrimaryTopic = strings.TrimSpace(b.PrimaryTopic)
	switch {
	case b.PrimaryTopic == "" && len(b.Topics) > 0:
		b.PrimaryTopic = b.Topics[0]
	case b.PrimaryTopic != "" && !slices.Contains(b.Topics, b.PrimaryTopic):
		bad("primary_topic %q must be one of topics", b.PrimaryTopic)
	}
	if len(b.Topics) == 0 {
		warn("book has no topics")
	}

	// Level.
	if b.Level != "" && !slices.Contains(Levels, b.Level) {
		bad("invalid level %q (introductory, intermediate, advanced, reference)", b.Level)
	}

	// ISBNs.
	if b.ISBN10 != "" {
		n := NormalizeISBN(b.ISBN10)
		if !ValidISBN10(n) {
			bad("invalid isbn10 %q", b.ISBN10)
		} else {
			b.ISBN10 = n
			if b.ISBN13 == "" {
				b.ISBN13 = ISBN10To13(n)
			} else if ISBN10To13(n) != NormalizeISBN(b.ISBN13) {
				bad("isbn10 %s and isbn13 %s do not match", b.ISBN10, b.ISBN13)
			}
		}
	}
	if b.ISBN13 != "" {
		n := NormalizeISBN(b.ISBN13)
		if !ValidISBN13(n) {
			bad("invalid isbn13 %q", b.ISBN13)
		} else {
			b.ISBN13 = n
			for _, isbn := range []string{b.ISBN13, b.ISBN10} {
				if isbn == "" {
					continue
				}
				other, err := q.GetBookByISBN(ctx, ns(isbn))
				if err == nil && other.ID.UUID != b.ID {
					bad("ISBN %s already belongs to %q (%s)", isbn, other.Title, other.ID)
				} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return v, err
				}
			}
		}
	}

	// Possible duplicates by title.
	if create && b.Title != "" {
		same, err := q.FindBooksByTitle(ctx, b.Title)
		if err != nil {
			return v, err
		}
		for _, o := range same {
			warn("a book with the same title already exists: %q %s (%s)", o.Title, o.Edition.String, o.ID)
		}
	}

	// Series.
	if b.Series != nil {
		b.Series.Name = strings.TrimSpace(b.Series.Name)
		if b.Series.Name == "" {
			b.Series = nil
		}
	}

	// Copies.
	for i := range b.Copies {
		c := &b.Copies[i]
		if !slices.Contains(Formats, c.Format) {
			bad("copy %d: invalid format %q (physical, pdf, epub, other)", i+1, c.Format)
		}
		if c.Format != FormatPhysical && c.FilePath == "" && c.URL == "" {
			warn("%s copy has neither file_path nor url", c.Format)
		}
	}
	if w := b.Wish; w != nil {
		w.Priority = strings.ToLower(strings.TrimSpace(w.Priority))
		if w.Priority == "" {
			w.Priority = "medium"
		}
		if !slices.Contains(Priorities, w.Priority) {
			bad("wish: invalid priority %q (high, medium, low)", w.Priority)
		}
		if w.AddedOn == "" {
			w.AddedOn = s.now().Format(time.DateOnly)
		}
		if !dateRE.MatchString(w.AddedOn) {
			bad("wish: added_on %q: want YYYY-MM-DD or YYYY-MM", w.AddedOn)
		}
		if len(b.Copies) > 0 {
			b.Wish = nil
			warn("the book has a copy: removed from the wish list")
		}
	} else if len(b.Copies) == 0 {
		warn("book has no copies (physical or digital)")
	}

	// TOC.
	seen := map[uuid.UUID]bool{}
	var checkTOC func(entries []TOCEntry, depth int, path string)
	checkTOC = func(entries []TOCEntry, depth int, path string) {
		for i := range entries {
			e := &entries[i]
			e.Title = strings.TrimSpace(e.Title)
			e.Label = strings.TrimSpace(e.Label)
			where := fmt.Sprintf("%s%d", path, i+1)
			if e.Title == "" {
				bad("toc entry %s: title is required", where)
			}
			if e.Kind == "" {
				e.Kind = "section"
				if depth == 0 {
					e.Kind = "chapter"
				}
			}
			if !slices.Contains(TOCKinds, e.Kind) {
				bad("toc entry %s (%q): invalid kind %q", where, e.Title, e.Kind)
			}
			if e.ID != uuid.Nil() {
				if seen[e.ID] {
					bad("toc entry %s: duplicate id %s", where, e.ID)
				}
				seen[e.ID] = true
			}
			checkTOC(e.Children, depth+1, where+".")
		}
	}
	checkTOC(b.TOC, 0, "")

	// Relations.
	var rels []Relation
	for _, r := range b.Relations {
		if !slices.Contains(RelationKinds, r.Kind) {
			bad("relation: invalid kind %q", r.Kind)
			continue
		}
		if r.BookID == b.ID {
			bad("relation: a book cannot relate to itself")
			continue
		}
		if _, err := q.GetBook(ctx, dbID(r.BookID)); err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				return v, err
			}
			bad("relation %s: unknown book %s", r.Kind, r.BookID)
			continue
		}
		if slices.ContainsFunc(rels, func(x Relation) bool { return x.Kind == r.Kind && x.BookID == r.BookID }) {
			continue
		}
		rels = append(rels, r)
	}
	b.Relations = rels

	// Review notes.
	var notes []string
	for _, n := range b.ReviewNotes {
		if n = strings.TrimSpace(strings.ReplaceAll(n, "\n", " ")); n != "" {
			notes = append(notes, n)
		}
	}
	b.ReviewNotes = notes

	if len(problems) > 0 {
		return v, &ValidationError{Problems: problems}
	}
	return v, nil
}
