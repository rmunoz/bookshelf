package cli

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

func statusNames() string {
	s := make([]string, len(catalog.ReadingStatuses))
	for i, st := range catalog.ReadingStatuses {
		s[i] = string(st)
	}
	return strings.Join(s, ", ")
}

func newReadCmd(a *app) *cobra.Command {
	var (
		date   string
		rating int
		reread bool
	)
	cmd := &cobra.Command{
		Use:   "read <book> [status]",
		Short: "Log reading progress: " + statusNames(),
		Long: `Log where a book stands for you. The status defaults to "reading".

  want        on the to-read pile
  reading     started (the date is the start date)
  finished    done (the date is the end date)
  abandoned   stopped for good
  reference   consulted, not read linearly

Reading history is kept apart from the catalog: it never changes the book.`,
		Example: `  bookshelf read 9783031410253
  bookshelf read axler finished --rating 5
  bookshelf read 258b4b1d want
  bookshelf read 258b4b1d reading --again   # a re-read`,
		Args: cobra.RangeArgs(1, 2),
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
			status := catalog.ReadingNow
			if len(args) == 2 {
				status = catalog.ReadingStatus(args[1])
			}
			r, err := svc.SetReading(ctx, b.ID, catalog.ReadingChange{Status: status, Date: date, Rating: rating, New: reread})
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), r)
			}
			lipgloss.Fprintf(cmd.OutOrStdout(), "%s %s %s\n", okStyle.Render(string(r.Status)), b.Title, dimStyle.Render(readingDates(r)))
			return nil
		},
	}
	cmd.Flags().StringVar(&date, "date", "", "when (YYYY-MM-DD or YYYY-MM; default today)")
	cmd.Flags().IntVar(&rating, "rating", 0, "rating from 1 to 5")
	cmd.Flags().BoolVar(&reread, "again", false, "start a new reading (a re-read)")
	jsonFlag(a, cmd)
	return cmd
}

func readingDates(r catalog.Reading) string {
	var parts []string
	switch {
	case r.StartedOn != "" && r.FinishedOn != "":
		parts = append(parts, r.StartedOn+" → "+r.FinishedOn)
	case r.StartedOn != "":
		parts = append(parts, "since "+r.StartedOn)
	case r.FinishedOn != "":
		parts = append(parts, r.FinishedOn)
	}
	if r.Rating > 0 {
		parts = append(parts, strings.Repeat("★", r.Rating)+strings.Repeat("☆", 5-r.Rating))
	}
	return strings.Join(parts, " · ")
}

func newReadingCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "reading [status]",
		Aliases: []string{"log"},
		Short:   "Show your reading log (latest status of each book)",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			var status catalog.ReadingStatus
			if len(args) == 1 {
				status = catalog.ReadingStatus(args[0])
			}
			items, err := svc.ReadingLog(ctx, status)
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), items)
			}
			if len(items) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), dimStyle.Render("Nothing logged yet: bookshelf read <book> [status]"))
				return nil
			}
			t := newTable("Status", "Title", "Dates", "ID")
			for _, it := range items {
				t.Row(string(it.Reading.Status), truncate(it.Book.Title, 50), readingDates(it.Reading), catalog.ShortID(it.Book.ID))
			}
			lipgloss.Println(t)
			return nil
		},
	}
	jsonFlag(a, cmd)
	return cmd
}

func newNotesCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "notes [book]",
		Short: "List notes: a book's, or the most recent ones",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			var notes []catalog.Note
			if len(args) == 1 {
				b, err := svc.FindBook(ctx, args[0])
				if err != nil {
					return err
				}
				notes, err = svc.Notes(ctx, b.ID)
				if err != nil {
					return err
				}
			} else if notes, err = svc.RecentNotes(ctx, 20); err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), notes)
			}
			printNotes(cmd.OutOrStdout(), notes, len(args) == 0)
			return nil
		},
	}
	jsonFlag(a, cmd)
	cmd.AddCommand(newNoteAddCmd(a), newNoteEditCmd(a), newNoteRmCmd(a))
	return cmd
}

func printNotes(w io.Writer, notes []catalog.Note, withBook bool) {
	if len(notes) == 0 {
		fmt.Fprintln(w, dimStyle.Render("No notes yet: bookshelf notes add <book> [--entry 3.2] <text>"))
		return
	}
	for _, n := range notes {
		var where []string
		if withBook {
			where = append(where, n.BookTitle)
		}
		if n.EntryTitle != "" {
			where = append(where, strings.TrimSpace(n.EntryLabel+" "+n.EntryTitle))
		}
		head := dimStyle.Render(catalog.ShortID(n.ID) + " · " + n.CreatedAt.Local().Format("2006-01-02"))
		if len(where) > 0 {
			head += " " + lipgloss.NewStyle().Bold(true).Render(strings.Join(where, " › "))
		}
		head += " " + dimStyle.Render(strings.TrimSpace(n.Lang+" "+n.Source))
		lipgloss.Fprintf(w, "%s\n%s\n", head, n.Body)
		if n.BodyEN != "" {
			lipgloss.Fprintf(w, "%s\n", dimStyle.Render("EN: "+n.BodyEN))
		}
		fmt.Fprintln(w)
	}
}

func newNoteAddCmd(a *app) *cobra.Command {
	var in catalog.NoteInput
	cmd := &cobra.Command{
		Use:     "add <book> <text…>",
		Short:   "Add a note to a book, or to one of its chapters/sections",
		Example: `  bookshelf notes add 258b4b1d --entry 4.11.3 "Von Neumann's proof via L2 is the cleanest I've seen."`,
		Args:    cobra.MinimumNArgs(2),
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
			in.Body = strings.Join(args[1:], " ")
			n, err := svc.AddNote(ctx, b.ID, in)
			if err != nil {
				return err
			}
			if a.asJSON {
				return printJSON(cmd.OutOrStdout(), n)
			}
			lipgloss.Fprintf(cmd.OutOrStdout(), "%s note %s on %s\n", okStyle.Render("Added"), catalog.ShortID(n.ID), b.Title)
			return nil
		},
	}
	cmd.Flags().StringVar(&in.Entry, "entry", "", `TOC entry: label ("3.2"), exact title or id`)
	cmd.Flags().StringVar(&in.Lang, "lang", "", `language of the note, ISO 639-1 (default "en")`)
	cmd.Flags().StringVar(&in.BodyEN, "en", "", "English rendering, when the note is not in English (used for search)")
	cmd.Flags().StringVar(&in.Source, "source", "", "typed (default), voice or other")
	cmd.Flags().IntVar(&in.Page, "page", 0, "printed page the note refers to")
	jsonFlag(a, cmd)
	return cmd
}

func newNoteEditCmd(a *app) *cobra.Command {
	var in catalog.NoteInput
	cmd := &cobra.Command{
		Use:   "edit <note> <text…>",
		Short: "Replace a note's text (and its language and English rendering)",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			id, err := svc.FindNote(ctx, args[0])
			if err != nil {
				return err
			}
			in.Body = strings.Join(args[1:], " ")
			if err := svc.UpdateNote(ctx, id, in); err != nil {
				return err
			}
			lipgloss.Fprintf(cmd.OutOrStdout(), "%s note %s\n", okStyle.Render("Updated"), catalog.ShortID(id))
			return nil
		},
	}
	cmd.Flags().StringVar(&in.Lang, "lang", "", `language of the note, ISO 639-1 (default "en")`)
	cmd.Flags().StringVar(&in.BodyEN, "en", "", "English rendering, when the note is not in English")
	return cmd
}

func newNoteRmCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "rm <note>",
		Short: "Delete a note",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			id, err := svc.FindNote(ctx, args[0])
			if err != nil {
				return err
			}
			if err := svc.DeleteNote(ctx, id); err != nil {
				return err
			}
			lipgloss.Fprintf(cmd.OutOrStdout(), "%s note %s\n", okStyle.Render("Deleted"), catalog.ShortID(id))
			return nil
		},
	}
}
