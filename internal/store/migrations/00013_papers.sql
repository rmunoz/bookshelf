-- Scientific papers share the catalog with books: an entry with a row here is
-- a paper, listed apart from the library.

-- +goose Up
CREATE TABLE papers (
    book_id TEXT PRIMARY KEY REFERENCES books(id) ON DELETE CASCADE,
    venue   TEXT, -- journal or conference
    doi     TEXT,
    arxiv   TEXT, -- arXiv identifier, e.g. 2301.01234
    eprint  TEXT  -- IACR ePrint identifier, e.g. 2024/1287
);

-- +goose Down
DROP TABLE papers;
