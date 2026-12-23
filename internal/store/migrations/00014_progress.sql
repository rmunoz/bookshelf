-- Reading progress: what the user finished or skipped in a book. It is the
-- one record for book pages and learning paths; only path tasks keep their
-- own done_on. Usage, so not exported.

-- +goose Up
CREATE TABLE progress (
    book_id      TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    -- '' is the whole book. No foreign key: saving a book rewrites TOC rows.
    entry_key    TEXT NOT NULL, -- a TOC entry id, or ''
    state        TEXT NOT NULL CHECK (state IN ('done', 'skipped')),
    marked_on    TEXT NOT NULL, -- YYYY-MM-DD or YYYY-MM
    PRIMARY KEY (book_id, entry_key)
);

INSERT OR IGNORE INTO progress (book_id, entry_key, state, marked_on)
SELECT book_id, COALESCE(toc_entry_id, ''), 'done', done_on
FROM path_items WHERE book_id IS NOT NULL AND done_on IS NOT NULL;

UPDATE path_items SET done_on = NULL WHERE book_id IS NOT NULL;

-- +goose Down
DROP TABLE progress;
