-- +goose Up
-- Full-text index, maintained by the catalog service (one transaction per book write).
CREATE VIRTUAL TABLE search_fts USING fts5(
    book_id UNINDEXED,
    toc_entry_id UNINDEXED,
    title,
    body,
    tokenize = 'porter unicode61 remove_diacritics 2'
);

-- +goose Down
DROP TABLE search_fts;
