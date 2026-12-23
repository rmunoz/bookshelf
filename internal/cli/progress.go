package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func newProgressCmd(a *app) *cobra.Command {
	var skip, undo, whole bool
	var date string
	cmd := &cobra.Command{
		Use:   "progress <book> [entry...]",
		Short: "Show how far you are in a book, or mark what you finished",
		Long: `With no entry, show the percentage. Entries are TOC labels ("3", "3.2"),
titles or ids; they are marked done, or skipped with --skip, or pending again
with --undo. --all marks the whole book. Learning paths share this record.`,
		Args: cobra.MinimumNArgs(1),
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
			var p *catalog.Progress
			if len(args) > 1 || whole {
				state := catalog.ProgressDone
				if skip {
					state = catalog.ProgressSkipped
				}
				if undo {
					state = catalog.ProgressPending
				}
				got, err := svc.MarkProgress(ctx, b.ID, catalog.ProgressMark{Entries: args[1:], State: state, Date: date})
				if err != nil {
					return err
				}
				p = &got
			} else if p, err = svc.BookProgress(ctx, b.ID); err != nil {
				return err
			}
			percent := 0
			if p != nil {
				percent = p.Percent
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %d%% read\n", b.Title, percent)
			return nil
		},
	}
	cmd.Flags().BoolVar(&skip, "skip", false, "mark as skipped on purpose")
	cmd.Flags().BoolVar(&undo, "undo", false, "mark as pending again")
	cmd.Flags().BoolVar(&whole, "all", false, "the whole book")
	cmd.Flags().StringVar(&date, "date", "", "YYYY-MM-DD or YYYY-MM (default today)")
	cmd.MarkFlagsMutuallyExclusive("skip", "undo")
	return cmd
}
