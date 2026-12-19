package cli

import (
	"errors"
	"fmt"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/embed"
)

func newEmbedCmd(a *app) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "embed",
		Short: "Compute vectors for semantic search (needs Ollama)",
		Long: `Compute embeddings of every book and chapter-level TOC entry with a local
Ollama model, so search can match by meaning as well as by words.

Only new or changed items are embedded; run it after adding books. Setup:

  brew install ollama && ollama serve       # or the Ollama app
  ollama pull nomic-embed-text

The model can be changed with embed_model in ~/.config/bookshelf/config.toml
or BOOKSHELF_EMBED_MODEL ("off" disables semantic search).`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			if !svc.HasEmbedder() {
				return fmt.Errorf("semantic search is off (embed_model = \"off\")")
			}
			out := cmd.OutOrStdout()
			tty := isTerminal(out)
			st, err := svc.EmbedLibrary(ctx, all, func(done, total int) {
				if tty {
					fmt.Fprintf(out, "\rEmbedding %d/%d…", done, total)
				}
			})
			if tty && st.Embedded > 0 {
				fmt.Fprintln(out)
			}
			if errors.Is(err, embed.ErrUnavailable) {
				return fmt.Errorf("%w\n\nStart Ollama (brew install ollama && ollama serve, or the app) and run: ollama pull %s", err, st.Model)
			}
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(out, st)
			}
			lipgloss.Fprintf(out, "%s %d of %d items with %s (%d unchanged, %d removed)\n",
				okStyle.Render("Embedded"), st.Embedded, st.Items, st.Model, st.Unchanged, st.Removed)
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "re-embed everything, not only new or changed items")
	jsonFlag(a, cmd)
	return cmd
}
