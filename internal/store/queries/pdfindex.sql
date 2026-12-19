-- name: UpsertPDFIndex :exec
INSERT INTO pdf_index (book_id, file_hash, file_size, pages, chars, indexed_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (book_id) DO UPDATE SET
    file_hash = excluded.file_hash, file_size = excluded.file_size, pages = excluded.pages,
    chars = excluded.chars, indexed_at = excluded.indexed_at;

-- name: ListPDFIndex :many
SELECT * FROM pdf_index;

-- name: DeletePDFIndex :exec
DELETE FROM pdf_index WHERE book_id = ?;
