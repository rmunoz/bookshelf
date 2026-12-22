---
name: learning-path
description: Build a chapter-level study plan for a topic from the books the user owns in their bookshelf catalog — ordered steps with book, chapters, pages and prerequisites, what they have already read, and the gaps that no owned book covers. Use when the user asks to learn or study a topic, wants a "learning path", "study plan", "roadmap", "reading order", "where do I start with X", or asks which of their books to use for something.
---

# Learning path from the user's own books

Goal: a realistic, ordered plan that uses the books the user already owns,
down to chapters and pages, and is honest about gaps. Talk to the user in
their language; book and chapter titles stay as in the catalog (English).

Use the `bookshelf` MCP server (read-only is enough to build a path). Saved
paths are listed by `learning_paths`; check them before building a new one.

## 1. Understand the goal

If it is not clear, ask briefly (one question, with defaults you will use):
the target (e.g. "read Mac Lane", "understand the spectral theorem",
"functional analysis for quantum mechanics"), their current level, and how
deep or how long. Check what they already know from the catalog:
`reading_log` (finished / reading) and `get_notes`.

## 2. Find material

- `search` with several English queries: the topic, its prerequisites and its
  main subtopics, expanded with synonyms (`"inner product" OR "hilbert space"`).
  When search reports `semantic: "on"`, also try a short natural-language
  description of what the user wants to understand.
- `browse` by the relevant topics (subtopics are included) to catch books
  whose TOC uses other words.
- `related_books` on the strongest candidates: explicit `prerequisite` /
  `follow_up` relations fix the order where they exist; topic neighbours
  suggest companions. Relations are kept sparse on purpose, so most of the
  order comes from each book's `level`, `prerequisites` and TOC.
- `get_toc` (`max_depth` 1 or 2) only for the books you will actually use.
  Judge level from the book's `level`, `prerequisites` and TOC.

## 3. Build the path

- 3–8 steps, each a coherent block: goal of the step, **book + chapter labels
  and titles + pages**, and roughly how long it takes.
- Order by dependency, not by book: it is fine to interleave books (chapter
  1–3 of A, then chapter 2 of B, then back to A).
- Prefer one main book per step and at most one companion ("for more
  exercises" / "for another angle").
- Mark what they already read (reading log, notes) as review or skip.
- When a step needs a prerequisite they may lack, add a short step for it
  from an owned book, or flag it.
- If they own a PDF of a book in the path, mention that you can open those
  exact pages later (`locate_in_pdf`).

## 4. Gaps

List what no owned book covers well, and for each gap suggest at most one or
two well-known books to get, clearly marked as **not owned**. Never present a
book as owned unless it came from the catalog.

## 5. Output

```
Goal: understand the spectral theorem for bounded self-adjoint operators
You have read: Axler (finished 2025-03)

1. Inner product spaces (review, ~1 week)
   Axler, Linear Algebra Done Right — 6 Inner Product Spaces (pp. 181–), 7A–7B
2. Normed and Banach spaces (~2 weeks)
   Kreyszig — 2 Normed Spaces. Banach Spaces (2.1–2.10, pp. 50–120)
…
Gaps: compact operators beyond Kreyszig 8 → e.g. Conway, A Course in Functional
Analysis (not owned)
```

Show it in chat, then offer to save it so it can be followed in the web UI.

Papers in the catalog can be path items too (`browse` with `papers: true`):
place each where the reader is ready for it.

## 6. Save and follow

- Save only after the user agrees: `save_learning_path`. One item per chapter
  or section (entry **ids** from `get_toc`, since labels such as "§1" repeat),
  extra reading with `companion: true`, and anything outside the library
  (exercise sites, standards, a project to write) as a `task` with its `url`.
- To change a saved path, read it, then send it whole with its `id`; items
  that stay keep their progress.
- "Where am I?" / "what next?": `learning_paths`.
- When the user says they finished something: `mark_path_progress` with the
  item ids or step number, and confirm what was ticked.

Offer to
log the path's first book as "reading" (`log_reading`) only if the user wants.

## When something new arrives

The add skills and `wishlist` run this after a book, paper or wish is added.
Read the paths (`learning_paths`) and compare the new entry's contents with
their steps and gaps. Report one of:

- it fills a gap;
- it is a better or extra source for a step (usually a `companion` item), or
  should replace an item;
- no change. Expect this most of the time: the user's time is limited (at most
  one paper every week or two), so an addition must earn its place.

Change a path only after the user agrees (`save_learning_path` with the whole
path). Skip silently when there are no paths or none is on the topic.
Wished books are not owned, so they never go into a path.
