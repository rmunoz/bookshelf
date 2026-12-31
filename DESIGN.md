# bookshelf — Design

> Status: 2026-12-31 · phases 1–5 implemented (v0.17); 1.0 after a period of real
> use without surprises

`bookshelf` is a personal catalog of the books I own, physical and digital. It is
built so that Claude can read the catalog from any session (via MCP), help add
books with almost no manual typing (via skills), and design learning paths at
chapter granularity using the tables of contents of the books I already have.

---

## 1. Goals and non-goals

### Goals

- Keep a reliable catalog of ~500 books (growing every month): metadata,
  authors, topics and — for technical books — the full table of contents.
- **Near-zero manual entry.** Claude extracts metadata and TOCs from a
  publisher URL, a PDF or an ISBN; I only fill gaps Claude flags.
- **Available everywhere.** Any Claude session can query the catalog through
  an MCP server and remind me of relevant books ("you own X, chapter 4 covers
  this").
- **Learning paths at chapter level**, built only from what I own, with
  explicit gaps ("nothing in your library covers Y; consider Z").
- **Context-efficient retrieval.** The catalog never needs to be loaded into
  context in full: search returns compact hits, details are fetched on demand.
- A clean core shared by the CLI, the TUI, the MCP server and the read-only
  web UI.

### Non-goals (for now)

- Physical location of books.
- Multi-user, sync or hosting. It is a local, single-user tool.
- Manual data entry UX beyond basic forms — entry happens with Claude.

### Conventions

- **Everything is in English**: code, identifiers, comments, docs, CLI output,
  skills, MCP tool descriptions, and catalog data (topic names, descriptions).
- Latest Go (1.27), idiomatic, standard library first.
- IDs are **UUIDv7** from the standard library `uuid` package.

---

## 2. Domain model

```
            ┌────────┐ 1     * ┌──────────┐
            │ areas  │────────<│  topics  │──┐ parent (tree)
            └────────┘         └──────────┘<─┘
                 │1                 │*
                 │                  │
                 │*                 │*
┌──────────┐ *  ┌────────┐ *   ┌──────────────┐
│ authors  │───<│ books  │>────│ book_topics  │
└──────────┘    └────────┘     └──────────────┘
  (book_authors)  │ │ │ │
                  │ │ │ └──< book_relations >── books
                  │ │ └────< toc_entries (tree)
                  │ └──────< copies (physical | pdf | epub)
                  └────────> series
```

| Concept | Meaning |
|---|---|
| **Book** | One edition of a work (ISBN level). "Linear Algebra Done Right, 4th ed." |
| **Copy** | Something I own of that book: a physical copy and/or a PDF/EPUB file. A book can have both. |
| **Area** | Closed, small set of top-level fields: Mathematics, Computer Science, Physics, Philosophy, Fiction… Exactly one per book. |
| **Topic** | Controlled vocabulary, hierarchical, scoped to an area: Mathematics → Analysis → Functional Analysis. Books have many topics, one of them primary. |
| **TOC entry** | One node of the table of contents (part, chapter, section…), ordered, with optional page numbers. |
| **Book relation** | Typed edge between two books: prerequisite, follow-up, companion, alternative, new edition, optionally linking chapters. Powers learning paths, related books and the graph. |
| **Series** | For fiction mostly: name plus position of each book. |

Topics are only created deliberately (by Claude during intake or retagging, or
by me). Intake must use existing topics or explicitly propose new ones; this
keeps the vocabulary clean and makes retagging sessions tractable.

### Ownership vs. usage

The catalog (what I own) is kept strictly apart from usage data (what I read,
what I think). Usage tables (readings, notes, progress, learning paths,
follow-ups, reviews) reference books and TOC entries but never modify catalog
tables. They are in backups, not in export/import.

---

## 3. Storage

- **SQLite** is the source of truth, via `modernc.org/sqlite` (pure Go, no cgo,
  FTS5 included).
- Connection pragmas: `journal_mode=WAL`, `foreign_keys=ON`,
  `busy_timeout=5000`, `synchronous=NORMAL`.
- **Migrations**: `pressly/goose` with SQL files embedded via `embed`, applied
  automatically on open.
- **Queries**: `sqlc` generates typed Go code from `.sql` query files. Anything
  sqlc cannot parse (FTS5 `MATCH` and `bm25()` are likely candidates) lives in a
  small hand-written file in the same package, with the same style.

### Database location

Resolved in this order:

1. `--db <path>` flag
2. `BOOKSHELF_DB` environment variable
3. `db_path` in `$XDG_CONFIG_HOME/bookshelf/config.toml` (default `~/.config/bookshelf/config.toml`)
4. Default: `$XDG_DATA_HOME/bookshelf/bookshelf.db` (default `~/.local/share/bookshelf/bookshelf.db`)

### Backups and export

- `bookshelf backup [dest]` — consistent snapshot with `VACUUM INTO`, timestamped
  file name by default.
- `bookshelf export` — the whole catalog as JSON (one array of book documents,
  plus areas and topics). Diff-friendly, so it can be committed to a git repo.
- `bookshelf import` — inverse of export; idempotent by book ID.
- `bookshelf backup --remote` — snapshot, `config.toml` and PDF folders to
  Proton Drive through its CLI (`internal/remote`), daily with
  `bookshelf backup schedule`. No extra encryption: Proton Drive is already
  end-to-end encrypted, and a key kept on the laptop would be lost with it.
  One snapshot is kept, under a new name each time, because revisions of one
  file all count against the quota.

### IDs

Primary keys are UUIDv7 (`uuid.NewV7()`), stored as canonical `TEXT`: readable
from the `sqlite3` shell, time-ordered, and stable across export/import. The
standard library `uuid.UUID` implements `encoding.TextMarshaler` but not
`database/sql` interfaces, so `internal/store/dbtype` defines a thin `UUID`
type that adds `Scan`/`Value`, wired into sqlc through type overrides.

Timestamps are stored as `DATETIME` (RFC 3339 in UTC), set by the application.

---

## 4. Schema

The goose migrations in `internal/store/migrations/` are the source of truth;
they are embedded and applied on open.

| Migration | Adds |
|---|---|
| 00001–00003 | catalog, `search_fts`, seeded areas |
| 00004 | `readings`, `notes` |
| 00005 | `embeddings` |
| 00006–00008 | page offset of PDF copies, PDF page index |
| 00009–00010 | notes in their language, `notes_fts` |
| 00011 | learning paths |
| 00012–00013 | wish list, papers |
| 00014 | `progress` |
| 00015–00016 | date a book was added, chapter links |
| 00017 | `follow_ups` |
| 00018 | `reviews`, `review_sessions`, `review_answers` |
| 00019 | `progress_log`: the day each part was finished |

The core of the catalog, as first created and later extended:

```sql
-- 00001_catalog.sql

CREATE TABLE areas (
    id          TEXT PRIMARY KEY,             -- UUIDv7
    slug        TEXT NOT NULL UNIQUE,         -- 'mathematics'
    name        TEXT NOT NULL,                -- 'Mathematics'
    description TEXT,
    created_at  DATETIME NOT NULL
);

CREATE TABLE topics (
    id          TEXT PRIMARY KEY,
    area_id     TEXT NOT NULL REFERENCES areas(id),
    parent_id   TEXT REFERENCES topics(id),   -- NULL = top-level within the area
    slug        TEXT NOT NULL UNIQUE,         -- 'functional-analysis'
    name        TEXT NOT NULL,                -- 'Functional Analysis'
    description TEXT,                         -- scope note, helps consistent tagging
    created_at  DATETIME NOT NULL,
    updated_at  DATETIME NOT NULL
);
CREATE INDEX topics_area_idx   ON topics(area_id);
CREATE INDEX topics_parent_idx ON topics(parent_id);

CREATE TABLE series (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    created_at DATETIME NOT NULL
);

CREATE TABLE books (
    id              TEXT PRIMARY KEY,
    title           TEXT NOT NULL,
    subtitle        TEXT,
    area_id         TEXT NOT NULL REFERENCES areas(id),
    publisher       TEXT,
    published_year  INTEGER,
    edition         TEXT,                     -- '4th'
    isbn13          TEXT UNIQUE,
    isbn10          TEXT,
    language        TEXT NOT NULL DEFAULT 'en', -- BCP 47
    page_count      INTEGER,
    level           TEXT CHECK (level IN ('introductory', 'intermediate', 'advanced', 'reference')),
    description     TEXT,                     -- short summary, in our own words
    prerequisites   TEXT,                     -- free text: "single-variable calculus, proofs"
    series_id       TEXT REFERENCES series(id),
    series_position REAL,                     -- REAL allows 2.5 novellas
    source_url      TEXT,                     -- where metadata was extracted from
    needs_review    INTEGER NOT NULL DEFAULT 0 CHECK (needs_review IN (0, 1)),
    review_notes    TEXT,                     -- what Claude was unsure about
    added_at        DATETIME,                 -- entered the library (reset when a wish is bought)
    created_at      DATETIME NOT NULL,
    updated_at      DATETIME NOT NULL
);
CREATE INDEX books_area_idx   ON books(area_id);
CREATE INDEX books_series_idx ON books(series_id);

CREATE TABLE authors (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,                 -- 'Sheldon Axler'
    sort_name  TEXT NOT NULL,                 -- 'Axler, Sheldon'
    created_at DATETIME NOT NULL,
    UNIQUE (name)
);

CREATE TABLE book_authors (
    book_id   TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    author_id TEXT NOT NULL REFERENCES authors(id),
    role      TEXT NOT NULL DEFAULT 'author' CHECK (role IN ('author', 'editor', 'translator')),
    position  INTEGER NOT NULL,               -- order on the cover
    PRIMARY KEY (book_id, author_id, role)
);
CREATE INDEX book_authors_author_idx ON book_authors(author_id);

CREATE TABLE book_topics (
    book_id    TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    topic_id   TEXT NOT NULL REFERENCES topics(id),
    is_primary INTEGER NOT NULL DEFAULT 0 CHECK (is_primary IN (0, 1)),
    PRIMARY KEY (book_id, topic_id)
);
CREATE INDEX book_topics_topic_idx ON book_topics(topic_id);
CREATE UNIQUE INDEX book_topics_one_primary ON book_topics(book_id) WHERE is_primary = 1;

CREATE TABLE copies (
    id          TEXT PRIMARY KEY,
    book_id     TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    format      TEXT NOT NULL CHECK (format IN ('physical', 'pdf', 'epub', 'other')),
    file_path   TEXT,                         -- local path for digital copies
    url         TEXT,                         -- e.g. SpringerLink page
    acquired_on DATE,
    notes       TEXT,
    created_at  DATETIME NOT NULL
);
CREATE INDEX copies_book_idx ON copies(book_id);

CREATE TABLE toc_entries (
    id         TEXT PRIMARY KEY,
    book_id    TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    parent_id  TEXT REFERENCES toc_entries(id) ON DELETE CASCADE,
    ordinal    INTEGER NOT NULL,              -- pre-order index within the book: ORDER BY ordinal renders the tree
    depth      INTEGER NOT NULL,              -- 0 = part/chapter top level
    kind       TEXT NOT NULL DEFAULT 'section'
               CHECK (kind IN ('part', 'chapter', 'section', 'appendix', 'front', 'back')),
    label      TEXT,                          -- '3', '3.2', 'A', 'II'
    title      TEXT NOT NULL,
    page_start INTEGER,
    page_end   INTEGER,
    UNIQUE (book_id, ordinal)
);
CREATE INDEX toc_entries_parent_idx ON toc_entries(parent_id);

CREATE TABLE book_relations (
    from_book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    to_book_id   TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN (
                     'prerequisite',  -- from should be read before to
                     'follow_up',     -- to continues where from ends
                     'companion',     -- read side by side (e.g. exercises, solutions)
                     'alternative',   -- covers similar ground at a similar level
                     'new_edition'    -- to is a newer edition of from
                 )),
    note         TEXT,
    created_at   DATETIME NOT NULL,
    PRIMARY KEY (from_book_id, to_book_id, kind),
    CHECK (from_book_id <> to_book_id)
);
CREATE INDEX book_relations_to_idx ON book_relations(to_book_id);

-- Chapter links (00016): the chapters of a relation that connect, each with its
-- own note. An empty entry is the whole book or paper. Part of the book
-- document (`relations[].links`), so export/import keep them.
CREATE TABLE relation_links (
    from_book_id TEXT NOT NULL,
    to_book_id   TEXT NOT NULL,
    kind         TEXT NOT NULL,
    from_entry   TEXT NOT NULL DEFAULT '',
    to_entry     TEXT NOT NULL DEFAULT '',
    note         TEXT NOT NULL,
    created_at   DATETIME NOT NULL,
    PRIMARY KEY (from_book_id, to_book_id, kind, from_entry, to_entry),
    FOREIGN KEY (from_book_id, to_book_id, kind)
        REFERENCES book_relations (from_book_id, to_book_id, kind) ON DELETE CASCADE
);

-- Full-text index. Maintained by the application (see §6), not by triggers:
-- every catalog write re-indexes the affected book inside the same transaction.
CREATE VIRTUAL TABLE search_fts USING fts5(
    book_id      UNINDEXED,
    toc_entry_id UNINDEXED,                   -- NULL for the book-level row
    title,                                    -- book title+subtitle, or TOC entry title
    body,                                     -- book row: authors, topics, description; TOC row: book title + ancestor titles
    tokenize = 'porter unicode61 remove_diacritics 2'
);
```

### Selected later migrations

```sql
-- 00004 usage, kept apart from the catalog
CREATE TABLE readings (
    id          TEXT PRIMARY KEY,             -- UUIDv7: newest pass = highest id
    book_id     TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    status      TEXT NOT NULL CHECK (status IN ('want', 'reading', 'finished', 'abandoned', 'reference')),
    started_on  TEXT, finished_on TEXT,       -- YYYY-MM-DD or YYYY-MM
    rating      INTEGER CHECK (rating BETWEEN 1 AND 5),
    created_at  DATETIME NOT NULL, updated_at DATETIME NOT NULL
);
CREATE TABLE notes (
    id           TEXT PRIMARY KEY,
    book_id      TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    toc_entry_id TEXT,                        -- no FK: saving a book rewrites TOC rows, keeping ids
    body         TEXT NOT NULL,
    created_at   DATETIME NOT NULL, updated_at DATETIME NOT NULL
);

-- 00005 semantic search
CREATE TABLE embeddings (
    item_id      TEXT PRIMARY KEY,            -- book id (whole-book vector) or TOC entry id
    book_id      TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    toc_entry_id TEXT,                        -- NULL for the book vector
    model        TEXT NOT NULL,               -- 'nomic-embed-text'
    dims         INTEGER NOT NULL,
    content_hash TEXT NOT NULL,               -- re-embed only when the text or model changes
    vector       BLOB NOT NULL,               -- little-endian float32[dims], L2-normalized
    updated_at   DATETIME NOT NULL
);

-- 00006 PDF pages: PDF page = printed page + page_offset (NULL = unknown)
ALTER TABLE copies ADD COLUMN page_offset INTEGER;

-- 00009 notes in the user's own language, and note vectors
ALTER TABLE notes ADD COLUMN lang    TEXT NOT NULL DEFAULT 'en';     -- ISO 639-1 of body
ALTER TABLE notes ADD COLUMN body_en TEXT;                           -- English rendering, NULL when lang = 'en'
ALTER TABLE notes ADD COLUMN source  TEXT NOT NULL DEFAULT 'typed';  -- typed | voice | other
ALTER TABLE notes ADD COLUMN page    INTEGER;                        -- printed page
ALTER TABLE embeddings ADD COLUMN note_id TEXT;                      -- set for note vectors
```

```sql
-- 00007 / 00008 PDF page index (kept apart from the catalog index)
CREATE TABLE pdf_index (                      -- state of a book's page index
    book_id    TEXT PRIMARY KEY REFERENCES books(id) ON DELETE CASCADE,
    file_hash  TEXT NOT NULL,                 -- SHA-256: re-extract only when the file changes
    file_size  INTEGER NOT NULL,
    pages      INTEGER NOT NULL,
    chars      INTEGER NOT NULL,              -- near zero = scanned PDF without text
    indexed_at DATETIME NOT NULL
);
CREATE VIRTUAL TABLE pdf_pages_fts USING fts5(  -- one row per page with text
    book_id UNINDEXED, page UNINDEXED, text,
    tokenize = 'porter unicode61 remove_diacritics 2'
);
```

The index is keyed by book, not by copy: saving a book rewrites its copies.
Rows of deleted books are purged on the next `index-pages`.

```sql
-- 00010 notes full-text index (hand-written, kept in sync by triggers)
CREATE VIRTUAL TABLE notes_fts USING fts5(
    note_id UNINDEXED, book_id UNINDEXED, body,   -- body || body_en
    tokenize = 'porter unicode61 remove_diacritics 2'
);
```

### Notes: original language plus an English rendering

Notes are the user's thinking, often dictated in a Claude session (the audio
is never kept, only the transcription) in Spanish or English. `body` is their
words in the original language, cleaned for punctuation, paragraphs and
speech noise (filler words, hums, false starts) but never rephrased,
and it is the source of truth for quoting, slides and summaries; `lang` says
which language it is. When it is not English, Claude also stores an English
rendering in `body_en` at save time. That rendering exists only for search:
`nomic-embed-text` embeds English far better than Spanish, and the catalog
and the queries Claude writes are English, so the vector of a note comes from
`body_en` (or `body`), and the full-text index covers both texts (accents
folded). Notes whose language is English keep no rendering. Switching to a
multilingual embedding model would make the rendering unnecessary without
changing the data.

A reading pass is updated while it is open; logging a status after a
finished or abandoned pass starts a new one (a re-read).

---

## 5. Architecture

```
cmd/bookshelf/            main: the CLI entry point
internal/
  config/                db path resolution, config.toml
  store/                 database access
    migrations/          goose .sql files (embedded)
    queries/             sqlc .sql files
    db/                  sqlc-generated code (do not edit)
    dbtype/              UUID and other column types
  catalog/               domain types + service: the use cases every adapter calls
  embed/                 Ollama client
  lookup/                ISBN metadata: Open Library, Google Books
  cli/                   command tree (fang + cobra), --json output
  render/                Markdown rendering of books (CLI show, TUI)
  tui/                   Bubble Tea library browser
  mcpserver/             MCP server adapter
  httpapi/               read-only JSON API
  remote/                backup to Proton Drive
  service/               macOS LaunchAgents (web UI, daily backup)
web/                     web UI (static files, embedded)
scripts/demo/            demo library and README screenshots
.claude/skills/          Claude skills (project scope: available in sessions opened in this repo)
.mcp.json                project-scope MCP registration (write mode, for intake sessions)
sqlc.yaml
```

**Dependency rule:** `cli`, `tui`, `mcpserver`, `httpapi` → `catalog` → `store`.
Adapters never use `store` for data (the CLI only opens it); `catalog` never
imports an adapter. This keeps each adapter a thin layer over one service.

### Libraries

| Concern | Choice |
|---|---|
| CLI framework | `github.com/charmbracelet/fang` (on top of `spf13/cobra`) |
| TUI | `charm.land/bubbletea/v2`, `charm.land/bubbles/v2` |
| Styling, tables, trees | `charm.land/lipgloss/v2` (incl. `table`, `tree`) |
| Forms | `charm.land/huh/v2` |
| Markdown rendering | `charm.land/glamour/v2` |
| Logging | `log/slog` |
| SQLite driver | `modernc.org/sqlite` |
| Migrations | `github.com/pressly/goose/v3` |
| Query codegen | `sqlc` |
| MCP | `github.com/modelcontextprotocol/go-sdk` |
| UUIDs | standard library `uuid` (v7) |
| HTTP | standard library `net/http` (method + path patterns) |

---

## 6. Search

### Levels, not dumps

Retrieval is layered so that a learning-path session costs a few thousand
tokens, not the whole catalog (~500 books × 2–5k tokens of TOC each):

1. **`search`** → compact hits: book (id, title, authors, year, level) and the
   matching TOC entries (label, title, pages), with a snippet. Grouped by book,
   capped by default.
2. **`get_book`** → full metadata, topics, copies, relations. No TOC.
3. **`get_toc`** → the TOC of one book, optionally only a subtree or up to a
   depth (e.g. chapters only).

### Phase 1: FTS5 + client-side query expansion

- One FTS row per book (title/subtitle; authors, topics, description) and one
  per TOC entry (its title; the book title and ancestor titles as context).
- Ranking with `bm25()`, title weighted higher than body; results grouped by
  book, best entry first.
- The client (Claude) does query expansion: a question in Spanish about
  "espacios de Hilbert" becomes `"hilbert space" OR "inner product space" OR
  "functional analysis"`. The MCP tool description says so explicitly.
- Filters: area, topic (including descendants), level, format.

### Semantic search (hybrid)

- Embeddings with **Ollama, locally** (`nomic-embed-text` by default; set
  `embed_model` in `config.toml` or `BOOKSHELF_EMBED_MODEL`, `"off"` to
  disable). The model is stored per vector, so it can be changed later.
- Granularity: chapter-level TOC entries (depth ≤ 1), embedded as
  `"<book title> — <chapter title>: <section titles…>"`; plus one vector per
  book from its description and topics.
- ~15k vectors: brute-force cosine similarity in Go, no vector extension needed.
- The user's notes are searched too: one vector per note (from its English
  rendering) and the `notes_fts` index. A book also surfaces when only its
  notes match, and a result lists up to three matching notes (snippet,
  language, chapter, page). Full-text matching of notes requires all the
  words (no any-word fallback); meaning covers the fuzzy side.
- Hybrid ranking: Reciprocal Rank Fusion (k = 60) of FTS and vector results;
  each result says whether it was found by `text`, `meaning` or `both`.
  `mode: text | meaning` restricts search to one side.
- `bookshelf embed` computes missing/stale vectors (by `content_hash`) and
  drops vectors of deleted items; search degrades gracefully to FTS-only if
  Ollama is not running, and says so (`semantic: unavailable`).

---

## 7. Interchange format: the book document

A single JSON shape is used by `add --json`, `export`/`import`, and the MCP
write tools. Skills produce it; the catalog validates and stores it.

```json
{
  "id": "019b2c3e-7a10-7c3e-9f5e-2a4d1c0b9e11",
  "title": "Linear Algebra Done Right",
  "edition": "4th",
  "authors": [{ "name": "Sheldon Axler", "role": "author" }],
  "publisher": "Springer",
  "published_year": 2024,
  "isbn13": "9783031410253",
  "language": "en",
  "area": "mathematics",
  "topics": ["linear-algebra"],
  "primary_topic": "linear-algebra",
  "level": "introductory",
  "prerequisites": "Comfort with proofs.",
  "description": "Operator-centric introduction to linear algebra that avoids determinants until late.",
  "copies": [
    { "format": "physical" },
    { "format": "pdf", "file_path": "~/Books/axler-ladr-4e.pdf", "url": "https://link.springer.com/book/10.1007/978-3-031-41026-0" }
  ],
  "toc": [
    { "kind": "chapter", "label": "1", "title": "Vector Spaces", "page_start": 1, "children": [
      { "kind": "section", "label": "1A", "title": "R^n and C^n", "page_start": 2 }
    ]}
  ],
  "relations": [],
  "source_url": "https://link.springer.com/book/10.1007/978-3-031-41026-0",
  "needs_review": true,
  "review_notes": ["Page numbers for chapter 8 missing in source."]
}
```

- `id` is optional on create (generated) and required on update.
- `area` and `topics` are slugs; unknown slugs are rejected unless
  `"create_topics": true` is passed with full topic definitions.
- `toc` is nested in the document and flattened to `ordinal`/`depth` on store.

---

## 8. CLI and TUI

Running `bookshelf` with no arguments opens the **TUI library browser**:
filterable list (area, topic, level, format), book detail pane, collapsible TOC
tree, live full-text search.

| Command | Description |
|---|---|
| `bookshelf add` | Interactive form (`huh`). `--isbn <isbn>` pre-fills from Open Library / Google Books. `--json <file\|->` adds a book document. |
| `bookshelf list` | Table of books with filters: `--area`, `--topic`, `--level`, `--format`, `--needs-review`, `--sort added`, `--limit`. |
| `bookshelf review` | Books flagged for review with their review notes and empty fields. |
| `bookshelf read` / `reading` | Log a reading status; show the reading log. |
| `bookshelf notes [book]` | List, add, edit and delete notes. |
| `bookshelf progress <book>` | How far I am; mark chapters done. |
| `bookshelf path` | Saved learning paths: show, done, undone. |
| `bookshelf papers` / `wishlist` | Papers; books I may buy. |
| `bookshelf quizzes` | Chapters to be quizzed on; `drop` stops one. |
| `bookshelf areas` | List the areas. |
| `bookshelf lookup <isbn>` | Draft document from public metadata. |
| `bookshelf pdf <book> [entry]` | Where a chapter is in my PDF copy. |
| `bookshelf serve` / `service` | Web UI; keep it running as a LaunchAgent. |
| `bookshelf followups [book]` | Open follow-ups and what covers them; `done` and `drop` close one. |
| `bookshelf show <id\|isbn>` | Book detail rendered with glamour; `--toc` to include the TOC. |
| `bookshelf search <query>` | Hybrid (words and meaning) search, grouped by book; `--pages` searches PDF text. |
| `bookshelf edit <id>` | Opens the book document in `$EDITOR`, validates, saves. |
| `bookshelf rm <id>` | Delete a book (with confirmation). |
| `bookshelf topics` | `list` (tree with counts), `add`, `rename`, `move`, `merge`. |
| `bookshelf relate <from> <kind> <to>` | Add or remove (`--remove`) a book relation. |
| `bookshelf stats` | Counts by area, topic, format, level; books needing review. |
| `bookshelf export` / `import` | JSON export / import of the full catalog. |
| `bookshelf backup [dest]` | Snapshot with `VACUUM INTO`. |
| `bookshelf reindex` | Rebuild the FTS index. |
| `bookshelf embed` | Compute missing embeddings via Ollama. |
| `bookshelf scan` | Compare `pdf_root` with the catalog: new, moved and missing PDFs, copies not indexed. Read-only. |
| `bookshelf index-pages` | Extract the text of PDF copies (`pdftotext`) into the page-level FTS index; skips unchanged files. `--force`, `--book`. |
| `bookshelf search --pages` | Search the text of indexed PDF pages; shows PDF page, printed page and section. |
| `bookshelf mcp` | Run the MCP server over stdio. |

Every read command supports `--json` so skills and scripts get stable,
machine-readable output. Human output uses lipgloss tables and trees.

---

## 9. MCP server

`bookshelf mcp` runs an MCP server over stdio, registered at user scope so it is
available in every Claude session:

```sh
claude mcp add --scope user bookshelf -- bookshelf mcp
```

Read-only by default; write tools are exposed only with `bookshelf mcp --write`
(used by intake and retagging sessions), so an unrelated session can never
change the catalog by accident.

### Tools

Book references accept a full ID, the short ID (last 8 characters) or an ISBN.

| Tool | Mode | Input | Output |
|---|---|---|---|
| `review_queue` | read | — | Books flagged for review and what each is missing |
| `book_progress` | read | `book` | Percentage and entries done or skipped |
| `mark_progress` | usage | `book`, `entries`, `state`, `date` | Percentage and follow-ups to ask about |
| `search` | read | `query`, optional `area`, `topic`, `level`, `format`, `limit`, `entries_per_book`, `mode` | Hits grouped by book with matching TOC entries and their path; `semantic` status |
| `get_book` | read | `book` | Book document without TOC, plus TOC entry count |
| `get_toc` | read | `book`, optional `entry_id`, `max_depth` | TOC (sub)tree |
| `browse` | read | `area`, `topic`, `level`, `format`, `text`, `needs_review`, `reading`, `sort`, `limit`, `offset` | Compact book list, paginated |
| `list_taxonomy` | read | optional `area` | Areas and topic tree with book counts |
| `related_books` | read | `book` | Relations in both directions, plus closest books by topic |
| `locate_in_pdf` | read | `book`, optional `entry` | PDF path and page range of a chapter/section, to read with Claude's own file tools |
| `search_pages` | read | `query`, optional `book`, `area`, `topic`, `limit`, `pages_per_book` | Books with their best matching PDF pages: PDF page, printed page, section, snippet |
| `scan_library` | read | — | PDFs in `pdf_root` not in the catalog, moved/missing files, copies not indexed |
| `reading_log` | read | optional `status` | Latest reading status per book |
| `get_notes` | read | optional `book`, `limit` | Notes on a book (original text, language, English rendering), or the most recent ones |
| `learning_paths` | read | optional `path` | Saved paths with progress and next item, or one path in full |
| `save_learning_path` | usage | `id`, `title`, `goal`, `gaps`, `steps` | Saved path summary |
| `mark_path_progress` | usage | `path`, `items`, `undo`, `date` | Progress and next item |
| `log_reading` | usage | `book`, `status`, `date`, `rating`, `new` | Reading pass |
| `add_note` | usage | `book`, `text`, optional `entry`, `lang`, `text_en`, `source`, `page` | Note |
| `add_follow_ups` | usage | `follow_ups`: `book`, `kind`, `text`, optional `entry`, `note_id`, `target_book`, `target_entry` | The added follow-ups |
| `follow_ups` | read | optional `book`, `status` | What to come back to and what covers it |
| `quizzes` | read | optional `book`, `entry`, `due` | Scheduled quizzes; with `entry`, the past questions and answers |
| `schedule_quiz` | usage | `book`, `entry`, `due`, `drop` | The scheduled quiz |
| `record_quiz` | usage | `book`, `entry`, `date`, `answers` | Result and next date |
| `update_follow_up` | usage | `id`, `status`, `resolution`, `target_book`, `target_entry` | Follow-up |
| `lookup_isbn` | write mode | `isbn` | Draft document from Open Library / Google Books |
| `add_book` | write | `document` | Created id, validation warnings |
| `update_book` | write | `book`, `changes` (top-level fields to replace) | Result and updated summary |
| `manage_topics` | write | `action`: create / update / merge / delete | — |
| `relate_books` | write | `from`, `kind`, `to`, `note`, `remove` | — |

Usage tools (`log_reading`, `add_note`) are available without `--write`: they
touch only the reading log and notes, never the catalog, and the instructions
say to call them only when the user asks.

Results are compact JSON as text only (no duplicated structured content), to
keep their cost in context low.

### Server instructions

The instructions sent on initialize live in `internal/mcpserver/server.go`:
search proactively on technical, mathematical or philosophical topics, always
with English terms expanded into an FTS5 OR query, mention only clearly
relevant books, and work in levels (search → get_book → get_toc).

How proactive this should be will be tuned with real use.

---

## 10. Claude skills

Kept in `.claude/skills/` in this repo (English), so they are available in any
Claude session opened in this repository. Intake and retagging happen here; the
repo's `.mcp.json` registers the server with `--write` for those sessions.
Copying a skill (e.g. `learning-path`) to `~/.claude/skills/` makes it global.

| Skill | Purpose |
|---|---|
| `add-book-from-url` | Given a publisher page (Springer, O'Reilly, Manning, CUP…), extract metadata and TOC, propose area/topics/level/relations against the existing taxonomy, flag uncertainties, show a summary, and add the book after confirmation. |
| `add-book-from-pdf` | Extract the TOC (and metadata from front matter) from a PDF or a few pages of it; same flow. |
| `add-book-from-photo` | Covers, copyright pages or a shelf of spines → ISBNs → batch intake as physical copies. |
| `retag-library` | Review the taxonomy: singleton topics, near-duplicates, overly broad topics, untagged or `needs_review` books. Propose merges/splits/moves; apply after approval. |
| `reading-notes` | Voice or typed reading sessions: confirm book and chapter, keep the user's words and language, add an English rendering, save with `add_note` and echo back what was saved. |
| `wishlist` | Keep books to maybe buy and rank them against gaps and owned books when an offer arrives. |
| `add-paper` | Add a scientific paper (PDF, DOI, arXiv, ePrint) and place it in a learning path. |
| `quiz` | Ask review questions and store the answers and feedback. |
| `reading-progress` | Mark finished or skipped chapters and report the percentage. |
| `learning-path` | For a goal, search the catalog, read the relevant TOCs, and produce an ordered chapter-level path using owned books, with prerequisites and explicit gaps (books worth acquiring). |

---

## 11. Web UI (read-only)

The goal is visualization, not data entry (entry happens with Claude).
`bookshelf serve [--addr 127.0.0.1:7878] [--open] [--no-covers]`.
`bookshelf service install|uninstall|status` (`internal/service`) runs it as a
macOS LaunchAgent (`RunAtLoad`, `KeepAlive`, loopback only); reinstalling
restarts it on the new binary. The MCP server stays a stdio subprocess started
by each client, so it needs no service.

- **API** (`internal/httpapi`, stdlib `ServeMux`, GET only): `config`,
  `stats`, `taxonomy`, `books` (filters), `books/{ref}`, `books/{ref}/related`,
  `books/{ref}/usage`, `reading`, `continue`, `paths`, `paths/{ref}`, `notes`, `followups`, `reviews`, `activity`, `review`, `search`,
  `graph`. File paths of
  copies are never returned.
- **UI** (`web/static`, embedded, vanilla ES modules, no build step):
  - Library (the start page): covers grid with filters by area, topic, level, format and
    reading status.
  - Book page: metadata and reading status, a **connections graph** of the
    book, collapsible TOC, chapter links, related books with the reasons
    (relation, shared or nearby topics), and the notes, folded at the end
    (also marked in the TOC).
  - Graph: the whole library either as **books ↔ topics** (books joined
    through their tags, topics nested under their parents) or **books ↔
    books** (edges by topic similarity, with a closeness slider, plus
    explicit relations as coloured arrows). Force-directed SVG, grouped by
    area, with pan/zoom, drag, hover highlight and find.
  - Reading: each book in progress with percentage, the next
    pending entry after the last one done, and its three latest notes; then up
    next, open follow-ups, finished, and notes on other books.
  - Activity: at the top of Reading, a year of days shaded by what was done
    (chapters and sections finished, notes, quizzes, path tasks), today at the
    right edge; pointing at a day lists it, with the path it belongs to. No
    streaks or totals to beat.
  - Wish list: books to maybe buy, by priority, filtered by publisher.
  - Papers: the scientific papers.
  - Paths: saved learning paths with progress, and each path's steps with the
    next item highlighted. Read-only: progress is recorded through Claude or
    `bookshelf path done`.
  - Search with highlighted TOC hits, by words and meaning, plus the matching
    PDF pages (`/api/search/pages`, §6 page index) under "In the text of your
    PDFs". A page hit opens `#/pdf/{book}?page=N`: the browser's built-in PDF
    viewer in an iframe, pointing at `/api/books/{ref}/pdf#page=N`. That
    endpoint streams only the file registered on the book's PDF copy
    (resolved against `pdf_root`, must be a `.pdf`) with Range support; no
    path comes from the request and the JSON API still hides file paths.
    No PDF.js bundle: the browser's native viewer is used. Chromium honours
    `#page=N`; Firefox's PDF.js did not jump to the page in a first report
    (not reproduced yet), so bundling PDF.js is the fallback if it keeps
    failing.
- **Topic similarity** (`catalog/graph.go`): the same topic scores 1, an
  ancestor/descendant 0.6, siblings 0.35 and the same root topic 0.15;
  a book pair's similarity is the symmetric average of each topic's best
  match in the other book; explicit relations add 1.
- Covers come from Open Library by ISBN. The server downloads each one once
  and caches it in the user cache dir (`bookshelf/covers`, via
  `/api/covers/{isbn}`); books Open Library has no cover for are remembered
  for a week. The cache is a convenience for personal use, never part of the
  catalog or the database. `--no-covers` draws them instead.

---

## 12. Roadmap

Tracked as GitHub milestones and issues in `rmunoz/bookshelf`.

**Phase 1 — Core** ✓
- [x] Module, `sqlc.yaml`, goose migrations, `dbtype.UUID`, config resolution
- [x] `catalog` service: book documents, topics, relations, re-indexing
- [x] CLI: `add` (form, `--isbn`, `--json`), `list`, `show`, `search`, `edit`, `rm`, `topics`, `areas`, `relate`, `lookup`, `stats`, `export`, `import`, `backup`, `reindex`
- [x] Seed areas; tests against temporary SQLite databases

**Phase 2 — Claude integration** ✓
- [x] `bookshelf mcp` with read tools, write tools behind `--write`, server instructions
- [x] Skills: `add-book-from-url`, `add-book-from-pdf`
- [x] TUI library browser

**Phase 3 — Curation and semantics** ✓
- [x] `retag-library` and `learning-path` skills
- [x] Ollama embeddings, hybrid search (`bookshelf embed`)
- [x] `add-book-from-photo` skill

**Phase 4 — Usage and beyond** ✓
- [x] Readings and notes (`read`, `reading`, `notes`; MCP usage tools)
- [x] Notes in their original language with an English rendering, note search and embeddings, `reading-notes` skill
- [x] Locate chapters in my PDFs (`locate_in_pdf`, `bookshelf pdf`)
- [x] Local PDF folder: `scan`, page-level full-text index (`index-pages`, `search --pages`, `search_pages`)
- [x] Read-only HTTP API and web UI with topic and relation graphs
- [x] Scientific papers: catalog entries with a `paper` object (table
  `papers`), PDFs in `papers_root` (default `~/Papers`). Listed apart from
  books; search, page index, notes and learning paths cover both.
- [x] Reading progress: table `progress` (usage) holds done and skipped TOC
  entries, shared by book pages and learning paths; percentage by body pages.
  Sections titled "Exercises" or "Problems" can be marked but are left out of
  the percentage and the next section, and never hold a chapter open.
- [x] Wish list: a catalog entry with a `wish` and no copy (table `wishes`).
  Left out of listings, search, counts and paths until a copy is added; part
  of the book document, so export/import keep it.
- [x] Saved learning paths with per-chapter progress (`learning_paths`,
  `path_steps`, `path_items`; MCP tools, `bookshelf path`, web UI). Like readings and notes
  they are usage data: not part of export/import, but in `backup`.

**Phase 5 — Retention** ✓

Two features that bring reading notes back to the user. Follow-ups come first;
each is its own PR and minor release.

Shared principles:

- Claude proposes, the user confirms.
- Everything happens in a Claude session; the web UI only shows it.
- It takes a few minutes, and ignoring it never builds up a backlog.
- Like notes and progress, it is usage data: in `backup`, not in export/import.

- [x] **Follow-ups** (table `follow_ups`; `bookshelf followups`, web Reading
  page): nothing the user said they wanted to come back to is
  lost.
  - Three kinds: go deeper (a topic), open question, practice (exercises,
    drawing something).
  - Capture: at the end of a notes session Claude lists the candidates and the
    user keeps or drops each one. Existing notes get a one-off pass.
  - Each points to an owned chapter or paper that covers it, or says nothing
    owned does, offering the wish list.
  - Closed as done or dropped. Finishing the pointed chapter makes Claude ask,
    never close it silently. An open question may be answered on the spot and
    closes only when the user is satisfied.
  - Shown when starting a related chapter, on asking what is pending, and on
    the web Reading page. Learning paths are not changed automatically.
- [x] **Review questions** (tables `reviews`, `review_sessions`,
  `review_answers`; `bookshelf quizzes`, `quiz` skill): remember a chapter weeks after reading it.
  - Offered when a chapter is done (exercise sections do not count); the user
    can decline.
  - 3 to 5 questions, answered by voice or text, built from the user's notes,
    above all the points Claude corrected. Chapters without notes only on
    request.
  - Immediate feedback, with the section or page to reread.
  - First review about a week after finishing, then about one and three
    months; a poor answer brings the next one sooner.
  - Stored: the questions, the user's answers in their own words and language,
    the feedback, the section to reread, the dates and the outcome (good,
    partial, missed). Past quizzes are read on the book page, folded.
  - A missed question brings the next quiz back in a week. Otherwise the gap is
    about one month, then three, halved after a partial result; a good third
    pass ends the schedule.
  - Named "quiz" in commands and tools: "review" already means catalog entries
    flagged for fixing.
  - Overdue reviews do not pile up: one chapter at a time, oldest first. No
    notifications: a due review is mentioned when a reading session starts and
    shown on the web Reading page, and the next date on the chapter in the book's
  contents.

Out of scope: flashcard export, scores or streaks, notifications, answering in
the web UI.

- [x] **Activity grid** (table `progress_log`): the days something was
  finished, noted or answered, on the Reading page.

Success after a month: some follow-ups closed and most offered reviews
answered. If reviews keep being declined, make them shorter or rarer.

---

## 13. Open questions

- Seeded areas: Mathematics, Computer Science, Physics, Philosophy, Fiction,
  General Non-fiction; more are added as needed (Economics & Finance).
- PDFs live in `~/Books` (`pdf_root`); intake stores `file_path` relative to
  it. Proton Drive only holds the backup (§3).
- Page text is searched with FTS5 only; embedding pages was judged overkill
  (chunking and vectors for ~100 books would dwarf the catalog for little gain
  over locating the section and reading its pages).
- Scanned PDFs have no text layer; OCR is not planned.
- Whether `export` should be one JSON file or one file per book (better git
  diffs).
