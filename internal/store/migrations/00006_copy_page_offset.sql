-- PDF page offset of a digital copy: PDF page = printed page + page_offset
-- (front matter usually shifts printed numbering). NULL means unknown.

-- +goose Up
ALTER TABLE copies ADD COLUMN page_offset INTEGER;

-- +goose Down
ALTER TABLE copies DROP COLUMN page_offset;
