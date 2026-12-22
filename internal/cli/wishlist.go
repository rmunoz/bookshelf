package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func newWishlistCmd(a *app) *cobra.Command {
	var f catalog.Filter
	cmd := &cobra.Command{
		Use:   "wishlist",
		Short: "Books you may buy, by priority",
		Long: `List the wish list. Add a book to it with "bookshelf add --json" (a
document with a "wish" object and no copies) or by asking Claude; remove one
with "bookshelf rm".`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			f.Wished = true
			books, err := svc.ListBooks(cmd.Context(), f)
			if err != nil {
				return err
			}
			slices.SortStableFunc(books, func(x, y catalog.BookSummary) int {
				return cmp.Compare(slices.Index(catalog.Priorities, x.Wish.Priority), slices.Index(catalog.Priorities, y.Wish.Priority))
			})
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), books)
			}
			if len(books) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "Nothing on the wish list.")
			}
			for _, b := range books {
				lipgloss.Fprintf(cmd.OutOrStdout(), "%s %-6s %s %s\n", dimStyle.Render(catalog.ShortID(b.ID)), b.Wish.Priority, b.Title,
					dimStyle.Render(strings.TrimSpace(b.Publisher+" "+b.Wish.Note)))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&f.Publisher, "publisher", "", "only this publisher (substring)")
	jsonFlag(a, cmd)
	cmd.AddCommand(newBoughtCmd(a))
	return cmd
}

func newBoughtCmd(a *app) *cobra.Command {
	var format, path string
	cmd := &cobra.Command{
		Use:   "bought <book>",
		Short: "Add the copy you bought, moving the book to your library",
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
			if b.Wish == nil {
				return fmt.Errorf("%q is not on the wish list", b.Title)
			}
			b.Wish = nil
			b.Copies = append(b.Copies, catalog.Copy{Format: catalog.Format(format), FilePath: path})
			if _, err := svc.UpdateBook(ctx, b); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s is in your library.\n", b.Title)
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "physical", "physical, pdf, epub or other")
	cmd.Flags().StringVar(&path, "file", "", "file path of a digital copy")
	return cmd
}
