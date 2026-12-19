-- Semantic search (DESIGN.md §6): one vector per book and per chapter-level
-- TOC entry, computed with a local Ollama model by `bookshelf embed`.

-- +goose Up
CREATE TABLE embeddings (
    item_id      TEXT PRIMARY KEY,  -- the book id (whole-book vector) or a TOC entry id
    book_id      TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    toc_entry_id TEXT,              -- NULL for the whole-book vector; no FK (TOC rewrites keep ids)
    model        TEXT NOT NULL,
    dims         INTEGER NOT NULL,
    content_hash TEXT NOT NULL,     -- re-embed only when the text or model changes
    vector       BLOB NOT NULL,     -- little-endian float32[dims], L2-normalized
    updated_at   DATETIME NOT NULL
);
CREATE INDEX embeddings_book_idx ON embeddings(book_id);

-- +goose Down
DROP TABLE embeddings;
