-- Full-text index of the notes (original text plus its English rendering),
-- kept in sync by triggers, so cascaded deletes of a book clean it too.
-- Hand-written FTS5 table: not part of sqlc.yaml.

-- +goose Up
CREATE VIRTUAL TABLE notes_fts USING fts5(
    note_id UNINDEXED,
    book_id UNINDEXED,
    body,
    tokenize = 'porter unicode61 remove_diacritics 2'
);

INSERT INTO notes_fts (note_id, book_id, body)
SELECT id, book_id, body || CASE WHEN body_en IS NULL OR body_en = '' THEN '' ELSE char(10) || body_en END FROM notes;

-- +goose StatementBegin
CREATE TRIGGER notes_fts_ai AFTER INSERT ON notes BEGIN
    INSERT INTO notes_fts (note_id, book_id, body)
    VALUES (new.id, new.book_id, new.body || CASE WHEN new.body_en IS NULL OR new.body_en = '' THEN '' ELSE char(10) || new.body_en END);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER notes_fts_au AFTER UPDATE ON notes BEGIN
    DELETE FROM notes_fts WHERE note_id = old.id;
    INSERT INTO notes_fts (note_id, book_id, body)
    VALUES (new.id, new.book_id, new.body || CASE WHEN new.body_en IS NULL OR new.body_en = '' THEN '' ELSE char(10) || new.body_en END);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER notes_fts_ad AFTER DELETE ON notes BEGIN
    DELETE FROM notes_fts WHERE note_id = old.id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER notes_fts_ad;
DROP TRIGGER notes_fts_au;
DROP TRIGGER notes_fts_ai;
DROP TABLE notes_fts;
