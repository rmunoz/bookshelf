-- Follow-ups: what the user said they wanted to come back to. Usage, so not
-- exported. No FK to toc_entries: saving a book rewrites them, keeping their
-- ids.

-- +goose Up
CREATE TABLE follow_ups (
    id              TEXT PRIMARY KEY,
    book_id         TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    toc_entry_id    TEXT,
    note_id         TEXT REFERENCES notes(id) ON DELETE SET NULL,
    kind            TEXT NOT NULL CHECK (kind IN ('deeper', 'question', 'practice')),
    body            TEXT NOT NULL,
    -- What covers it; NULL when nothing owned does.
    target_book_id  TEXT REFERENCES books(id) ON DELETE SET NULL,
    target_entry_id TEXT,
    status          TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done', 'dropped')),
    resolution      TEXT,
    created_at      DATETIME NOT NULL,
    closed_on       TEXT -- YYYY-MM-DD or YYYY-MM
);
CREATE INDEX follow_ups_book_idx ON follow_ups(book_id);

-- +goose Down
DROP TABLE follow_ups;
