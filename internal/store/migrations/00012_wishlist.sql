-- Wish list: a book to maybe buy is a catalog entry with no copy and a row
-- here. It is left out of library listings until a copy is added.

-- +goose Up
CREATE TABLE wishes (
    book_id  TEXT PRIMARY KEY REFERENCES books(id) ON DELETE CASCADE,
    priority TEXT NOT NULL CHECK (priority IN ('high', 'medium', 'low')),
    note     TEXT,
    added_on TEXT NOT NULL -- YYYY-MM-DD or YYYY-MM
);

-- +goose Down
DROP TABLE wishes;
