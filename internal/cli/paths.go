package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func newPathCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "path",
		Short: "Saved learning paths and your progress through them",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			paths, err := svc.Paths(cmd.Context())
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), paths)
			}
			if len(paths) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No learning paths yet.")
			}
			for _, p := range paths {
				lipgloss.Fprintf(cmd.OutOrStdout(), "%s %s %s\n", dimStyle.Render(shortPathID(p.ID.String())), p.Title, dimStyle.Render(fmt.Sprintf("%d/%d", p.Done, p.Total)))
			}
			return nil
		},
	}
	jsonFlag(a, cmd)
	cmd.AddCommand(newPathShowCmd(a), newPathSaveCmd(a), newPathMarkCmd(a, true), newPathMarkCmd(a, false), newPathRmCmd(a))
	return cmd
}

func shortPathID(id string) string { return id[len(id)-8:] }

func printPath(w io.Writer, p catalog.Path) {
	lipgloss.Fprintf(w, "%s %s\n", p.Title, dimStyle.Render(fmt.Sprintf("%d/%d · %s", p.Done, p.Total, shortPathID(p.ID.String()))))
	for _, st := range p.Steps {
		lipgloss.Fprintf(w, "\n%d. %s %s\n", st.Number, st.Title, dimStyle.Render(st.Estimate))
		for _, it := range st.Items {
			mark := "○"
			if it.Skipped {
				mark = dimStyle.Render("–")
			} else if it.DoneOn != "" {
				mark = okStyle.Render("✓")
			}
			what := it.Task
			if what == "" {
				what = strings.TrimSpace(it.BookTitle + " · " + strings.TrimSpace(it.EntryLabel+" "+it.EntryTitle))
				what = strings.TrimSuffix(what, " ·")
			}
			if it.Companion {
				what += " (optional)"
			}
			lipgloss.Fprintf(w, "  %s %s %s\n", mark, what, dimStyle.Render(shortPathID(it.ID.String())))
		}
	}
}

func newPathShowCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show <path>",
		Short: "Show a path's steps and progress",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			id, err := svc.FindPath(ctx, args[0])
			if err != nil {
				return err
			}
			p, err := svc.GetPath(ctx, id)
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), p)
			}
			printPath(cmd.OutOrStdout(), p)
			return nil
		},
	}
	jsonFlag(a, cmd)
	return cmd
}

func newPathSaveCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "save <file|->",
		Short: "Create or replace a path from a JSON document",
		Long: `Create a learning path from a JSON document, or replace one when the
document has its "id". Items that stay keep their progress.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r := cmd.InOrStdin()
			if args[0] != "-" {
				f, err := os.Open(args[0])
				if err != nil {
					return err
				}
				defer f.Close()
				r = f
			}
			var in catalog.PathInput
			dec := json.NewDecoder(r)
			dec.DisallowUnknownFields()
			if err := dec.Decode(&in); err != nil {
				return fmt.Errorf("read path: %w", err)
			}
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			p, err := svc.SavePath(cmd.Context(), in)
			if err != nil {
				return err
			}
			printPath(cmd.OutOrStdout(), p)
			return nil
		},
	}
}

func newPathMarkCmd(a *app, done bool) *cobra.Command {
	use, short := "done", "Mark items or whole steps as done"
	if !done {
		use, short = "undone", "Mark items or whole steps as pending again"
	}
	var date string
	cmd := &cobra.Command{
		Use:     use + " <path> <item|step>...",
		Short:   short,
		Example: "  bookshelf path " + use + " cryptography 1\n  bookshelf path " + use + " cryptography 5eeddbf4",
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			id, err := svc.FindPath(ctx, args[0])
			if err != nil {
				return err
			}
			p, err := svc.MarkPath(ctx, id, catalog.ProgressChange{Items: args[1:], Done: done, Date: date})
			if err != nil {
				return err
			}
			printPath(cmd.OutOrStdout(), p)
			return nil
		},
	}
	cmd.Flags().StringVar(&date, "date", "", "when (YYYY-MM-DD or YYYY-MM; default today)")
	return cmd
}

func newPathRmCmd(a *app) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <path>",
		Short: "Delete a path and its progress",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			id, err := svc.FindPath(ctx, args[0])
			if err != nil {
				return err
			}
			if !yes {
				return fmt.Errorf("this deletes the path and its progress; repeat with --yes")
			}
			return svc.DeletePath(ctx, id)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "confirm the deletion")
	return cmd
}
