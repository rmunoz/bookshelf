// Package cli implements the bookshelf command line.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/charmbracelet/fang"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/config"
	"github.com/rmunoz/bookshelf/internal/embed"
	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/tui"
)

// Version is set at build time.
var Version = "dev"

// app holds what commands share: flags and the lazily opened catalog.
type app struct {
	dbFlag string
	asJSON bool
	out    io.Writer

	st  *store.Store
	svc *catalog.Service
}

// catalog opens the database on first use.
func (a *app) catalog(ctx context.Context) (*catalog.Service, error) {
	if a.svc != nil {
		return a.svc, nil
	}
	path, err := config.DBPath(a.dbFlag)
	if err != nil {
		return nil, err
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	a.st, a.svc = st, catalog.New(st)
	model, err := config.EmbedModel()
	if err != nil {
		return nil, err
	}
	if model != "off" {
		// Costs nothing until the library is embedded (bookshelf embed).
		a.svc.SetEmbedder(embed.NewOllama(model))
	}
	return a.svc, nil
}

func (a *app) close() {
	if a.st != nil {
		a.st.Close()
	}
}

// Execute runs the command line.
func Execute(ctx context.Context) error {
	a := &app{out: os.Stdout}
	defer a.close()
	return fang.Execute(ctx, newRoot(a), fang.WithVersion(Version))
}

func newRoot(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:   "bookshelf",
		Short: "A catalog of the books you own, built to be read by Claude",
		Long: `bookshelf keeps a catalog of your physical and digital books: metadata,
topics and tables of contents. Run it without arguments to browse the library.`,
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			return tui.Run(cmd.Context(), svc)
		},
	}
	root.PersistentFlags().StringVar(&a.dbFlag, "db", "", fmt.Sprintf("database path (env %s; default ~/.local/share/bookshelf/bookshelf.db)", config.EnvDB))

	root.AddGroup(
		&cobra.Group{ID: "books", Title: "Books"},
		&cobra.Group{ID: "usage", Title: "Reading and notes"},
		&cobra.Group{ID: "taxonomy", Title: "Taxonomy"},
		&cobra.Group{ID: "data", Title: "Data"},
		&cobra.Group{ID: "integrations", Title: "Integrations"},
	)
	add := func(group string, cmds ...*cobra.Command) {
		for _, c := range cmds {
			c.GroupID = group
			root.AddCommand(c)
		}
	}
	add("books", newAddCmd(a), newListCmd(a), newShowCmd(a), newSearchCmd(a), newEditCmd(a), newRmCmd(a), newRelateCmd(a), newLookupCmd(a), newPDFCmd(a), newScanCmd(a), newReviewCmd(a))
	add("usage", newReadCmd(a), newReadingCmd(a), newNotesCmd(a), newPathCmd(a), newWishlistCmd(a), newPapersCmd(a), newProgressCmd(a), newFollowUpsCmd(a), newQuizzesCmd(a))
	add("taxonomy", newAreasCmd(a), newTopicsCmd(a))
	add("data", newStatsCmd(a), newExportCmd(a), newImportCmd(a), newBackupCmd(a), newReindexCmd(a), newEmbedCmd(a), newIndexPagesCmd(a))
	add("integrations", newMCPCmd(a), newServeCmd(a), newServiceCmd(a))
	return root
}

// jsonFlag adds --json to a read command.
func jsonFlag(a *app, cmd *cobra.Command) {
	cmd.Flags().BoolVar(&a.asJSON, "json", false, "print machine-readable JSON")
}
