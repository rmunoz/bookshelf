package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/lookup"
	"github.com/rmunoz/bookshelf/internal/render"
)

func newAddCmd(a *app) *cobra.Command {
	var jsonPath, isbn string
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add a book (interactive form, from an ISBN, or from a JSON document)",
		Example: `  bookshelf add
  bookshelf add --isbn 978-3-031-41025-3
  bookshelf add --json book.json
  cat books.json | bookshelf add --json -`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			if jsonPath != "" {
				return addFromJSON(cmd, a, svc, jsonPath)
			}

			var draft catalog.Book
			var subjects []string
			if isbn != "" {
				res, err := lookup.New().ISBN(ctx, isbn)
				switch {
				case errors.Is(err, lookup.ErrNotFound):
					lipgloss.Fprintln(cmd.ErrOrStderr(), warnStyle.Render("No metadata found for this ISBN; starting from scratch."))
					draft.ISBN13 = isbn
				case err != nil:
					return err
				default:
					draft, subjects = res.Book, res.Subjects
				}
			}
			b, ok, err := bookForm(ctx, svc, draft, subjects)
			if err != nil || !ok {
				return err
			}
			res, err := svc.AddBook(ctx, b)
			if err != nil {
				return err
			}
			printWarnings(cmd.ErrOrStderr(), res.Warnings)
			lipgloss.Fprintln(cmd.OutOrStdout(), okStyle.Render("Added ")+b.Title+dimStyle.Render(" "+res.ID.String()))
			lipgloss.Fprintln(cmd.OutOrStdout(), dimStyle.Render("Add its table of contents with Claude, or with `bookshelf edit "+catalog.ShortID(res.ID)+"`."))
			return nil
		},
	}
	cmd.Flags().StringVar(&jsonPath, "json", "", "read a book document (or an array of them) from a file, or - for stdin")
	cmd.Flags().StringVar(&isbn, "isbn", "", "pre-fill the form from Open Library / Google Books")
	cmd.MarkFlagsMutuallyExclusive("json", "isbn")
	return cmd
}

func addFromJSON(cmd *cobra.Command, a *app, svc *catalog.Service, path string) error {
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(cmd.InOrStdin())
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return err
	}
	var docs []json.RawMessage
	if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 && trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &docs); err != nil {
			return fmt.Errorf("decode documents: %w", err)
		}
	} else {
		docs = []json.RawMessage{data}
	}

	var results []catalog.SaveResult
	for i, raw := range docs {
		b, err := catalog.DecodeBook(raw)
		if err != nil {
			return fmt.Errorf("document %d: %w", i+1, err)
		}
		res, err := svc.AddBook(cmd.Context(), b)
		if err != nil {
			return fmt.Errorf("document %d (%q): %w", i+1, b.Title, err)
		}
		results = append(results, res)
		if !a.asJSON {
			printWarnings(cmd.ErrOrStderr(), res.Warnings)
			lipgloss.Fprintln(cmd.OutOrStdout(), okStyle.Render("Added ")+b.Title+dimStyle.Render(" "+res.ID.String()))
		}
	}
	if a.asJSON {
		return printJSON(cmd.OutOrStdout(), results)
	}
	return nil
}

func newListCmd(a *app) *cobra.Command {
	var f catalog.Filter
	var level, format string
	var limit int
	cmd := &cobra.Command{
		Use:     "list [text]",
		Aliases: []string{"ls"},
		Short:   "List books, optionally filtered",
		Example: `  bookshelf list --area mathematics --level introductory
  bookshelf list --topic analysis --format pdf
  bookshelf list --sort added --limit 10
  bookshelf list axler`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			if len(args) == 1 {
				f.Text = args[0]
			}
			f.Level, f.Format = catalog.Level(level), catalog.Format(format)
			books, err := svc.ListBooks(cmd.Context(), f)
			if err != nil {
				return err
			}
			if limit > 0 {
				books = books[:min(limit, len(books))]
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), books)
			}
			printBooks(cmd.OutOrStdout(), books)
			return nil
		},
	}
	filterFlags(cmd, &f, &level, &format)
	cmd.Flags().BoolVar(&f.NeedsReview, "needs-review", false, "only books flagged for review")
	cmd.Flags().StringVar(&f.Sort, "sort", "", "added: newest first (default: by title)")
	cmd.Flags().IntVarP(&limit, "limit", "n", 0, "show at most this many books")
	cmd.Flags().Var((*readingFlag)(&f.Reading), "reading", "latest reading status ("+statusNames()+", or none)")
	jsonFlag(a, cmd)
	return cmd
}

// readingFlag is a reading-status flag value.
type readingFlag catalog.ReadingStatus

func (r *readingFlag) String() string { return string(*r) }
func (r *readingFlag) Type() string   { return "status" }
func (r *readingFlag) Set(v string) error {
	*r = readingFlag(v)
	return nil
}

func filterFlags(cmd *cobra.Command, f *catalog.Filter, level, format *string) {
	cmd.Flags().StringVar(&f.Area, "area", "", "area slug")
	cmd.Flags().StringVar(&f.Topic, "topic", "", "topic slug (includes subtopics)")
	cmd.Flags().StringVar(level, "level", "", "introductory, intermediate, advanced or reference")
	cmd.Flags().StringVar(format, "format", "", "physical, pdf, epub or other")
}

func newShowCmd(a *app) *cobra.Command {
	var toc bool
	var depth int
	cmd := &cobra.Command{
		Use:   "show <book>",
		Short: "Show a book (by ID, short ID or ISBN)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			b, err := svc.FindBook(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if a.asJSON {
				if !toc {
					b.TOC = nil
				}
				return printJSON(cmd.OutOrStdout(), b)
			}
			return printMarkdown(cmd.OutOrStdout(), render.BookMarkdown(b, render.BookOptions{TOC: toc, TOCDepth: depth}))
		},
	}
	cmd.Flags().BoolVarP(&toc, "toc", "t", false, "include the table of contents")
	cmd.Flags().IntVar(&depth, "depth", 0, "TOC levels to show (0 = all)")
	jsonFlag(a, cmd)
	return cmd
}

func newSearchCmd(a *app) *cobra.Command {
	var o catalog.SearchOptions
	var level, format, book string
	var pages bool
	cmd := &cobra.Command{
		Use:   "search <query>",
		Short: "Search titles, authors, topics and tables of contents (by words and meaning)",
		Long: `Search matches book metadata and every entry of every table of contents.

Plain words must all match (falling back to any of them). FTS5 syntax is also
accepted: "exact phrase", OR, NOT, prefix*, NEAR(a b).

Once the library is embedded (bookshelf embed, with Ollama running), search
also matches by meaning and fuses both rankings: --mode text or --mode
meaning restricts it to one of them.

With --pages it searches instead the text of your indexed PDFs (bookshelf
index-pages) and lists the pages that match, with their printed page and
section; --book limits it to one book.`,
		Example: `  bookshelf search hilbert space
  bookshelf search --pages "zero-knowledge proof"
  bookshelf search '"spectral theorem" OR "self-adjoint operator"' --area mathematics`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			o.Query = strings.Join(args, " ")
			o.Filter.Level, o.Filter.Format = catalog.Level(level), catalog.Format(format)
			if pages {
				res, err := svc.SearchPages(cmd.Context(), catalog.PageSearchOptions{
					Query: o.Query, Filter: o.Filter, Book: book, Limit: o.Limit, PagesPerBook: o.EntriesPerBook,
				})
				if err != nil {
					return err
				}
				if a.asJSON {
					return printJSON(cmd.OutOrStdout(), res)
				}
				printPageSearch(cmd.OutOrStdout(), res)
				return nil
			}
			resp, err := svc.SearchDetailed(cmd.Context(), o)
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), resp.Results)
			}
			printSearch(cmd.OutOrStdout(), resp.Results)
			if resp.Semantic == "empty" && o.Mode == "meaning" {
				lipgloss.Fprintln(cmd.ErrOrStderr(), warnStyle.Render("Nothing is embedded yet: run bookshelf embed (needs Ollama) to search by meaning."))
			}
			if resp.Semantic == "unavailable" && o.Mode != "text" {
				lipgloss.Fprintln(cmd.ErrOrStderr(), warnStyle.Render("Semantic search unavailable ("+resp.SemanticError+"): showing full-text results only."))
			}
			return nil
		},
	}
	filterFlags(cmd, &o.Filter, &level, &format)
	cmd.Flags().IntVarP(&o.Limit, "limit", "n", 10, "maximum number of books")
	cmd.Flags().IntVar(&o.EntriesPerBook, "entries", 5, "maximum TOC entries per book")
	cmd.Flags().StringVar(&o.Mode, "mode", "", "text or meaning (default: both when the library is embedded)")
	cmd.Flags().BoolVar(&pages, "pages", false, "search the text of indexed PDF pages instead of the catalog")
	cmd.Flags().StringVar(&book, "book", "", "with --pages: only this book (id, short id or ISBN)")
	jsonFlag(a, cmd)
	return cmd
}

func printSearch(w io.Writer, res []catalog.SearchResult) {
	if len(res) == 0 {
		lipgloss.Fprintln(w, dimStyle.Render("No matches."))
		return
	}
	titleStyle := lipgloss.NewStyle().Bold(true)
	for _, r := range res {
		b := r.Book
		meta := []string{catalog.ShortID(b.ID)}
		if len(b.Authors) > 0 {
			meta = append(meta, strings.Join(b.Authors, ", "))
		}
		if b.PublishedYear != 0 {
			meta = append(meta, fmt.Sprint(b.PublishedYear))
		}
		if b.Level != "" {
			meta = append(meta, string(b.Level))
		}
		if r.Match == "meaning" {
			meta = append(meta, "by meaning")
		}
		lipgloss.Fprintln(w, titleStyle.Render(b.Title)+"  "+dimStyle.Render(strings.Join(meta, " · ")))
		if r.BookMatch && r.Snippet != "" && len(r.Entries) == 0 {
			lipgloss.Fprintln(w, "  "+dimStyle.Render(r.Snippet))
		}
		for _, e := range r.Entries {
			line := render.TOCLine(catalog.TOCEntry{Label: e.Label, Title: e.Title, PageStart: e.PageStart})
			if len(e.Path) > 0 {
				line += dimStyle.Render("  in " + strings.Join(e.Path, " › "))
			}
			lipgloss.Fprintln(w, "  • "+line)
		}
		if r.More > 0 {
			lipgloss.Fprintln(w, dimStyle.Render(fmt.Sprintf("  … %d more", r.More)))
		}
		for _, n := range r.Notes {
			where := "your note"
			if n.EntryTitle != "" {
				where += " on " + strings.TrimSpace(n.EntryLabel+" "+n.EntryTitle)
			}
			if n.Lang != "en" {
				where += " · " + n.Lang
			}
			lipgloss.Fprintln(w, "  ✎ "+dimStyle.Render(where+": ")+n.Snippet)
		}
		if r.MoreNotes > 0 {
			lipgloss.Fprintln(w, dimStyle.Render(fmt.Sprintf("  … %d more notes", r.MoreNotes)))
		}
		lipgloss.Fprintln(w)
	}
}

func newEditCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "edit <book>",
		Short: "Edit a book document in $EDITOR",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			b, err := svc.FindBook(ctx, args[0])
			if err != nil {
				return err
			}
			doc := editable(b)
			data, err := json.MarshalIndent(doc, "", "  ")
			if err != nil {
				return err
			}

			f, err := os.CreateTemp("", "bookshelf-*.json")
			if err != nil {
				return err
			}
			defer os.Remove(f.Name())
			if _, err := f.Write(append(data, '\n')); err != nil {
				return err
			}
			f.Close()

			for {
				if err := runEditor(f.Name()); err != nil {
					return err
				}
				edited, err := os.ReadFile(f.Name())
				if err != nil {
					return err
				}
				if bytes.Equal(bytes.TrimSpace(edited), bytes.TrimSpace(data)) {
					lipgloss.Fprintln(cmd.OutOrStdout(), dimStyle.Render("No changes."))
					return nil
				}
				nb, err := catalog.DecodeBook(edited)
				if err == nil {
					nb.ID = b.ID
					var res catalog.SaveResult
					if res, err = svc.UpdateBook(ctx, nb); err == nil {
						printWarnings(cmd.ErrOrStderr(), res.Warnings)
						lipgloss.Fprintln(cmd.OutOrStdout(), okStyle.Render("Saved ")+nb.Title)
						return nil
					}
				}
				lipgloss.Fprintln(cmd.ErrOrStderr(), warnStyle.Render(err.Error()))
				again := true
				if err := huh.NewConfirm().Title("Open the editor again?").Value(&again).Run(); err != nil || !again {
					return errors.New("edit discarded")
				}
			}
		},
	}
}

// editable strips read-only fields from a document before editing.
func editable(b catalog.Book) catalog.Book {
	b.IncomingRelations = nil
	b.CreatedAt, b.UpdatedAt = time.Time{}, time.Time{}
	for i := range b.Relations {
		b.Relations[i].Title = ""
	}
	return b
}

func runEditor(path string) error {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	parts := strings.Fields(editor)
	c := exec.Command(parts[0], append(parts[1:], path)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("run editor %s: %w", filepath.Base(parts[0]), err)
	}
	return nil
}

func newRmCmd(a *app) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <book>",
		Short: "Delete a book",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			b, err := svc.FindBook(ctx, args[0])
			if err != nil {
				return err
			}
			if !yes {
				ok := false
				if err := huh.NewConfirm().Title(fmt.Sprintf("Delete %q?", b.Title)).Description("Its TOC, copies and relations are deleted too.").Value(&ok).Run(); err != nil {
					return err
				}
				if !ok {
					return nil
				}
			}
			if err := svc.DeleteBook(ctx, b.ID); err != nil {
				return err
			}
			lipgloss.Fprintln(cmd.OutOrStdout(), okStyle.Render("Deleted ")+b.Title)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	return cmd
}

func newRelateCmd(a *app) *cobra.Command {
	var note, fromEntry, toEntry string
	var remove bool
	kinds := make([]string, len(catalog.RelationKinds))
	for i, k := range catalog.RelationKinds {
		kinds[i] = string(k)
	}
	cmd := &cobra.Command{
		Use:   "relate <from> <kind> <to>",
		Short: "Relate two books: " + strings.Join(kinds, ", "),
		Long: `Relate two books. Kinds read from left to right:

  prerequisite   <from> should be read before <to>
  follow_up      <to> continues where <from> ends
  companion      read side by side (exercises, solutions…)
  alternative    similar ground at a similar level
  new_edition    <to> is a newer edition of <from>

With --from-entry or --to-entry (a chapter label, title or id) it links those
chapters instead: --note says how they connect, and --remove drops the link.`,
		Example: "  bookshelf relate 9783031410253 prerequisite 1b4f2c9e",
		Args:    cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			from, err := svc.FindBook(ctx, args[0])
			if err != nil {
				return err
			}
			to, err := svc.FindBook(ctx, args[2])
			if err != nil {
				return err
			}
			kind := catalog.RelationKind(args[1])
			chapters := fromEntry != "" || toEntry != ""
			switch {
			case chapters && remove:
				err = svc.UnlinkChapters(ctx, from.ID, kind, to.ID, fromEntry, toEntry)
			case chapters:
				err = svc.LinkChapters(ctx, from.ID, kind, to.ID, fromEntry, toEntry, note)
			case remove:
				err = svc.Unrelate(ctx, from.ID, kind, to.ID)
			default:
				err = svc.Relate(ctx, from.ID, kind, to.ID, note)
			}
			if err != nil {
				return err
			}
			verb := "Related"
			if remove {
				verb = "Unrelated"
			}
			lipgloss.Fprintf(cmd.OutOrStdout(), "%s %s %s %s\n", okStyle.Render(verb), from.Title, dimStyle.Render(string(kind)), to.Title)
			return nil
		},
	}
	cmd.Flags().StringVar(&note, "note", "", "why they are related")
	cmd.Flags().BoolVar(&remove, "remove", false, "remove the relation")
	cmd.Flags().StringVar(&fromEntry, "from-entry", "", "chapter or section of <from>")
	cmd.Flags().StringVar(&toEntry, "to-entry", "", "chapter or section of <to>")
	return cmd
}

func newLookupCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "lookup <isbn>",
		Short: "Fetch metadata for an ISBN (Open Library, Google Books) as a draft document",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := lookup.New().ISBN(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), res)
		},
	}
}
