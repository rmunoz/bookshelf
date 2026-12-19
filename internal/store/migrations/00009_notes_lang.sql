-- Notes keep the user's own words in the language they were written (body),
-- with an optional English rendering used only for search (body_en). Notes
-- also get their own embedding rows (embeddings.note_id).

-- +goose Up
ALTER TABLE notes ADD COLUMN lang TEXT NOT NULL DEFAULT 'en';
ALTER TABLE notes ADD COLUMN body_en TEXT;                       -- machine rendering; NULL when lang is 'en'
ALTER TABLE notes ADD COLUMN source TEXT NOT NULL DEFAULT 'typed'; -- typed | voice | other
ALTER TABLE notes ADD COLUMN page INTEGER;                       -- printed page the note refers to
ALTER TABLE embeddings ADD COLUMN note_id TEXT;                  -- set for note vectors; no FK (book_id cascades)

-- +goose Down
ALTER TABLE embeddings DROP COLUMN note_id;
ALTER TABLE notes DROP COLUMN page;
ALTER TABLE notes DROP COLUMN source;
ALTER TABLE notes DROP COLUMN body_en;
ALTER TABLE notes DROP COLUMN lang;
