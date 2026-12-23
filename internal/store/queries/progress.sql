-- name: SetProgress :exec
INSERT INTO progress (book_id, entry_key, state, marked_on) VALUES (?, ?, ?, ?)
ON CONFLICT (book_id, entry_key) DO UPDATE SET state = excluded.state, marked_on = excluded.marked_on;

-- name: DeleteProgress :exec
DELETE FROM progress WHERE book_id = ? AND entry_key = ?;

-- name: ListProgress :many
SELECT * FROM progress WHERE book_id = ?;
