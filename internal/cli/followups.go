package cli

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func newFollowUpsCmd(a *app) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:     "followups [book]",
		Aliases: []string{"follow-ups"},
		Short:   "What you wanted to come back to, and what covers it",
		Long: `List the open follow-ups taken from your notes, optionally only those from
or about one book. They are added in a Claude session; close one here with
"done" or "drop".`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			filter := catalog.FollowUpFilter{Status: catalog.FollowUpOpen}
			if all {
				filter.Status = ""
			}
			if len(args) > 0 {
				b, err := svc.FindBook(ctx, args[0])
				if err != nil {
					return err
				}
				filter.Book = b.ID
			}
			items, err := svc.FollowUps(ctx, filter)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if a.asJSON {
				return printJSON(w, items)
			}
			if len(items) == 0 {
				fmt.Fprintln(w, "No follow-ups.")
				return nil
			}
			for _, f := range items {
				head := dimStyle.Render(catalog.ShortID(f.ID)) + " " + lipgloss.NewStyle().Bold(true).Render(f.Text)
				if f.Status != catalog.FollowUpOpen {
					head += dimStyle.Render(" (" + string(f.Status) + ")")
				}
				lipgloss.Fprintln(w, head)
				lipgloss.Fprintln(w, dimStyle.Render("  "+string(f.Kind)+" · from "+place(f.BookTitle, f.Entry)))
				if t := f.Target; t != nil {
					lipgloss.Fprintln(w, "  → "+place(t.Title, t.Entry))
				} else {
					lipgloss.Fprintln(w, warnStyle.Render("  nothing you own covers it"))
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include done and dropped ones")
	jsonFlag(a, cmd)
	cmd.AddCommand(
		newFollowUpCloseCmd(a, "done", "Mark a follow-up as settled", catalog.FollowUpDone),
		newFollowUpCloseCmd(a, "drop", "Drop a follow-up you no longer care about", catalog.FollowUpDropped),
	)
	return cmd
}

// place names a book and, when given, a chapter or section of it.
func place(title string, e *catalog.EntryRef) string {
	if e == nil {
		return title
	}
	return title + ", " + strings.TrimSpace(e.Label+" "+e.Title)
}

func newFollowUpCloseCmd(a *app, use, short string, status catalog.FollowUpStatus) *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   use + " <id>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			id, err := svc.FindFollowUp(ctx, args[0])
			if err != nil {
				return err
			}
			f, err := svc.UpdateFollowUp(ctx, id, catalog.FollowUpChange{Status: status, Resolution: note})
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", f.Status, f.Text)
			return nil
		},
	}
	cmd.Flags().StringVar(&note, "note", "", "how it was settled")
	return cmd
}
