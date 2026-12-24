-- Chapter links: the chapters of a relation that connect, each with its own
-- explanation. An entry is '' when that side is the whole book or paper. No FK
-- to toc_entries: saving a book rewrites them, keeping their ids.

-- +goose Up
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
CREATE INDEX relation_links_to_idx ON relation_links(to_book_id);

-- +goose Down
DROP TABLE relation_links;
