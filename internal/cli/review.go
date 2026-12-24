package cli

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func newReviewCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "review",
		Short: "Books flagged for review and what each one is missing",
		Long: `List every book flagged for review with the notes taken when it was saved
and its empty fields. Fix one with "bookshelf edit" or by asking Claude, and
clear its needs_review flag.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			queue, err := svc.ReviewQueue(cmd.Context())
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if a.asJSON {
				return printJSON(w, queue)
			}
			if len(queue) == 0 {
				fmt.Fprintln(w, "Nothing to review.")
				return nil
			}
			for _, it := range queue {
				lipgloss.Fprintln(w, dimStyle.Render(catalog.ShortID(it.Book.ID))+" "+lipgloss.NewStyle().Bold(true).Render(it.Book.Title))
				for _, n := range it.Notes {
					lipgloss.Fprintln(w, "  • "+n)
				}
				if len(it.Missing) > 0 {
					lipgloss.Fprintln(w, warnStyle.Render("  missing: ")+strings.Join(it.Missing, ", "))
				}
				lipgloss.Fprintln(w)
			}
			lipgloss.Fprintln(w, dimStyle.Render(plural(len(queue), "book")+" to review"))
			return nil
		},
	}
	jsonFlag(a, cmd)
	return cmd
}
