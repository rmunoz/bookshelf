# bookshelf

A personal catalog of the books you own — physical and digital — built to be
read by Claude as much as by you. Every book keeps its metadata, topics and
full table of contents, so Claude can tell you *which chapters you already
own* for whatever you want to learn, and you can add a new book by pasting a
link.

Go CLI/TUI, web UI and MCP server over one SQLite file. Everything runs
locally. See [DESIGN.md](DESIGN.md) for the design.

![A tour of the bookshelf web UI](docs/screenshots/tour.gif)

<details>
<summary>Screenshots one by one</summary>

**The library, filtered by area and topic**

![The library, filtered by area and topic](docs/screenshots/library.png)

**A year of activity and a quiz due**

![A year of activity and a quiz due](docs/screenshots/reading.png)

**A book: contents, progress and links to other books**

![A book: contents, progress and links to other books](docs/screenshots/book.png)

**Past quizzes: questions, answers and feedback**

![Past quizzes: questions, answers and feedback](docs/screenshots/quiz.png)

**A learning path through owned books**

![A learning path through owned books](docs/screenshots/path.png)

**The library as a graph**

![The library as a graph](docs/screenshots/graph.png)

**Search in chapters and in the text of PDFs**

![Search in chapters and in the text of PDFs](docs/screenshots/search.png)

**A search hit opened in the PDF**

![A search hit opened in the PDF](docs/screenshots/pdf.png)

The library is a demo with made-up reading data; the PDF is NIST's
[FIPS 203](https://doi.org/10.6028/NIST.FIPS.203), in the public domain.
`scripts/demo/screenshots.sh` rebuilds these images.

</details>

## What it does

- **Catalog with real tables of contents.** Books (one per edition) with
  authors, series, ISBNs, an area, hierarchical topics (one primary), a level
  (introductory → reference), prerequisites, and a TOC nested down to sections
  with page numbers. Each book can have several copies: physical, PDF, EPUB.
- **Near-zero manual entry.** In a Claude Code session in this repository,
  paste a publisher link, an ISBN, a PDF or a photo of a shelf; skills extract
  the metadata and TOC, classify the book against your existing topics, show a
  summary and write it only after you confirm. Springer and Cambridge front
  matter (the only source of section-level TOCs) is read for you.
- **Search that understands what you mean.** Full-text search over titles,
  authors, topics and every TOC entry, combined with semantic search through
  local [Ollama](https://ollama.com) embeddings, so "how do I think about
  curvature of a surface" finds the right chapters. Hits come back compact; you
  drill down to metadata and TOC only for the books that matter.
- **Available in every Claude session.** Registered as an MCP server, the
  catalog lets Claude mention relevant books ("you own X; chapter 4 covers
  this") whenever a technical topic comes up, without loading the library into
  context.
- **Learning paths from what you own.** Chapter-level study plans ordered by
  prerequisites, aware of what you have already read, with the gaps no owned
  book covers called out. Saved paths keep your progress.
- **Reading progress.** Mark chapters and sections as done or skipped and see
  how far you are in each book; learning paths share the same record. Exercise
  sections ("Exercises", "Problems") never hold a chapter open.
- **Follow-ups.** What you said in your notes you wanted to come back to, with
  the chapter you own that covers it; Claude asks about it when you get there.
- **Review questions.** A week after you finish a chapter, and then about one
  and three months later, say "quiz me": a few questions built from your notes,
  with feedback. Your answers and the feedback are kept to look back at.
- **Activity grid.** A year of days on the Reading page, shaded by what you
  finished, wrote and answered.
- **Scientific papers.** Listed apart from books, but searched, indexed,
  annotated and placed in learning paths like them.
- **Wish list.** Books you may buy, by priority, kept out of your library until
  you mark them bought, and ranked for you when a sale comes up.
- **Open the right pages of a PDF.** Claude maps a chapter or section to page
  numbers in your PDF copy and reads just those pages.
- **Reading log and notes.** Mark books as want, reading, finished, abandoned
  or reference, with dates and ratings, and attach notes to a book or to one of
  its chapters. Usage is stored apart from the catalog and never modifies it.
  Notes keep your own words in the language you wrote them (Spanish or
  English, dictated or typed) plus an English rendering for search; search
  finds them next to books and chapters.
- **Curation.** A retagging skill merges near-duplicate topics, splits
  overloaded ones, fixes parents and levels, and clears review flags. Book
  relations (prerequisite, follow-up, companion, alternative, new edition) are
  kept deliberately sparse; the `suggest-relations` skill proposes non-obvious
  ones, chapter to chapter, for you to approve. A linked chapter is marked on the
  book page, and Claude mentions the connection when you get to it.
- **Three ways to browse.** A terminal UI, a read-only web UI (library with
  covers and filters, book pages, a graph of books joined by topics or by
  similarity, search, reading log, learning paths, papers, wish list) and a CLI where every read command takes
  `--json`.
- **Yours to keep.** A single SQLite file with consistent backups, a daily copy
  to Proton Drive and a diff-friendly JSON export/import.

## Install

Requires Go 1.27+.

```sh
go install ./cmd/bookshelf     # or: make install (tests, installs and restarts the web UI service)
```

The database lives at `~/.local/share/bookshelf/bookshelf.db` by default.
Override it with `--db`, `BOOKSHELF_DB`, or `db_path` in
`~/.config/bookshelf/config.toml`.

## Use

```sh
bookshelf                        # browse the library (TUI)
bookshelf search hilbert space   # titles, authors, topics and TOCs (words + meaning)
bookshelf list --area mathematics --level introductory
bookshelf list --sort added -n 10   # the latest arrivals
bookshelf review                 # books flagged for review and what they miss
bookshelf show 9783031410253 --toc
bookshelf add --isbn 9783031410253   # form pre-filled from Open Library / Google Books
bookshelf edit 258b4b1d          # edit a book document in $EDITOR
bookshelf relate 258b4b1d companion 4f2c91aa
bookshelf topics                 # topic tree with book counts
bookshelf read 258b4b1d          # log that you are reading it (want, finished…)
bookshelf reading                # your reading log
bookshelf notes add 258b4b1d --entry 4.11 "Giry monad: see also Panangaden"
bookshelf notes add 258b4b1d --entry 4.11 --lang es --source voice --page 212 \
  --en "The Giry monad surprised me." "La mónada de Giry me sorprendió."
bookshelf progress 258b4b1d 3 4.1   # mark a chapter and a section as done
bookshelf progress 258b4b1d      # how far you are
bookshelf followups              # what you wanted to come back to (done, drop)
bookshelf quizzes                # chapters to be quizzed on again (drop)
bookshelf path                   # saved learning paths (show, done, undone)
bookshelf papers                 # the scientific papers
bookshelf wishlist               # books you may buy (bought <book> when you do)
bookshelf pdf 258b4b1d 4.11      # where that section is in your PDF copy
bookshelf scan                   # PDFs in ~/Books and ~/Papers the catalog does not know yet
bookshelf index-pages            # index the text of your PDFs, page by page
bookshelf search --pages "zero knowledge"   # which pages of your PDFs discuss it
bookshelf stats                  # catalog statistics
bookshelf serve --open           # web UI
bookshelf backup                 # snapshot next to the database (--remote: Proton Drive)
bookshelf export -o bookshelf.json   # and `bookshelf import` to restore
```

In the terminal UI, `o` switches between title and recently added order and
`r` shows only the books to review.

Books are referenced by full ID, short ID (last 8 characters) or ISBN. Run
`bookshelf --help` for everything.

### Web UI

`bookshelf serve --open` starts a read-only web UI on http://127.0.0.1:7878.
It opens on the library, with covers and filters (area, topic, level,
format). The **Reading** page has each book in progress with how far you got,
the next section and your latest notes, followed by the rest of the reading
log. On top are the activity of the last year and the oldest quiz that is due.
There is also a page per
book (a graph of its connections, TOC, chapter links, related books and your
foldable notes and past quizzes), search, the
whole library as a graph of books joined by their topics or by topic
similarity, learning paths with their progress, papers,
the wish list and the review queue. The library sorts by title or by what was
added most recently (a wished book counts from when you bought it). Covers are downloaded once from Open Library
and cached locally; `--no-covers` keeps everything offline.

To keep it always available on macOS, `bookshelf service install` runs it as a
LaunchAgent (starts at login, restarts if it dies; log in
`~/Library/Logs/bookshelf/serve.log`). `make install` builds with the version
from the latest git tag, installs the binary and restarts the service, so each
new version is one command. `bookshelf service status|uninstall` manage it.

### Backup to Proton Drive

With the [proton-drive CLI](https://proton.me/drive/download) installed and
logged in (`proton-drive auth login`):

```sh
bookshelf backup --remote                     # back up now
bookshelf backup schedule install --at 13:00  # and every day
bookshelf backup schedule status              # last successful backup
```

It uploads the database (compressed), `config.toml`, `~/Books` and `~/Papers`
to `/my-files/Bookshelf` (`backup_dir` in `config.toml`). Proton Drive encrypts
it end to end. Only the latest database snapshot is kept; unchanged PDFs are
skipped and PDFs deleted locally stay there. A scheduled run that fails shows a
macOS notification (log: `~/Library/Logs/bookshelf/backup.log`). An empty or
much smaller catalog is not uploaded unless you pass `--force`.

To restore on a new Mac, install bookshelf and the CLI, log in, and then, with
no bookshelf program running (the timestamp is in the listing):

```sh
proton-drive filesystem list /my-files/Bookshelf
mkdir ~/bookshelf-restore
proton-drive filesystem download /my-files/Bookshelf ~/bookshelf-restore
mkdir -p ~/.local/share/bookshelf ~/.config/bookshelf
gunzip -c ~/bookshelf-restore/Bookshelf/bookshelf-*.db.gz > ~/.local/share/bookshelf/bookshelf.db
cp ~/bookshelf-restore/Bookshelf/config.toml ~/.config/bookshelf/
mv ~/bookshelf-restore/Bookshelf/Books ~/bookshelf-restore/Bookshelf/Papers ~/
```

### Semantic search

Search matches words by default. To also match by meaning, install Ollama,
then:

```sh
ollama pull nomic-embed-text
bookshelf embed                  # only new or changed items are embedded
```

Run `bookshelf embed` again after adding books (the intake and retagging
skills do it for you). Without Ollama, text search keeps working.

### Your PDFs

Keep your digital books in one local folder (`~/Books`) and point `pdf_root`
at it; copies then store paths relative to it (`"file_path": "crypto/vol1.pdf"`).

- `bookshelf scan` compares the folder with the catalog: new PDFs, files that
  moved (matched by content) or went missing, and copies not indexed yet.
  Nothing is written. Claude uses the same check (`scan_library`) at the start
  of an intake session to find what to add with `add-book-from-pdf`.
- `bookshelf index-pages` extracts the text of every PDF copy with `pdftotext`
  (`brew install poppler`) into a page-level full-text index, kept in its own
  table and local to your database. Only new or changed files (by SHA-256) are
  processed; 100 books take a few minutes the first time. No model or network
  is involved.
- `bookshelf search --pages "discrete logarithm"` (MCP: `search_pages`) lists the
  pages that match, with the PDF page, the printed page and the section it
  falls in, so Claude can read just those pages. Printed pages and sections
  need the copy's `page_offset` and TOC.

The web UI shows the same page matches under the search results ("In the text
of your PDFs"), and each one opens the PDF in the browser's own viewer at that
page. `bookshelf serve` streams the file registered on the book's PDF copy
(`/api/books/{ref}/pdf`, with Range requests); the server only listens on
127.0.0.1 and never serves any other path.

PDFs without a text layer (scans) are flagged by `index-pages` and stay
unsearchable until OCRed.

### Papers

A paper is a catalog entry with its venue and DOI, arXiv or ePrint identifiers.
Keep the PDFs in `~/Papers` (`papers_root`); `bookshelf scan` checks that folder
too. Give the `add-paper` skill a PDF or a link. `bookshelf papers` lists them,
and search covers them along with books.

### Wish list

A wished book is a catalog entry with no copies, so search, lists and counts
leave it out. Add one by asking Claude (the `wishlist` skill, which can also
rank the list during a sale), and see it with `bookshelf wishlist
[--publisher springer]`. `bookshelf wishlist bought <book>` moves it to your
library.

### Configuration

`~/.config/bookshelf/config.toml`:

```toml
db_path     = "~/.local/share/bookshelf/bookshelf.db"
embed_model = "nomic-embed-text"   # "off" disables semantic search
pdf_root    = "~/Books"            # relative PDF paths are resolved against it
papers_root = "~/Papers"           # PDFs of scientific papers
backup_dir  = "/my-files/Bookshelf"  # Proton Drive folder of the remote backup
# proton_drive = "/path/to/proton-drive"   # if it is not in PATH
```

## With Claude

**Adding books.** Open Claude Code in this repository. The project's
`.mcp.json` starts the MCP server in write mode, and the skills in
`.claude/skills/` take over when you share something to catalog:

| Skill | You give it |
|---|---|
| `add-book-from-url` | A publisher or store link, or a bare ISBN |
| `add-book-from-pdf` | A PDF of the book, or just its front matter / contents pages |
| `add-book-from-photo` | A cover, copyright page or a shelf of spines |
| `add-paper` | A paper's PDF, DOI, arXiv or ePrint link |

> Add this one: https://link.springer.com/book/10.1007/978-3-031-41026-0

Claude extracts the metadata and TOC, checks for duplicates, classifies the
book against your topics, shows a summary and writes it once you confirm.
Intake assumes a physical copy unless you say otherwise.

**Curating and studying.** `retag-library` reviews the taxonomy and book
classification. `suggest-relations` proposes links between chapters of different
books. `learning-path` builds a chapter-level study plan from your
books, and works in any session where the MCP server is registered.
`reading-notes` turns a dictation into a note, `reading-progress` records what
you finished, `quiz` asks you about chapters you read, and `wishlist` keeps the books you may buy.

**Everywhere else.** Register the server read-only for all your sessions:

```sh
claude mcp add --scope user bookshelf -- bookshelf mcp
```

Read tools: `search`, `get_book`, `get_toc`, `browse`, `list_taxonomy`,
`related_books`, `locate_in_pdf`, `search_pages`, `scan_library`, `reading_log`,
`get_notes`, `learning_paths`, `book_progress`, `review_queue`, `follow_ups`, `quizzes`. Usage tools
`log_reading`, `add_note`, `add_follow_ups`, `update_follow_up`,
`schedule_quiz`, `record_quiz`,
`save_learning_path`, `mark_progress` and `mark_path_progress` record what you read, think and plan, only when you ask.
Write tools — `lookup_isbn`, `add_book`, `update_book`, `manage_topics`,
`relate_books` — need `bookshelf mcp --write`, which this repository's
`.mcp.json` enables.

## Develop

```sh
go test ./...
go tool sqlc generate   # after changing internal/store/queries or migrations
BOOKSHELF_DB=/tmp/scratch.db go run ./cmd/bookshelf …   # never test on the real catalog
```

Layering: `cli`, `tui`, `httpapi` and `mcpserver` go through `catalog`, never
`store` directly. The web UI in `web/static` is embedded in
the binary: after editing it, reinstall and restart `bookshelf serve`.

## License

[MIT](LICENSE)
