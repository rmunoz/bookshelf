-- Usage: what the user reads and writes about their books. Kept apart from
-- the catalog (what they own): catalog export/import ignores these tables.

-- +goose Up
CREATE TABLE readings (
    id          TEXT PRIMARY KEY,
    book_id     TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    status      TEXT NOT NULL CHECK (status IN ('want', 'reading', 'finished', 'abandoned', 'reference')),
    started_on  TEXT,     -- YYYY-MM-DD (or YYYY-MM)
    finished_on TEXT,
    rating      INTEGER CHECK (rating BETWEEN 1 AND 5),
    created_at  DATETIME NOT NULL,
    updated_at  DATETIME NOT NULL
);
CREATE INDEX readings_book_idx ON readings(book_id);

CREATE TABLE notes (
    id           TEXT PRIMARY KEY,
    book_id      TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    -- No foreign key: saving a book rewrites its TOC rows (keeping their ids),
    -- which would null this out. A dangling id reads as a book-level note.
    toc_entry_id TEXT,
    body         TEXT NOT NULL,
    created_at   DATETIME NOT NULL,
    updated_at   DATETIME NOT NULL
);
CREATE INDEX notes_book_idx ON notes(book_id);

-- +goose Down
DROP TABLE notes;
DROP TABLE readings;
