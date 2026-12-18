-- +goose Up
INSERT INTO areas (id, slug, name, description, created_at) VALUES
    ('01a28a51-d915-79a9-956e-cab70af91925', 'mathematics',      'Mathematics',      'Pure and applied mathematics, statistics.', '2026-12-18 00:00:00+00:00'),
    ('01a28a51-d915-7b22-a6ee-3be0715538d7', 'computer-science', 'Computer Science', 'Theory, programming, systems, software engineering, AI.', '2026-12-18 00:00:00+00:00'),
    ('01a28a51-d915-7b3f-b87f-d97499332f6d', 'physics',          'Physics',          'Physics and related natural sciences.', '2026-12-18 00:00:00+00:00'),
    ('01a28a51-d915-7b4f-bf3c-fb094988c542', 'philosophy',       'Philosophy',       'Philosophy, logic as philosophy, history of ideas.', '2026-12-18 00:00:00+00:00'),
    ('01a28a51-d915-7b60-a38a-6c23b2fc5da3', 'fiction',          'Fiction',          'Novels and short fiction of any genre.', '2026-12-18 00:00:00+00:00'),
    ('01a28a51-d915-7b6c-942f-334d90381df6', 'nonfiction',       'General Non-fiction', 'Everything else: history, essays, biography, popular science.', '2026-12-18 00:00:00+00:00');

-- +goose Down
DELETE FROM areas;
