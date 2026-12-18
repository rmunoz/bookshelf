package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"charm.land/huh/v2"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

// bookForm asks for the fields of a new book, pre-filled from draft.
// It returns ok=false if the user cancels.
func bookForm(ctx context.Context, svc *catalog.Service, draft catalog.Book, subjects []string) (catalog.Book, bool, error) {
	areas, err := svc.ListAreas(ctx)
	if err != nil {
		return draft, false, err
	}
	topics, err := svc.ListTopics(ctx, "")
	if err != nil {
		return draft, false, err
	}

	b := draft
	var authors []string
	for _, a := range b.Authors {
		authors = append(authors, a.Name)
	}
	authorsText := strings.Join(authors, ", ")
	year := ""
	if b.PublishedYear != 0 {
		year = strconv.Itoa(b.PublishedYear)
	}
	isbn := b.ISBN13
	level := string(b.Level)
	formats := []catalog.Format{catalog.FormatPhysical}
	pdfPath := ""

	areaOpts := make([]huh.Option[string], len(areas))
	for i, a := range areas {
		areaOpts[i] = huh.NewOption(a.Name, a.Slug)
	}
	levelOpts := []huh.Option[string]{huh.NewOption("(not set)", "")}
	for _, l := range catalog.Levels {
		levelOpts = append(levelOpts, huh.NewOption(string(l), string(l)))
	}
	formatOpts := []huh.Option[catalog.Format]{
		huh.NewOption("Physical", catalog.FormatPhysical),
		huh.NewOption("PDF", catalog.FormatPDF),
		huh.NewOption("EPUB", catalog.FormatEPUB),
	}

	hint := ""
	if len(subjects) > 0 {
		hint = "Subjects from the source: " + truncate(strings.Join(subjects, "; "), 300)
	}

	required := func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New("required")
		}
		return nil
	}

	details := huh.NewGroup(
		huh.NewInput().Title("Title").Value(&b.Title).Validate(required),
		huh.NewInput().Title("Subtitle").Value(&b.Subtitle),
		huh.NewInput().Title("Authors").Description("Comma-separated").Value(&authorsText),
		huh.NewInput().Title("Publisher").Value(&b.Publisher),
		huh.NewInput().Title("Year").Value(&year).Validate(func(s string) error {
			if s == "" {
				return nil
			}
			_, err := strconv.Atoi(s)
			return err
		}),
		huh.NewInput().Title("Edition").Placeholder("e.g. 3rd").Value(&b.Edition),
		huh.NewInput().Title("ISBN").Value(&isbn).Validate(func(s string) error {
			if s == "" {
				return nil
			}
			_, _, err := catalog.ParseISBN(s)
			return err
		}),
	).Title("Book")

	classification := huh.NewGroup(
		huh.NewSelect[string]().Title("Area").Options(areaOpts...).Value(&b.Area),
		huh.NewMultiSelect[string]().
			Title("Topics").
			Description(hint).
			OptionsFunc(func() []huh.Option[string] {
				var opts []huh.Option[string]
				for _, t := range topics {
					if t.Area == b.Area {
						opts = append(opts, huh.NewOption(t.Name, t.Slug))
					}
				}
				return opts
			}, &b.Area).
			Filterable(true).
			Value(&b.Topics),
		huh.NewSelect[string]().Title("Level").Options(levelOpts...).Value(&level),
	).Title("Classification")

	copies := huh.NewGroup(
		huh.NewMultiSelect[catalog.Format]().Title("Copies you own").Options(formatOpts...).Value(&formats),
		huh.NewInput().Title("PDF/EPUB path").Description("Optional").Value(&pdfPath),
		huh.NewText().Title("Description").Description("A short summary in your own words (optional)").Value(&b.Description),
	).Title("Copies")

	if err := huh.NewForm(details, classification, copies).RunWithContext(ctx); err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return b, false, nil
		}
		return b, false, err
	}

	b.Authors = nil
	for _, name := range strings.Split(authorsText, ",") {
		if name = strings.TrimSpace(name); name != "" {
			b.Authors = append(b.Authors, catalog.Contributor{Name: name})
		}
	}
	b.PublishedYear, _ = strconv.Atoi(year)
	b.ISBN13, b.ISBN10 = "", ""
	if isbn != "" {
		b.ISBN13, b.ISBN10, _ = catalog.ParseISBN(isbn)
	}
	b.Level = catalog.Level(level)
	b.Copies = nil
	for _, f := range formats {
		c := catalog.Copy{Format: f}
		if f != catalog.FormatPhysical && !slices.ContainsFunc(b.Copies, func(c catalog.Copy) bool { return c.FilePath != "" }) {
			c.FilePath = strings.TrimSpace(pdfPath)
		}
		b.Copies = append(b.Copies, c)
	}
	if len(topics) == 0 {
		fmt.Println("Tip: create topics with `bookshelf topics add` (or let Claude do it) to classify books.")
	}
	return b, true, nil
}
