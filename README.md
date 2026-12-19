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
go install ./cmd/bookshelf     # or: make install (also restarts the background web UI)
```

The database lives at `~/.local/share/bookshelf/bookshelf.db` by default.
Override it with `--db`, `BOOKSHELF_DB`, or `db_path` in
`~/.config/bookshelf/config.toml`.

## Use

```sh
bookshelf                        # browse the library (TUI)
bookshelf search hilbert space   # search titles and tables of contents (words + meaning)
bookshelf list --area mathematics --level introductory
bookshelf show 9783031410253 --toc
bookshelf add --isbn 9783031410253   # form pre-filled from Open Library / Google Books
bookshelf topics                 # topic tree with book counts
bookshelf serve --open           # web UI: library, book pages, topic graph
bookshelf read 258b4b1d          # log that you are reading it (want, finished…)
bookshelf notes add 258b4b1d --entry 4.11 "Giry monad: see also Panangaden"
bookshelf pdf 258b4b1d 4.11      # where that section is in your PDF copy
bookshelf backup                 # snapshot next to the database
bookshelf export -o bookshelf.json
```

Every read command accepts `--json`. Run `bookshelf --help` for everything.

### Web UI

`bookshelf serve --open` starts a read-only web UI on http://127.0.0.1:7878:
the library with covers and filters, a page per book (TOC, notes, related
books and a graph of its connections), the whole library as a graph of books
joined by their topics or by topic similarity, and your reading log. Covers
are downloaded once from Open Library and cached locally; `--no-covers` keeps
everything offline.

To keep the web UI always available on macOS, `bookshelf service install` runs
it as a LaunchAgent (starts at login, restarts if it dies; log in
`~/Library/Logs/bookshelf/serve.log`). `make install` builds with the version
from the latest git tag, installs the binary and restarts the service, so each
new version is one command. `bookshelf service status|uninstall` manage it.

### Semantic search

Search matches words by default. To also match by meaning, install
[Ollama](https://ollama.com), then:

```sh
ollama pull nomic-embed-text
bookshelf embed                  # run again after adding books; only changes are embedded
```

### Configuration

`~/.config/bookshelf/config.toml`:

```toml
db_path     = "~/.local/share/bookshelf/bookshelf.db"
embed_model = "nomic-embed-text"   # "off" disables semantic search
pdf_root    = "~/Books"            # relative PDF paths are resolved against it
```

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

Claude then searches your library when a topic comes up, plans learning
paths at chapter level from the books you own (`learning-path` skill), opens
just the pages of a chapter in your PDFs, and records what you read and your
notes when you ask. In this repository, `retag-library` reviews the topics
and `add-book-from-photo` catalogues a shelf from a photo.

## Develop

```sh
go test ./...
go tool sqlc generate   # after changing internal/store/queries or migrations
BOOKSHELF_DB=/tmp/scratch.db go run ./cmd/bookshelf …   # never test on the real catalog
```

## License

[MIT](LICENSE)
