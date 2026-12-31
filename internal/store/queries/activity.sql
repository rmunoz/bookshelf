-- name: LogDone :exec
INSERT OR IGNORE INTO progress_log (book_id, entry_key, done_on) VALUES (?, ?, ?);

-- name: UnlogDone :exec
DELETE FROM progress_log WHERE book_id = ? AND entry_key = ?;

-- name: ListDoneLog :many
SELECT * FROM progress_log WHERE done_on >= ? ORDER BY done_on, book_id, entry_key;

-- name: ListNoteTimes :many
SELECT book_id, created_at FROM notes ORDER BY created_at;

-- name: ListQuizDays :many
SELECT r.book_id, s.reviewed_on FROM review_sessions s JOIN reviews r ON r.id = s.review_id
WHERE s.reviewed_on >= ? ORDER BY s.reviewed_on;

-- name: ListTaskDays :many
SELECT i.task, i.done_on, p.title FROM path_items i
JOIN path_steps st ON st.id = i.step_id JOIN learning_paths p ON p.id = st.path_id
WHERE i.book_id IS NULL AND i.done_on >= ? ORDER BY i.done_on;
