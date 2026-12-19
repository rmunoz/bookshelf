-- +goose Up
CREATE TABLE areas (
    id          TEXT PRIMARY KEY,
    slug        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    description TEXT,
    created_at  DATETIME NOT NULL
);

CREATE TABLE topics (
    id          TEXT PRIMARY KEY,
    area_id     TEXT NOT NULL REFERENCES areas(id),
    parent_id   TEXT REFERENCES topics(id),
    slug        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    description TEXT,
    created_at  DATETIME NOT NULL,
    updated_at  DATETIME NOT NULL
);
CREATE INDEX topics_area_idx ON topics(area_id);
CREATE INDEX topics_parent_idx ON topics(parent_id);

CREATE TABLE series (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    created_at DATETIME NOT NULL
);

CREATE TABLE books (
    id              TEXT PRIMARY KEY,
    title           TEXT NOT NULL,
    subtitle        TEXT,
    area_id         TEXT NOT NULL REFERENCES areas(id),
    publisher       TEXT,
    published_year  INTEGER,
    edition         TEXT,
    isbn13          TEXT UNIQUE,
    isbn10          TEXT,
    language        TEXT NOT NULL DEFAULT 'en',
    page_count      INTEGER,
    level           TEXT CHECK (level IN ('introductory', 'intermediate', 'advanced', 'reference')),
    description     TEXT,
    prerequisites   TEXT,
    series_id       TEXT REFERENCES series(id),
    series_position REAL,
    source_url      TEXT,
    needs_review    BOOLEAN NOT NULL DEFAULT FALSE,
    review_notes    TEXT,
    created_at      DATETIME NOT NULL,
    updated_at      DATETIME NOT NULL
);
CREATE INDEX books_area_idx ON books(area_id);
CREATE INDEX books_series_idx ON books(series_id);

CREATE TABLE authors (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    sort_name  TEXT NOT NULL,
    created_at DATETIME NOT NULL
);

CREATE TABLE book_authors (
    book_id   TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    author_id TEXT NOT NULL REFERENCES authors(id),
    role      TEXT NOT NULL DEFAULT 'author' CHECK (role IN ('author', 'editor', 'translator')),
    position  INTEGER NOT NULL,
    PRIMARY KEY (book_id, author_id, role)
);
CREATE INDEX book_authors_author_idx ON book_authors(author_id);

CREATE TABLE book_topics (
    book_id    TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    topic_id   TEXT NOT NULL REFERENCES topics(id),
    is_primary BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (book_id, topic_id)
);
CREATE INDEX book_topics_topic_idx ON book_topics(topic_id);
CREATE UNIQUE INDEX book_topics_one_primary ON book_topics(book_id) WHERE is_primary;

CREATE TABLE copies (
    id          TEXT PRIMARY KEY,
    book_id     TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    format      TEXT NOT NULL CHECK (format IN ('physical', 'pdf', 'epub', 'other')),
    file_path   TEXT,
    url         TEXT,
    acquired_on TEXT,
    notes       TEXT,
    created_at  DATETIME NOT NULL
);
CREATE INDEX copies_book_idx ON copies(book_id);

CREATE TABLE toc_entries (
    id         TEXT PRIMARY KEY,
    book_id    TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    parent_id  TEXT REFERENCES toc_entries(id) ON DELETE CASCADE,
    ordinal    INTEGER NOT NULL,
    depth      INTEGER NOT NULL,
    kind       TEXT NOT NULL DEFAULT 'section'
               CHECK (kind IN ('part', 'chapter', 'section', 'appendix', 'front', 'back')),
    label      TEXT,
    title      TEXT NOT NULL,
    page_start INTEGER,
    page_end   INTEGER,
    UNIQUE (book_id, ordinal)
);
CREATE INDEX toc_entries_parent_idx ON toc_entries(parent_id);

CREATE TABLE book_relations (
    from_book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    to_book_id   TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('prerequisite', 'follow_up', 'companion', 'alternative', 'new_edition')),
    note         TEXT,
    created_at   DATETIME NOT NULL,
    PRIMARY KEY (from_book_id, to_book_id, kind),
    CHECK (from_book_id <> to_book_id)
);
CREATE INDEX book_relations_to_idx ON book_relations(to_book_id);

-- +goose Down
DROP TABLE book_relations;
DROP TABLE toc_entries;
DROP TABLE copies;
DROP TABLE book_topics;
DROP TABLE book_authors;
DROP TABLE authors;
DROP TABLE books;
DROP TABLE series;
DROP TABLE topics;
DROP TABLE areas;
