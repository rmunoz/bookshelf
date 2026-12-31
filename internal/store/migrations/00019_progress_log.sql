-- When each part was finished. progress keeps only the marks that hold now (a
-- chapter mark replaces those of its sections, and their dates); this keeps
-- the days, for the activity grid. Usage, so not exported.

-- +goose Up
CREATE TABLE progress_log (
    book_id   TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    entry_key TEXT NOT NULL, -- a TOC entry id, or ''
    done_on   TEXT NOT NULL, -- YYYY-MM-DD
    PRIMARY KEY (book_id, entry_key)
);

INSERT INTO progress_log (book_id, entry_key, done_on)
SELECT book_id, entry_key, marked_on FROM progress
WHERE state = 'done' AND length(marked_on) = 10;

-- +goose Down
DROP TABLE progress_log;
