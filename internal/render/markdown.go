// Package render turns catalog data into Markdown for terminals and other
// human-facing outputs.
package render

import (
	"fmt"
	"strings"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

// BookOptions controls BookMarkdown.
type BookOptions struct {
	TOC      bool
	TOCDepth int // 0 for all levels
}

// BookMarkdown renders a book document as Markdown.
func BookMarkdown(b catalog.Book, o BookOptions) string {
	var sb strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&sb, format, args...) }

	w("# %s\n\n", b.Title)
	if b.Subtitle != "" {
		w("*%s*\n\n", b.Subtitle)
	}
	if len(b.Authors) > 0 {
		var names []string
		for _, a := range b.Authors {
			if a.Role != "" && a.Role != "author" {
				names = append(names, fmt.Sprintf("%s (%s)", a.Name, a.Role))
			} else {
				names = append(names, a.Name)
			}
		}
		w("**%s**\n\n", strings.Join(names, ", "))
	}

	field := func(name, value string) {
		if value != "" {
			w("- **%s:** %s\n", name, value)
		}
	}
	field("ID", fmt.Sprintf("`%s`", b.ID))
	field("Area", b.Area)
	if len(b.Topics) > 0 {
		var ts []string
		for _, t := range b.Topics {
			if t == b.PrimaryTopic {
				t += " ★"
			}
			ts = append(ts, t)
		}
		field("Topics", strings.Join(ts, ", "))
	}
	field("Level", string(b.Level))
	field("Edition", b.Edition)
	pub := b.Publisher
	if b.PublishedYear != 0 {
		pub = strings.TrimSpace(fmt.Sprintf("%s %d", pub, b.PublishedYear))
	}
	field("Published", pub)
	field("ISBN", b.ISBN13)
	if b.PageCount > 0 {
		field("Pages", fmt.Sprint(b.PageCount))
	}
	if b.Language != "" && b.Language != "en" {
		field("Language", b.Language)
	}
	if b.Series != nil {
		s := b.Series.Name
		if b.Series.Position != 0 {
			s += fmt.Sprintf(" #%g", b.Series.Position)
		}
		field("Series", s)
	}
	var copies []string
	for _, c := range b.Copies {
		s := string(c.Format)
		if c.FilePath != "" {
			s += " `" + c.FilePath + "`"
		} else if c.URL != "" {
			s += " " + c.URL
		}
		copies = append(copies, s)
	}
	field("Copies", strings.Join(copies, "; "))
	field("Source", b.SourceURL)
	w("\n")

	if b.Description != "" {
		w("%s\n\n", b.Description)
	}
	if b.Prerequisites != "" {
		w("**Prerequisites:** %s\n\n", b.Prerequisites)
	}
	if b.NeedsReview {
		w("> **Needs review**")
		for _, n := range b.ReviewNotes {
			w("\n> - %s", n)
		}
		w("\n\n")
	}

	if len(b.Relations)+len(b.IncomingRelations) > 0 {
		w("## Related books\n\n")
		for _, r := range b.Relations {
			w("- %s → *%s*%s\n", relationVerb(r.Kind, true), r.Title, note(r.Note))
		}
		for _, r := range b.IncomingRelations {
			w("- %s ← *%s*%s\n", relationVerb(r.Kind, false), r.Title, note(r.Note))
		}
		w("\n")
	}

	if o.TOC && len(b.TOC) > 0 {
		w("## Contents\n\n")
		var walk func([]catalog.TOCEntry, int)
		walk = func(es []catalog.TOCEntry, depth int) {
			if o.TOCDepth > 0 && depth >= o.TOCDepth {
				return
			}
			for _, e := range es {
				w("%s- %s\n", strings.Repeat("  ", depth), TOCLine(e))
				walk(e.Children, depth+1)
			}
		}
		walk(b.TOC, 0)
	}
	return sb.String()
}

// TOCLine formats one TOC entry: "3.2 Title (p. 45)".
func TOCLine(e catalog.TOCEntry) string {
	s := e.Title
	if e.Label != "" {
		s = e.Label + " " + s
	}
	if e.Kind == "part" {
		s = "**" + s + "**"
	}
	if e.PageStart > 0 {
		s += fmt.Sprintf(" (p. %d)", e.PageStart)
	}
	return s
}

func note(n string) string {
	if n == "" {
		return ""
	}
	return " — " + n
}

// relationVerb describes a relation from the point of view of the shown book.
func relationVerb(k catalog.RelationKind, outgoing bool) string {
	switch k {
	case catalog.RelPrerequisite:
		if outgoing {
			return "prerequisite for"
		}
		return "requires"
	case catalog.RelFollowUp:
		if outgoing {
			return "continued by"
		}
		return "continues"
	case catalog.RelNewEdition:
		if outgoing {
			return "newer edition"
		}
		return "older edition"
	case catalog.RelCompanion:
		return "companion"
	case catalog.RelAlternative:
		return "alternative"
	}
	return string(k)
}
