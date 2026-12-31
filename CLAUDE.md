# bookshelf

Personal book catalog: Go CLI/TUI + MCP server over SQLite. Design: `DESIGN.md`.

## Conventions

- Everything in English: code, comments, docs, CLI output, skills, catalog data
  (the user may write to you in Spanish).
- Latest Go, idiomatic, stdlib first (stdlib `uuid`, UUIDv7 IDs).
- Charm v2 (`charm.land/...`) for CLI/TUI, `fang` + cobra for commands.
- SQL lives in `internal/store/queries/*.sql`; run `go tool sqlc generate`
  after changing queries or migrations, never edit `internal/store/db`.
  FTS5 queries are hand-written in `internal/store/search.go`.
- Schema changes are new goose migrations in `internal/store/migrations/`
  (embedded and applied on open); keep `sqlc.yaml`'s schema list in sync.
- Layering: `cli`, `tui`, `mcpserver` → `catalog` → `store`. Adapters never
  use `store` directly.

## Working safely

- The user's real catalog lives at `~/.local/share/bookshelf/bookshelf.db`.
  When testing by hand, always use a scratch database:
  `BOOKSHELF_DB=/tmp/scratch.db go run ./cmd/bookshelf …`.
- `go test ./...` must pass; tests use temporary databases.

## Intake

Adding books happens in sessions in this repo, through the `bookshelf` MCP
server in write mode (`.mcp.json`) and the skills in `.claude/skills/`
(`add-book-from-url`, `add-book-from-pdf`, `add-book-from-photo`); curation
with `retag-library`, non-obvious links between books with
`suggest-relations`, study plans with `learning-path`. Always confirm with the
user before writing to the catalog.

## Reading notes

The user dictates or types reflections while reading, in Spanish or English.
Use the `reading-notes` skill: keep their words and language in the note
(`add_note` `text`, `lang`), add an English rendering in `text_en` when it is
not English, and never translate or summarize the original. Notes and quiz
answers are the only places where non-English text belongs in the database.
Review questions use the `quiz` skill.

## Digital books (PDFs)

PDFs live in `~/Books` (`pdf_root` in `~/.config/bookshelf/config.toml`), a
flat or per-publisher folder; the catalog, not the folder layout, says what is
processed. Flow when the user drops new PDFs there:

1. `bookshelf scan` (or the `scan_library` tool): lists new, moved and missing
   files and copies not indexed. Nothing is written.
2. Add each new PDF with `add-book-from-pdf`, attaching it to the existing
   physical entry when the book is already catalogued. Store `file_path`
   relative to `pdf_root` and set `page_offset`. Confirm with the user first.
3. `bookshelf index-pages` extracts the text (needs `pdftotext`, `brew install
   poppler`) into the page-level FTS index (`pdf_pages_fts`, separate from
   `search_fts`); unchanged files are skipped by SHA-256.
4. Use `search --pages` / `search_pages` to find where something is discussed,
   then read only those pages. Page text is never embedded.

Tests must not need `pdftotext`: use `Service.SetPDFExtractor` with a fake.

## Releasing a change

After the PR is merged and `main` is up to date: bump the version with a new
annotated tag (`git tag -a vX.Y.Z -m "…"`; minor for features, patch for
fixes, the Makefile builds the version from `git describe`), push it
(`git push origin vX.Y.Z`), then `make install`. That runs the tests, installs
the binary and restarts the web UI service (`bookshelf service install`).
Verify with `bookshelf --version` and `bookshelf service status`.

## Papers

Scientific papers are catalog entries with a `paper` object; their PDFs live in
`~/Papers` (`papers_root`), added with the `add-paper` skill.

## Web UI

`web/static` is embedded in the binary: after editing it, `go install
./cmd/bookshelf` and restart `bookshelf serve` (use a scratch database).
