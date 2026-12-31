-- name: AddReview :exec
INSERT INTO reviews (id, book_id, entry_key, due_on, created_at) VALUES (?, ?, ?, ?, ?);

-- name: SetReviewDue :exec
UPDATE reviews SET due_on = ? WHERE id = ?;

-- name: ListReviews :many
SELECT * FROM reviews ORDER BY id;

-- name: AddReviewSession :exec
INSERT INTO review_sessions (id, review_id, reviewed_on, outcome) VALUES (?, ?, ?, ?);

-- name: ListReviewSessions :many
SELECT * FROM review_sessions WHERE review_id = ? ORDER BY reviewed_on, id;

-- name: AddReviewAnswer :exec
INSERT INTO review_answers (id, session_id, ordinal, question, answer, lang, outcome, feedback, section_key)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListReviewAnswers :many
SELECT * FROM review_answers WHERE session_id = ? ORDER BY ordinal;
