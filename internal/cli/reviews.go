package cli

import (
	"fmt"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func newQuizzesCmd(a *app) *cobra.Command {
	var due bool
	cmd := &cobra.Command{
		Use:   "quizzes",
		Short: "Chapters to be quizzed on again, and when",
		Long: `List the chapters scheduled for a quiz, oldest first. Quizzes happen in a
Claude session; the web page of each book keeps the past questions and
answers. Stop being asked about a chapter with "drop".`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			items, err := svc.Reviews(ctx, catalog.ReviewFilter{Due: due})
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if a.asJSON {
				return printJSON(w, items)
			}
			if len(items) == 0 {
				fmt.Fprintln(w, "No quizzes.")
				return nil
			}
			for _, r := range items {
				lipgloss.Fprintln(w, lipgloss.NewStyle().Bold(true).Render(place(r.BookTitle, r.Entry)))
				next := "no more quizzes"
				switch {
				case r.IsDue:
					next = warnStyle.Render("due since " + r.Due)
				case r.Due != "":
					next = "next " + r.Due
				}
				if l := r.Last; l != nil {
					next += dimStyle.Render(fmt.Sprintf(" · last %s: %d good, %d partial, %d missed", l.On, l.Good, l.Partial, l.Missed))
				}
				lipgloss.Fprintln(w, "  "+next)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&due, "due", false, "only the ones due now")
	jsonFlag(a, cmd)
	cmd.AddCommand(&cobra.Command{
		Use:   "drop <book> [chapter]",
		Short: "Stop being quizzed on a chapter; past quizzes are kept",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			entry := ""
			if len(args) > 1 {
				entry = args[1]
			}
			r, err := svc.DropReview(ctx, args[0], entry)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "No more quizzes on %s.\n", place(r.BookTitle, r.Entry))
			return nil
		},
	})
	return cmd
}
