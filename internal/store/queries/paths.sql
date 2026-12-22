-- name: AddPath :exec
INSERT INTO learning_paths (id, title, goal, gaps, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?);

-- name: UpdatePath :execrows
UPDATE learning_paths SET title = ?, goal = ?, gaps = ?, updated_at = ? WHERE id = ?;

-- name: TouchPath :exec
UPDATE learning_paths SET updated_at = ? WHERE id = ?;

-- name: DeletePath :execrows
DELETE FROM learning_paths WHERE id = ?;

-- name: GetPath :one
SELECT * FROM learning_paths WHERE id = ?;

-- name: ListPaths :many
SELECT * FROM learning_paths ORDER BY updated_at DESC, id DESC;

-- name: AddPathStep :exec
INSERT INTO path_steps (id, path_id, position, title, goal, estimate)
VALUES (?, ?, ?, ?, ?, ?);

-- name: DeletePathSteps :exec
DELETE FROM path_steps WHERE path_id = ?;

-- name: ListPathSteps :many
SELECT * FROM path_steps WHERE path_id = ? ORDER BY position;

-- name: AddPathItem :exec
INSERT INTO path_items (id, step_id, position, book_id, task, url, toc_entry_id, companion, note, done_on)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListPathItems :many
SELECT i.* FROM path_items i JOIN path_steps s ON s.id = i.step_id
WHERE s.path_id = ? ORDER BY s.position, i.position;

-- name: SetPathItemDone :exec
UPDATE path_items SET done_on = ? WHERE id = ?;
