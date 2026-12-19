package cli

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/config"
)

func newPDFCmd(a *app) *cobra.Command {
	var open bool
	cmd := &cobra.Command{
		Use:   "pdf <book> [entry]",
		Short: "Show where a book or one of its chapters is in your PDF copy",
		Long: `Print the path of a book's PDF copy and, for a TOC entry (label such as
"3.2", exact title, or entry id), its printed and PDF page ranges.

PDF pages are computed from the copy's page_offset (PDF page = printed page +
offset), set in the book document. Relative file paths are resolved against
pdf_root in ~/.config/bookshelf/config.toml.`,
		Example: `  bookshelf pdf 258b4b1d 4.11
  bookshelf pdf 9783319227498 --open`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			entry := ""
			if len(args) == 2 {
				entry = args[1]
			}
			loc, err := svc.LocateInPDF(cmd.Context(), args[0], entry, cfg.PDFRoot)
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), loc)
			}
			w := cmd.OutOrStdout()
			path := loc.Path
			if !loc.Found {
				path += "  " + warnStyle.Render("(not found)")
			}
			lipgloss.Fprintln(w, lipgloss.NewStyle().Bold(true).Render(loc.Book.Title))
			lipgloss.Fprintln(w, "  "+path)
			if e := loc.Entry; e != nil {
				lipgloss.Fprintln(w, "  "+strings.TrimSpace(e.Label+" "+e.Title))
				if loc.PageStart != 0 {
					pages := fmt.Sprintf("  printed pages %d–%d", loc.PageStart, loc.PageEnd)
					if loc.PDFStart != 0 {
						pages += fmt.Sprintf(" · PDF pages %d–%d", loc.PDFStart, loc.PDFEnd)
					}
					lipgloss.Fprintln(w, pages)
				}
			}
			if loc.Hint != "" {
				lipgloss.Fprintln(w, "  "+dimStyle.Render(loc.Hint))
			}
			if open && loc.Found {
				openBrowser(loc.Path)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&open, "open", false, "open the PDF with the default viewer")
	jsonFlag(a, cmd)
	return cmd
}
