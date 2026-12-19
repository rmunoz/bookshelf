-- name: AddReading :exec
INSERT INTO readings (id, book_id, status, started_on, finished_on, rating, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateReading :exec
UPDATE readings SET status = ?, started_on = ?, finished_on = ?, rating = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteReading :execrows
DELETE FROM readings WHERE id = ?;

-- name: ListBookReadings :many
SELECT * FROM readings WHERE book_id = ? ORDER BY id DESC;

-- name: ListLatestReadings :many
-- The most recent reading of every book that has one.
SELECT r.* FROM readings r
WHERE r.id = (SELECT MAX(r2.id) FROM readings r2 WHERE r2.book_id = r.book_id) -- UUIDv7: newest
ORDER BY r.updated_at DESC;

-- name: AddNote :exec
INSERT INTO notes (id, book_id, toc_entry_id, body, lang, body_en, source, page, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateNote :execrows
UPDATE notes SET body = ?, lang = ?, body_en = ?, updated_at = ? WHERE id = ?;

-- name: DeleteNote :execrows
DELETE FROM notes WHERE id = ?;

-- name: GetNote :one
SELECT * FROM notes WHERE id = ?;

-- name: ListBookNotes :many
SELECT * FROM notes WHERE book_id = ? ORDER BY id;

-- name: ListRecentNotes :many
SELECT n.*, b.title AS book_title,
       COALESCE(e.label, '') AS entry_label, COALESCE(e.title, '') AS entry_title
FROM notes n JOIN books b ON b.id = n.book_id
LEFT JOIN toc_entries e ON e.id = n.toc_entry_id
ORDER BY n.id DESC LIMIT ?;

-- name: CountNotesPerBook :many
SELECT book_id, COUNT(*) AS notes FROM notes GROUP BY book_id;
