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
with `retag-library`, study plans with `learning-path`. Always confirm with the
user before writing to the catalog.

## Web UI

`web/static` is embedded in the binary: after editing it, `go install
./cmd/bookshelf` and restart `bookshelf serve` (use a scratch database).
