-- name: AddFollowUp :exec
INSERT INTO follow_ups (id, book_id, toc_entry_id, note_id, kind, body, target_book_id, target_entry_id, status, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'open', ?);

-- name: UpdateFollowUp :exec
UPDATE follow_ups SET status = ?, resolution = ?, closed_on = ?, target_book_id = ?, target_entry_id = ?
WHERE id = ?;

-- name: ListFollowUps :many
SELECT * FROM follow_ups ORDER BY id;
