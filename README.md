# bookshelf

A catalog of the books you own — physical and digital — with their tables of
contents, built to be read by Claude. Claude helps you add books (from a
publisher link, an ISBN or a PDF) and can consult the catalog from any
session through MCP, so it can point you to the chapters you already own and
build learning paths from them.

See [DESIGN.md](DESIGN.md) for the full design.

## Install

Requires Go 1.27+.

```sh
go install ./cmd/bookshelf
```

The database lives at `~/.local/share/bookshelf/bookshelf.db` by default.
Override it with `--db`, `BOOKSHELF_DB`, or `db_path` in
`~/.config/bookshelf/config.toml`.

## Use

```sh
bookshelf                        # browse the library (TUI)
bookshelf search hilbert space   # full-text search, including tables of contents
bookshelf list --area mathematics --level introductory
bookshelf show 9783031410253 --toc
bookshelf add --isbn 9783031410253   # form pre-filled from Open Library / Google Books
bookshelf topics                 # topic tree with book counts
bookshelf backup                 # snapshot next to the database
bookshelf export -o bookshelf.json
```

Every read command accepts `--json`. Run `bookshelf --help` for everything.

## With Claude

**Adding books.** Open Claude Code in this repository. The project's
`.mcp.json` starts the MCP server in write mode, and the skills in
`.claude/skills/` take over when you paste a link, an ISBN or a PDF:

> Add this one: https://link.springer.com/book/10.1007/978-3-031-41026-0

Claude extracts the metadata and TOC, classifies the book against your
topics, shows a summary and writes it once you confirm.

**Everywhere else.** Register the server read-only for all your sessions:

```sh
claude mcp add --scope user bookshelf -- bookshelf mcp
```

Claude then searches your library when a topic comes up and can plan
learning paths at chapter level from the books you own.

## Develop

```sh
go test ./...
go tool sqlc generate   # after changing internal/store/queries or migrations
BOOKSHELF_DB=/tmp/scratch.db go run ./cmd/bookshelf …   # never test on the real catalog
```
