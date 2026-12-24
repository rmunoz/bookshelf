---
name: retag-library
description: Review and clean up the bookshelf catalog's taxonomy and book classification — merge near-duplicate topics, split overloaded ones, fix parents, re-tag books, fill missing levels and descriptions, and clear review flags. Use when the user asks for a "retagging session", to "clean up / reorganize the topics", "review the taxonomy", "fix the tags", or after a batch of new books has been added.
---

# Retag the library

Goal: a topic vocabulary that stays small, consistent and useful for search,
the topic graph and learning paths, with every book classified against it.
Nothing changes without the user's go-ahead; everything written is in English.

Use the `bookshelf` MCP server in write mode (this repository's `.mcp.json`).
CLI fallback: `go run ./cmd/bookshelf topics`, `list --json`, `edit`.

## 1. Survey

1. `list_taxonomy`: areas, the topic tree, book counts and scope notes.
2. `browse` each area (paginate) to see every book's topics and level.
   For books whose classification looks doubtful, `get_book` and, if needed,
   `get_toc` with `max_depth: 1`.
3. `review_queue`: flagged books with their review notes and empty fields.

## 2. Diagnose

Look for, in this order:

- **Near-duplicates**: same concept under two slugs (`graph-theory` /
  `graphs`), or singular/plural variants → merge.
- **Misplaced topics**: a topic whose parent is wrong, or a top-level topic
  that belongs under an existing one (`measure-theory` under `analysis`).
- **Overloaded topics**: more than ~15 books, or books that are clearly about
  different things → propose subtopics and say which books go where.
- **Empty or orphan topics**: no books and no children → delete, unless the
  user wants it kept as a placeholder.
- **Under-tagged books**: a broad book with one topic, or a topic that its
  TOC clearly covers but is missing (look at chapter titles). Keep 1–4
  topics per book; the primary topic is what the book is mainly about.
- **Missing fields**: technical books without `level`, `description` or
  `prerequisites`.
- A topic with a single book is fine while the library is small; only flag
  it if it is really a duplicate or too narrow to ever get another book.

Do not invent new top-level areas; areas are a closed set. Suggest a new
area only if many books do not fit any existing one, and explain why.

## 3. Propose

Show one compact plan, grouped and numbered so the user can accept parts:

```
Topics
 1. merge  graphs → graph-theory (3 books)
 2. move   measure-theory: top level → analysis
 3. create category-theory › monads (scope: monads, Kleisli and Eilenberg–Moore)
Books
 4. 258b4b1d Doberkat: + category-theory/monads
 5. 47dc5053 Kreyszig: level intermediate → introductory? (preface says "first course")
Review flags
 6. 258b4b1d clear (TOC checked by user)
```

Ask which items to apply ("all", "all but 5", …). Explain any item the user
questions; do not argue it.

## 4. Apply

In this order: `manage_topics` (create → update/move → merge → delete), then
`update_book` per book, then clear review flags. After applying, report what
changed and any warnings. Then refresh semantic search with `bookshelf embed` (Bash; it embeds only
new or changed items and takes seconds). If it reports that Ollama is not
reachable, say so in one line and carry on: text search still works.
