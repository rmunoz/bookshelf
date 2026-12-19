package cli

import (
	"fmt"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func newAreasCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "areas",
		Short: "List the areas (top-level fields)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			areas, err := svc.ListAreas(cmd.Context())
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), areas)
			}
			t := newTable("Slug", "Name", "Books", "Description")
			for _, ar := range areas {
				t.Row(ar.Slug, ar.Name, fmt.Sprint(ar.Books), ar.Description)
			}
			lipgloss.Fprintln(cmd.OutOrStdout(), t)
			return nil
		},
	}
	jsonFlag(a, cmd)

	var desc string
	add := &cobra.Command{
		Use:   "add <name>",
		Short: "Add an area (keep them few)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			ar := catalog.Area{Name: args[0], Slug: catalog.Slugify(args[0]), Description: desc}
			if err := svc.AddArea(cmd.Context(), ar); err != nil {
				return err
			}
			lipgloss.Fprintln(cmd.OutOrStdout(), okStyle.Render("Added area ")+ar.Slug)
			return nil
		},
	}
	add.Flags().StringVar(&desc, "description", "", "what the area covers")
	cmd.AddCommand(add)
	return cmd
}

func newTopicsCmd(a *app) *cobra.Command {
	var area string
	var flat bool
	cmd := &cobra.Command{
		Use:   "topics",
		Short: "Show and manage the topic vocabulary",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			if a.asJSON || flat {
				var topics []catalog.Topic
				if flat {
					topics, err = svc.ListTopics(ctx, area)
				} else {
					topics, err = svc.TopicTree(ctx, area)
				}
				if err != nil {
					return err
				}
				if a.asJSON {
					return printJSON(cmd.OutOrStdout(), topics)
				}
				t := newTable("Slug", "Name", "Area", "Parent", "Books")
				for _, tp := range topics {
					t.Row(tp.Slug, tp.Name, tp.Area, tp.Parent, fmt.Sprint(tp.Books))
				}
				lipgloss.Fprintln(cmd.OutOrStdout(), t)
				return nil
			}
			areas, err := svc.ListAreas(ctx)
			if err != nil {
				return err
			}
			tree, err := svc.TopicTree(ctx, area)
			if err != nil {
				return err
			}
			var shown []catalog.Area
			for _, ar := range areas {
				if area == "" || ar.Slug == area {
					shown = append(shown, ar)
				}
			}
			printTopicTree(cmd.OutOrStdout(), shown, tree)
			return nil
		},
	}
	cmd.Flags().StringVar(&area, "area", "", "only this area")
	cmd.Flags().BoolVar(&flat, "flat", false, "flat table instead of a tree")
	jsonFlag(a, cmd)

	cmd.AddCommand(newTopicAddCmd(a), newTopicUpdateCmd(a), newTopicMergeCmd(a), newTopicRmCmd(a))
	return cmd
}

func newTopicAddCmd(a *app) *cobra.Command {
	var t catalog.Topic
	cmd := &cobra.Command{
		Use:     "add <name>",
		Short:   "Add a topic",
		Example: `  bookshelf topics add "Functional Analysis" --area mathematics --parent analysis`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			t.Name = args[0]
			t, err = svc.AddTopic(cmd.Context(), t)
			if err != nil {
				return err
			}
			lipgloss.Fprintln(cmd.OutOrStdout(), okStyle.Render("Added topic ")+t.Slug)
			return nil
		},
	}
	cmd.Flags().StringVar(&t.Area, "area", "", "area slug (required)")
	cmd.Flags().StringVar(&t.Parent, "parent", "", "parent topic slug")
	cmd.Flags().StringVar(&t.Slug, "slug", "", "slug (default derived from the name)")
	cmd.Flags().StringVar(&t.Description, "description", "", "scope note: what belongs here")
	cmd.MarkFlagRequired("area")
	return cmd
}

func newTopicUpdateCmd(a *app) *cobra.Command {
	var name, slug, area, parent, desc string
	cmd := &cobra.Command{
		Use:   "update <slug>",
		Short: "Rename, re-describe or move a topic",
		Example: `  bookshelf topics update hilbert-spaces --parent functional-analysis
  bookshelf topics update analysis --name "Real Analysis" --slug real-analysis
  bookshelf topics update set-theory --parent ""   # move to the top level`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			var ch catalog.TopicChange
			set := func(flag string, v *string, dst **string) {
				if cmd.Flags().Changed(flag) {
					*dst = v
				}
			}
			set("name", &name, &ch.Name)
			set("slug", &slug, &ch.Slug)
			set("area", &area, &ch.Area)
			set("parent", &parent, &ch.Parent)
			set("description", &desc, &ch.Description)
			if err := svc.UpdateTopic(cmd.Context(), args[0], ch); err != nil {
				return err
			}
			lipgloss.Fprintln(cmd.OutOrStdout(), okStyle.Render("Updated topic ")+args[0])
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "new name")
	cmd.Flags().StringVar(&slug, "slug", "", "new slug")
	cmd.Flags().StringVar(&area, "area", "", "move to another area")
	cmd.Flags().StringVar(&parent, "parent", "", `new parent slug ("" for top level)`)
	cmd.Flags().StringVar(&desc, "description", "", "new scope note")
	return cmd
}

func newTopicMergeCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "merge <from> <into>",
		Short: "Retag every book of <from> with <into> and delete <from>",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			if err := svc.MergeTopic(cmd.Context(), args[0], args[1]); err != nil {
				return err
			}
			lipgloss.Fprintln(cmd.OutOrStdout(), okStyle.Render("Merged ")+args[0]+" → "+args[1])
			return nil
		},
	}
}

func newTopicRmCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "rm <slug>",
		Short: "Delete an unused topic",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			if err := svc.DeleteTopic(cmd.Context(), args[0]); err != nil {
				return err
			}
			lipgloss.Fprintln(cmd.OutOrStdout(), okStyle.Render("Deleted topic ")+args[0])
			return nil
		},
	}
}
