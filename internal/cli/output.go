package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"charm.land/lipgloss/v2/tree"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

var (
	accent    = lipgloss.Color("#7D56F4")
	subtle    = lipgloss.Color("#888888")
	warnColor = lipgloss.Color("#E5A50A")

	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(accent).Padding(0, 1)
	cellStyle   = lipgloss.NewStyle().Padding(0, 1)
	dimStyle    = lipgloss.NewStyle().Foreground(subtle)
	warnStyle   = lipgloss.NewStyle().Foreground(warnColor)
	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#2EB67D")).Bold(true)
)

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// printMarkdown renders Markdown with glamour on a terminal, raw otherwise.
func printMarkdown(w io.Writer, md string) error {
	if !isTerminal(w) {
		_, err := io.WriteString(w, md)
		return err
	}
	style := "light"
	if lipgloss.HasDarkBackground(os.Stdin, os.Stdout) {
		style = "dark"
	}
	r, err := glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(100))
	if err != nil {
		return err
	}
	out, err := r.Render(md)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, out)
	return err
}

func newTable(headers ...string) *table.Table {
	return table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(dimStyle).
		Headers(headers...).
		StyleFunc(func(row, _ int) lipgloss.Style {
			if row == table.HeaderRow {
				return headerStyle
			}
			return cellStyle
		})
}

func printBooks(w io.Writer, books []catalog.BookSummary) {
	if len(books) == 0 {
		lipgloss.Fprintln(w, dimStyle.Render("No books."))
		return
	}
	t := newTable("ID", "Title", "Authors", "Year", "Area", "Level", "Copies", "TOC")
	for _, b := range books {
		title := truncate(b.Title, 50)
		if b.NeedsReview {
			title += warnStyle.Render(" ⚑")
		}
		year := ""
		if b.PublishedYear != 0 {
			year = fmt.Sprint(b.PublishedYear)
		}
		var formats []string
		for _, f := range b.Formats {
			formats = append(formats, string(f))
		}
		toc := ""
		if b.TOCEntries > 0 {
			toc = fmt.Sprint(b.TOCEntries)
		}
		t.Row(catalog.ShortID(b.ID), title, truncate(strings.Join(b.Authors, ", "), 30), year, b.Area, string(b.Level), strings.Join(formats, ","), toc)
	}
	lipgloss.Fprintln(w, t)
	lipgloss.Fprintln(w, dimStyle.Render(plural(len(books), "book")))
}

func printTopicTree(w io.Writer, areas []catalog.Area, topics []catalog.Topic) {
	byArea := map[string][]catalog.Topic{}
	for _, t := range topics {
		byArea[t.Area] = append(byArea[t.Area], t)
	}
	for _, a := range areas {
		root := tree.Root(headerStyle.Render(a.Name) + dimStyle.Render(fmt.Sprintf(" %s · %d books", a.Slug, a.Books))).
			Enumerator(tree.RoundedEnumerator).
			EnumeratorStyle(dimStyle)
		addTopicChildren(root, byArea[a.Slug])
		lipgloss.Fprintln(w, root)
		lipgloss.Fprintln(w)
	}
}

func addTopicChildren(t *tree.Tree, topics []catalog.Topic) {
	for _, tp := range topics {
		label := tp.Name + dimStyle.Render(fmt.Sprintf(" %s (%d)", tp.Slug, tp.Books))
		if len(tp.Children) == 0 {
			t.Child(label)
			continue
		}
		sub := tree.Root(label).Enumerator(tree.RoundedEnumerator).EnumeratorStyle(dimStyle)
		addTopicChildren(sub, tp.Children)
		t.Child(sub)
	}
}

func printWarnings(w io.Writer, warnings []string) {
	for _, s := range warnings {
		lipgloss.Fprintln(w, warnStyle.Render("warning: ")+s)
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
