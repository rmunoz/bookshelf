-- Page-level text index of the PDF copies (DESIGN.md §6): one row per book
-- with the state of its index, so `bookshelf index-pages` only re-extracts
-- files that changed. The page text lives in pdf_pages_fts (00008).

-- +goose Up
CREATE TABLE pdf_index (
    book_id    TEXT PRIMARY KEY REFERENCES books(id) ON DELETE CASCADE,
    file_hash  TEXT NOT NULL,     -- SHA-256 of the PDF
    file_size  INTEGER NOT NULL,
    pages      INTEGER NOT NULL,  -- pages in the PDF
    chars      INTEGER NOT NULL,  -- characters of extracted text
    indexed_at DATETIME NOT NULL
);

-- +goose Down
DROP TABLE pdf_index;
