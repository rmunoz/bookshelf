package cli

import (
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/config"
	"github.com/rmunoz/bookshelf/internal/mcpserver"
)

func newMCPCmd(a *app) *cobra.Command {
	var write bool
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run the MCP server over stdio (for Claude)",
		Long: `Run the MCP server over stdio so Claude can query the catalog.

Register it for every Claude Code session (read-only):

  claude mcp add --scope user bookshelf -- bookshelf mcp

Write tools (add_book, update_book, manage_topics, relate_books, lookup_isbn)
are only exposed with --write; this repository's .mcp.json uses it for intake
sessions.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			return mcpserver.Run(cmd.Context(), svc, mcpserver.Options{Version: Version, Write: write, PDFRoot: cfg.PDFRoot, PapersRoot: cfg.Papers()})
		},
	}
	cmd.Flags().BoolVar(&write, "write", false, "expose write tools")
	return cmd
}
