---
name: reading-progress
description: Record how far the user is in the books they are reading. Use when the user says they are starting a chapter, finished (or skipped) a chapter, section, book or paper, asks to undo that, or asks how far they are or what is left.
---

# Reading progress

One record per book, shared by the book page and every learning path.

1. Find the book (`browse`, or the books in `reading_log`) and the entries
   (`get_toc`). If "chapter 3" could mean several books, ask which.
2. `mark_progress` with TOC entry ids: `done`, `skipped` (left out on purpose,
   removed from the percentage) or `pending` to undo. No entries means the
   whole book or paper. Only record what the user says.
3. Reply with the new percentage and, if the entry is in a path
   (`learning_paths`), what comes next.
4. If the user says they are starting a chapter, or one is next after what they
   finished, check `get_toc` for `links` under it and mention them in a line or
   two: what it connects to, how, and whether they have read the other side
   (offer a refresher if so). Starting a chapter marks nothing.

5. `mark_progress` and `mark_path_progress` return `follow_ups` whose target
   was just finished. Ask whether each is settled, and close it
   (`update_follow_up`) only on a yes. `get_toc` returns the open ones of a
   chapter: mention them when the user starts it.

Asked what is pending, list `follow_ups`.

Marking a first chapter logs the book as reading. At 100% offer to log it as
finished (`log_reading`). The percentage is pages covered, not mastery.
Sections titled "Exercises" or "Problems" count for neither: a chapter is done
without them, though they can still be marked.
