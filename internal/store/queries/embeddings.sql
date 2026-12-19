-- name: UpsertEmbedding :exec
INSERT INTO embeddings (item_id, book_id, toc_entry_id, note_id, model, dims, content_hash, vector, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (item_id) DO UPDATE SET
    book_id = excluded.book_id, toc_entry_id = excluded.toc_entry_id, note_id = excluded.note_id, model = excluded.model,
    dims = excluded.dims, content_hash = excluded.content_hash, vector = excluded.vector,
    updated_at = excluded.updated_at;

-- name: ListEmbeddingHashes :many
SELECT item_id, content_hash FROM embeddings;

-- name: DeleteEmbedding :exec
DELETE FROM embeddings WHERE item_id = ?;

-- name: ListEmbeddingVectors :many
SELECT item_id, book_id, toc_entry_id, note_id, vector FROM embeddings WHERE model = ?;

-- name: EmbeddingStamp :one
-- Changes whenever vectors are added, replaced or removed.
SELECT COUNT(*) AS n, CAST(COALESCE(MAX(updated_at), '') AS TEXT) AS latest FROM embeddings;
