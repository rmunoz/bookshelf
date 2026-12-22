-- Learning paths: ordered steps through chapters of owned books, with the
-- user's progress. Usage, like readings and notes: catalog export/import
-- ignores these tables.

-- +goose Up
CREATE TABLE learning_paths (
    id         TEXT PRIMARY KEY,
    title      TEXT NOT NULL,
    goal       TEXT,
    gaps       TEXT,     -- one per line: what no owned book covers
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL
);

CREATE TABLE path_steps (
    id       TEXT PRIMARY KEY,
    path_id  TEXT NOT NULL REFERENCES learning_paths(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    title    TEXT NOT NULL,
    goal     TEXT,
    estimate TEXT
);
CREATE INDEX path_steps_path_idx ON path_steps(path_id);

CREATE TABLE path_items (
    id           TEXT PRIMARY KEY,
    step_id      TEXT NOT NULL REFERENCES path_steps(id) ON DELETE CASCADE,
    position     INTEGER NOT NULL,
    -- An item reads from an owned book, or is a task of its own (an exercise,
    -- a standard to read online): then book_id is NULL and task is set.
    book_id      TEXT REFERENCES books(id) ON DELETE CASCADE,
    task         TEXT,
    url          TEXT,
    -- No foreign key, as for notes: saving a book rewrites its TOC rows.
    toc_entry_id TEXT,
    companion    BOOLEAN NOT NULL DEFAULT FALSE, -- optional reading, not counted
    note         TEXT,
    done_on      TEXT      -- YYYY-MM-DD (or YYYY-MM); NULL while pending
);
CREATE INDEX path_items_step_idx ON path_items(step_id);

-- +goose Down
DROP TABLE path_items;
DROP TABLE path_steps;
DROP TABLE learning_paths;
