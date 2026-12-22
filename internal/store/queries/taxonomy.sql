-- name: ListAreas :many
SELECT * FROM areas ORDER BY name;

-- name: GetAreaBySlug :one
SELECT * FROM areas WHERE slug = ?;

-- name: CreateArea :exec
INSERT INTO areas (id, slug, name, description, created_at) VALUES (?, ?, ?, ?, ?);

-- name: ListTopics :many
SELECT * FROM topics ORDER BY name;

-- name: GetTopicBySlug :one
SELECT * FROM topics WHERE slug = ?;

-- name: CreateTopic :exec
INSERT INTO topics (id, area_id, parent_id, slug, name, description, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateTopic :exec
UPDATE topics
SET area_id = ?, parent_id = ?, slug = ?, name = ?, description = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteTopic :exec
DELETE FROM topics WHERE id = ?;

-- name: ReparentTopics :exec
UPDATE topics SET parent_id = sqlc.narg(new_parent_id), updated_at = ? WHERE parent_id = sqlc.arg(old_parent_id);

-- name: CopyBookTopics :exec
INSERT OR IGNORE INTO book_topics (book_id, topic_id, is_primary)
SELECT bt.book_id, sqlc.arg(to_topic_id), bt.is_primary
FROM book_topics bt
WHERE bt.topic_id = sqlc.arg(from_topic_id);

-- name: DeleteTopicLinks :exec
DELETE FROM book_topics WHERE topic_id = ?;

-- name: CountBooksPerTopic :many
SELECT topic_id, COUNT(*) AS books FROM book_topics
WHERE book_id NOT IN (SELECT book_id FROM wishes) AND book_id NOT IN (SELECT book_id FROM papers)
GROUP BY topic_id;

-- name: CountBooksPerArea :many
SELECT area_id, COUNT(*) AS books FROM books
WHERE id NOT IN (SELECT book_id FROM wishes) AND id NOT IN (SELECT book_id FROM papers)
GROUP BY area_id;

-- name: ListBookIDsForTopic :many
SELECT book_id FROM book_topics WHERE topic_id = ?;
