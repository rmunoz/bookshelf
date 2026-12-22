package cli

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func newPapersCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "papers [text]",
		Short: "List the scientific papers",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			f := catalog.Filter{Kind: catalog.KindPaper}
			if len(args) == 1 {
				f.Text = args[0]
			}
			papers, err := svc.ListBooks(cmd.Context(), f)
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), papers)
			}
			if len(papers) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No papers yet.")
			}
			for _, p := range papers {
				lipgloss.Fprintf(cmd.OutOrStdout(), "%s %s %s\n", dimStyle.Render(catalog.ShortID(p.ID)), p.Title,
					dimStyle.Render(fmt.Sprintf("%s (%d)", strings.Join(p.Authors, ", "), p.PublishedYear)))
			}
			return nil
		},
	}
	jsonFlag(a, cmd)
	return cmd
}
