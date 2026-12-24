-- name: CreateBook :exec
INSERT INTO books (
    id, title, subtitle, area_id, publisher, published_year, edition, isbn13, isbn10,
    language, page_count, level, description, prerequisites, series_id, series_position,
    source_url, needs_review, review_notes, created_at, updated_at, added_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateBook :exec
UPDATE books SET
    title = ?, subtitle = ?, area_id = ?, publisher = ?, published_year = ?, edition = ?,
    isbn13 = ?, isbn10 = ?, language = ?, page_count = ?, level = ?, description = ?,
    prerequisites = ?, series_id = ?, series_position = ?, source_url = ?, needs_review = ?,
    review_notes = ?, updated_at = ?
WHERE id = ?;

-- name: SetAddedAt :exec
UPDATE books SET added_at = ? WHERE id = ?;

-- name: DeleteBook :exec
DELETE FROM books WHERE id = ?;

-- name: GetBook :one
SELECT * FROM books WHERE id = ?;

-- name: GetBookByISBN :one
SELECT * FROM books WHERE isbn13 = sqlc.arg(isbn) OR isbn10 = sqlc.arg(isbn) LIMIT 1;

-- name: ListBooks :many
SELECT * FROM books ORDER BY title;

-- name: FindBooksByTitle :many
SELECT id, title, edition FROM books WHERE title = ? COLLATE NOCASE;

-- name: GetSeries :one
SELECT * FROM series WHERE id = ?;

-- name: GetSeriesByName :one
SELECT * FROM series WHERE name = ?;

-- name: CreateSeries :exec
INSERT INTO series (id, name, created_at) VALUES (?, ?, ?);

-- name: ListSeries :many
SELECT * FROM series;

-- name: GetAuthorByName :one
SELECT * FROM authors WHERE name = ?;

-- name: CreateAuthor :exec
INSERT INTO authors (id, name, sort_name, created_at) VALUES (?, ?, ?, ?);

-- name: DeleteBookAuthors :exec
DELETE FROM book_authors WHERE book_id = ?;

-- name: AddBookAuthor :exec
INSERT INTO book_authors (book_id, author_id, role, position) VALUES (?, ?, ?, ?);

-- name: ListBookAuthors :many
SELECT ba.book_id, ba.role, ba.position, a.name, a.sort_name
FROM book_authors ba JOIN authors a ON a.id = ba.author_id
WHERE ba.book_id = ?
ORDER BY ba.position;

-- name: ListAllBookAuthors :many
SELECT ba.book_id, ba.role, ba.position, a.name, a.sort_name
FROM book_authors ba JOIN authors a ON a.id = ba.author_id
ORDER BY ba.book_id, ba.position;

-- name: DeleteOrphanAuthors :exec
DELETE FROM authors WHERE id NOT IN (SELECT author_id FROM book_authors);

-- name: DeleteBookTopics :exec
DELETE FROM book_topics WHERE book_id = ?;

-- name: AddBookTopic :exec
INSERT INTO book_topics (book_id, topic_id, is_primary) VALUES (?, ?, ?);

-- name: ListBookTopics :many
SELECT bt.book_id, bt.topic_id, bt.is_primary, t.slug, t.name
FROM book_topics bt JOIN topics t ON t.id = bt.topic_id
WHERE bt.book_id = ?
ORDER BY bt.is_primary DESC, t.name;

-- name: ListAllBookTopics :many
SELECT bt.book_id, bt.topic_id, bt.is_primary, t.slug, t.name
FROM book_topics bt JOIN topics t ON t.id = bt.topic_id
ORDER BY bt.book_id, bt.is_primary DESC, t.name;

-- name: DeleteCopies :exec
DELETE FROM copies WHERE book_id = ?;

-- name: AddCopy :exec
INSERT INTO copies (id, book_id, format, file_path, url, acquired_on, notes, page_offset, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListCopies :many
SELECT * FROM copies WHERE book_id = ? ORDER BY created_at;

-- name: ListAllCopies :many
SELECT * FROM copies ORDER BY book_id, created_at;

-- name: DeleteToc :exec
DELETE FROM toc_entries WHERE book_id = ?;

-- name: AddTocEntry :exec
INSERT INTO toc_entries (id, book_id, parent_id, ordinal, depth, kind, label, title, page_start, page_end)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListToc :many
SELECT * FROM toc_entries WHERE book_id = ? ORDER BY ordinal;

-- name: CountTocEntries :many
SELECT book_id, COUNT(*) AS entries FROM toc_entries GROUP BY book_id;

-- name: DeleteOutgoingRelations :exec
DELETE FROM book_relations WHERE from_book_id = ?;

-- name: AddRelation :exec
INSERT INTO book_relations (from_book_id, to_book_id, kind, note, created_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (from_book_id, to_book_id, kind) DO UPDATE SET note = excluded.note;

-- name: DeleteRelation :execrows
DELETE FROM book_relations WHERE from_book_id = ? AND to_book_id = ? AND kind = ?;

-- name: ListOutgoingRelations :many
SELECT r.to_book_id AS book_id, r.kind, r.note, b.title
FROM book_relations r JOIN books b ON b.id = r.to_book_id
WHERE r.from_book_id = ?
ORDER BY r.kind, b.title;

-- name: ListIncomingRelations :many
SELECT r.from_book_id AS book_id, r.kind, r.note, b.title
FROM book_relations r JOIN books b ON b.id = r.from_book_id
WHERE r.to_book_id = ?
ORDER BY r.kind, b.title;

-- name: ListAllRelations :many
SELECT from_book_id, to_book_id, kind, note FROM book_relations ORDER BY from_book_id, kind;

-- name: SaveWish :exec
INSERT INTO wishes (book_id, priority, note, added_on) VALUES (?, ?, ?, ?);

-- name: DeleteWish :exec
DELETE FROM wishes WHERE book_id = ?;

-- name: GetWish :one
SELECT * FROM wishes WHERE book_id = ?;

-- name: ListWishes :many
SELECT * FROM wishes;

-- name: SavePaper :exec
INSERT INTO papers (book_id, venue, doi, arxiv, eprint) VALUES (?, ?, ?, ?, ?);

-- name: DeletePaper :exec
DELETE FROM papers WHERE book_id = ?;

-- name: GetPaper :one
SELECT * FROM papers WHERE book_id = ?;

-- name: ListPapers :many
SELECT * FROM papers;

-- name: EnsureRelation :exec
INSERT INTO book_relations (from_book_id, to_book_id, kind, note, created_at)
VALUES (?, ?, ?, NULL, ?)
ON CONFLICT (from_book_id, to_book_id, kind) DO NOTHING;

-- name: SaveRelationLink :exec
INSERT INTO relation_links (from_book_id, to_book_id, kind, from_entry, to_entry, note, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (from_book_id, to_book_id, kind, from_entry, to_entry) DO UPDATE SET note = excluded.note;

-- name: DeleteRelationLink :execrows
DELETE FROM relation_links
WHERE from_book_id = ? AND to_book_id = ? AND kind = ? AND from_entry = ? AND to_entry = ?;

-- name: ListRelationLinks :many
SELECT * FROM relation_links
WHERE from_book_id = sqlc.arg(book_id) OR to_book_id = sqlc.arg(book_id)
ORDER BY created_at, from_entry, to_entry;
