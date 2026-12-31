-- Review questions: the chapters to be asked about again, and every quiz with
-- its questions, the user's answers and the feedback. Usage, so not exported.
-- entry_key is a TOC entry id, or '' for a whole book or paper; no FK: saving a
-- book rewrites the entries, keeping their ids.

-- +goose Up
CREATE TABLE reviews (
    id         TEXT PRIMARY KEY,
    book_id    TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    entry_key  TEXT NOT NULL DEFAULT '',
    due_on     TEXT, -- YYYY-MM-DD; NULL once the schedule is over or dropped
    created_at DATETIME NOT NULL,
    UNIQUE (book_id, entry_key)
);

CREATE TABLE review_sessions (
    id          TEXT PRIMARY KEY,
    review_id   TEXT NOT NULL REFERENCES reviews(id) ON DELETE CASCADE,
    reviewed_on TEXT NOT NULL,
    outcome     TEXT NOT NULL CHECK (outcome IN ('good', 'partial', 'missed'))
);
CREATE INDEX review_sessions_review_idx ON review_sessions(review_id);

CREATE TABLE review_answers (
    id          TEXT PRIMARY KEY,
    session_id  TEXT NOT NULL REFERENCES review_sessions(id) ON DELETE CASCADE,
    ordinal     INTEGER NOT NULL,
    question    TEXT NOT NULL,
    answer      TEXT NOT NULL, -- the user's words and language; '' when they had none
    lang        TEXT NOT NULL DEFAULT 'en',
    outcome     TEXT NOT NULL CHECK (outcome IN ('good', 'partial', 'missed')),
    feedback    TEXT NOT NULL,
    section_key TEXT NOT NULL DEFAULT '' -- what to reread
);
CREATE INDEX review_answers_session_idx ON review_answers(session_id);

-- +goose Down
DROP TABLE review_answers;
DROP TABLE review_sessions;
DROP TABLE reviews;
