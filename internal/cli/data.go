package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/config"
)

func newStatsCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stats",
		Short: "Catalog statistics",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			st, err := svc.Stats(cmd.Context())
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), st)
			}
			w := cmd.OutOrStdout()
			t := newTable("Metric", "Value")
			t.Row("Books", fmt.Sprint(st.Books))
			t.Row("With table of contents", fmt.Sprint(st.WithTOC))
			t.Row("Needing review", fmt.Sprint(st.NeedsReview))
			t.Row("Without topics", fmt.Sprint(st.WithoutTopics))
			t.Row("Topics (unused)", fmt.Sprintf("%d (%d)", st.Topics, st.UnusedTopics))
			for _, m := range []struct {
				name string
				m    map[string]int
			}{{"Area", st.ByArea}, {"Level", st.ByLevel}, {"Format", st.ByFormat}} {
				for _, k := range slices.Sorted(maps.Keys(m.m)) {
					t.Row(m.name+": "+k, fmt.Sprint(m.m[k]))
				}
			}
			lipgloss.Fprintln(w, t)
			return nil
		},
	}
	jsonFlag(a, cmd)
	return cmd
}

func newExportCmd(a *app) *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Export the whole catalog as JSON",
		Example: `  bookshelf export > bookshelf.json
  bookshelf export -o ~/backups/bookshelf.json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			x, err := svc.Export(cmd.Context())
			if err != nil {
				return err
			}
			var w io.Writer = cmd.OutOrStdout()
			if out != "" {
				path, err := config.ExpandHome(out)
				if err != nil {
					return err
				}
				f, err := os.Create(path)
				if err != nil {
					return err
				}
				defer f.Close()
				w = f
			}
			if err := printJSON(w, x); err != nil {
				return err
			}
			if out != "" {
				lipgloss.Fprintf(cmd.ErrOrStderr(), "%s %s to %s\n", okStyle.Render("Exported"), plural(len(x.Books), "book"), out)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "output", "o", "", "write to a file instead of stdout")
	return cmd
}

func newImportCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import <file|->",
		Short: "Import an export (books are created or replaced by ID)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			var r io.Reader = cmd.InOrStdin()
			if args[0] != "-" {
				f, err := os.Open(args[0])
				if err != nil {
					return err
				}
				defer f.Close()
				r = f
			}
			var x catalog.Export
			if err := json.NewDecoder(r).Decode(&x); err != nil {
				return fmt.Errorf("decode export: %w", err)
			}
			rep, err := svc.Import(cmd.Context(), x)
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), rep)
			}
			printWarnings(cmd.ErrOrStderr(), rep.Warnings)
			lipgloss.Fprintf(cmd.OutOrStdout(), "%s %d areas, %d topics, %d new books, %d updated books\n",
				okStyle.Render("Imported"), rep.AreasCreated, rep.TopicsCreated, rep.BooksCreated, rep.BooksUpdated)
			return nil
		},
	}
	jsonFlag(a, cmd)
	return cmd
}

func newBackupCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "backup [dest]",
		Short: "Write a consistent snapshot of the database",
		Long:  "Write a consistent snapshot of the database. Without a destination, it goes next to the database as bookshelf-<timestamp>.db.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			var dest string
			if len(args) == 1 {
				if dest, err = config.ExpandHome(args[0]); err != nil {
					return err
				}
			} else {
				path, err := config.DBPath(a.dbFlag)
				if err != nil {
					return err
				}
				dest = filepath.Join(filepath.Dir(path), "backups", "bookshelf-"+time.Now().Format("20060102-150405")+".db")
			}
			if err := svc.Store().Backup(cmd.Context(), dest); err != nil {
				return err
			}
			lipgloss.Fprintln(cmd.OutOrStdout(), okStyle.Render("Backup written to ")+dest)
			return nil
		},
	}
}

func newReindexCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "reindex",
		Short: "Rebuild the full-text index",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			n, err := svc.Reindex(cmd.Context())
			if err != nil {
				return err
			}
			lipgloss.Fprintf(cmd.OutOrStdout(), "%s %s\n", okStyle.Render("Reindexed"), plural(n, "book"))
			return nil
		},
	}
}
