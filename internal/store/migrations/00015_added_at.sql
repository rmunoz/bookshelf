-- When a book entered the library: when it was added or, for a book that was
-- on the wish list, when it was bought. Copies cannot tell, as saving a book
-- rewrites them.

-- +goose Up
ALTER TABLE books ADD COLUMN added_at DATETIME;
UPDATE books SET added_at = created_at;

-- +goose Down
ALTER TABLE books DROP COLUMN added_at;
