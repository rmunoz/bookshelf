-- Full-text index of PDF page text, kept apart from the catalog index
-- (search_fts) so it can be rebuilt or dropped without touching the catalog.
-- Maintained by the catalog service; rows of deleted books are purged on the
-- next `bookshelf index-pages`.

-- +goose Up
CREATE VIRTUAL TABLE pdf_pages_fts USING fts5(
    book_id UNINDEXED,
    page UNINDEXED,   -- 1-based PDF page
    text,
    tokenize = 'porter unicode61 remove_diacritics 2'
);

-- +goose Down
DROP TABLE pdf_pages_fts;
