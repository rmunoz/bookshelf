package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/config"
)

func newScanCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "scan",
		Short: "Compare the PDF folder (pdf_root) with the catalog",
		Long: `List the PDFs in pdf_root that the catalog does not know yet, registered
files that went missing or moved (matched by content), and PDF copies whose
page text is not indexed. Nothing is written.

Set the folder with pdf_root in ~/.config/bookshelf/config.toml.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			rep, err := svc.ScanLibrary(cmd.Context(), cfg.PDFRoot, cfg.Papers())
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), rep)
			}
			printScan(cmd.OutOrStdout(), rep)
			return nil
		},
	}
	jsonFlag(a, cmd)
	return cmd
}

func printScan(w io.Writer, r catalog.ScanReport) {
	bold := lipgloss.NewStyle().Bold(true)
	lipgloss.Fprintf(w, "%s  %d PDFs, %d in the catalog\n", bold.Render(r.Root), r.Files, r.Registered)
	section := func(title string, n int) bool {
		if n == 0 {
			return false
		}
		lipgloss.Fprintln(w, "\n"+bold.Render(fmt.Sprintf("%s (%d)", title, n)))
		return true
	}
	if section("New: not in the catalog", len(r.New)) {
		for _, f := range r.New {
			lipgloss.Fprintf(w, "  %s  %s\n", f.Path, dimStyle.Render(humanSize(f.Size)))
		}
	}
	if section("Moved: update file_path", len(r.Moved)) {
		for _, m := range r.Moved {
			lipgloss.Fprintf(w, "  %s  %s → %s\n", catalog.ShortID(m.Book.ID)+" "+m.Book.Title, dimStyle.Render(m.Book.Path), m.To)
		}
	}
	if section("Missing: file not found", len(r.Missing)) {
		for _, m := range r.Missing {
			lipgloss.Fprintf(w, "  %s  %s\n", catalog.ShortID(m.ID)+" "+m.Title, warnStyle.Render(m.Path))
		}
	}
	if section("Not indexed: run bookshelf index-pages", len(r.Unindexed)) {
		for _, m := range r.Unindexed {
			lipgloss.Fprintf(w, "  %s\n", catalog.ShortID(m.ID)+" "+m.Title)
		}
	}
	if len(r.New)+len(r.Moved)+len(r.Missing)+len(r.Unindexed) == 0 {
		lipgloss.Fprintln(w, okStyle.Render("Everything is in the catalog and indexed."))
	}
}

func humanSize(n int64) string {
	const mb = 1 << 20
	if n >= mb {
		return fmt.Sprintf("%.1f MB", float64(n)/mb)
	}
	return fmt.Sprintf("%d KB", n>>10)
}

func newIndexPagesCmd(a *app) *cobra.Command {
	var o catalog.IndexOptions
	cmd := &cobra.Command{
		Use:   "index-pages",
		Short: "Index the text of your PDFs, page by page, for search --pages",
		Long: `Extract the text of every PDF copy (with pdftotext, from poppler: brew
install poppler) and store it page by page in a full-text index, so
"bookshelf search --pages" and the MCP search_pages tool can find where a book
discusses something.

Only new or changed files (by SHA-256) are processed; run it after adding PDFs.
The text stays in your local database; no model or network is involved.`,
		Example: `  bookshelf index-pages
  bookshelf index-pages --book 258b4b1d --force`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			tty := isTerminal(out)
			st, err := svc.IndexPages(ctx, cfg.PDFRoot, o, func(done, total int) {
				if tty {
					fmt.Fprintf(out, "\rIndexing %d/%d…", done, total)
				}
			})
			if tty && st.Books > 0 {
				fmt.Fprint(out, "\r\033[K")
			}
			if errors.Is(err, catalog.ErrNoPDFToText) {
				return err
			}
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(out, st)
			}
			lipgloss.Fprintf(out, "%s %d of %d PDFs, %d pages (%d unchanged, %d removed)\n",
				okStyle.Render("Indexed"), st.Indexed, st.Books, st.Pages, st.Unchanged, st.Removed)
			list := func(label string, bs []catalog.ScanBook, style lipgloss.Style) {
				if len(bs) == 0 {
					return
				}
				lipgloss.Fprintln(out, style.Render(fmt.Sprintf("%s (%d):", label, len(bs))))
				for _, b := range bs {
					lipgloss.Fprintf(out, "  %s %s  %s\n", catalog.ShortID(b.ID), b.Title, dimStyle.Render(b.Path))
				}
			}
			list("File not found", st.Missing, warnStyle)
			list("Almost no text (scanned? needs OCR)", st.NoText, warnStyle)
			if len(st.Failed) > 0 {
				lipgloss.Fprintln(out, warnStyle.Render(fmt.Sprintf("Failed (%d):", len(st.Failed))))
				for _, f := range st.Failed {
					lipgloss.Fprintf(out, "  %s %s: %s\n", catalog.ShortID(f.Book.ID), f.Book.Title, f.Error)
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&o.Force, "force", false, "re-extract even when the file is unchanged")
	cmd.Flags().StringVar(&o.Book, "book", "", "index only this book (id, short id or ISBN)")
	jsonFlag(a, cmd)
	return cmd
}

func printPageSearch(w io.Writer, res []catalog.PageSearchResult) {
	if len(res) == 0 {
		lipgloss.Fprintln(w, dimStyle.Render("No matches. Pages are searched only in PDFs indexed with bookshelf index-pages."))
		return
	}
	bold := lipgloss.NewStyle().Bold(true)
	for _, r := range res {
		meta := catalog.ShortID(r.Book.ID)
		if len(r.Book.Authors) > 0 {
			meta += " · " + strings.Join(r.Book.Authors, ", ")
		}
		lipgloss.Fprintf(w, "%s  %s\n", bold.Render(r.Book.Title), dimStyle.Render(meta))
		for _, p := range r.Pages {
			where := fmt.Sprintf("PDF p.%d", p.PDFPage)
			if p.PrintedPage != 0 {
				where += fmt.Sprintf(" (p.%d)", p.PrintedPage)
			}
			if p.Section != "" {
				where += " · " + p.Section
			}
			lipgloss.Fprintf(w, "  %s\n    %s\n", where, dimStyle.Render(p.Snippet))
		}
		if r.More > 0 {
			lipgloss.Fprintf(w, "  %s\n", dimStyle.Render(fmt.Sprintf("+%d more pages", r.More)))
		}
		fmt.Fprintln(w)
	}
}
