---
name: quiz
description: Quiz the user on a chapter they read, some time after reading it, and store the questions, their answers and the feedback. Use when the user says "quiz me", asks to review or test what they read, when a scheduled review is due, or when they finish a chapter and may want one scheduled.
---

# Review questions

Uses the `bookshelf` MCP server: `quizzes`, `schedule_quiz`, `record_quiz`
(usage tools, no write mode needed).

## Scheduling

When the user finishes a chapter (exercise sections do not count), offer to
schedule a quiz (`schedule_quiz`, default in a week). Accept a no. A chapter
without notes is quizzed only if they ask.

When a reading session starts, call `quizzes` with `due: true` and mention the
oldest one only. Overdue quizzes must not pile up.

## Quizzing

1. Pick the chapter: the one they name, else the oldest due.
2. Read their notes on it (`get_notes`) and the past quizzes (`quizzes` with
   `book` and `entry`). Do not show the past questions first.
3. Ask 3 to 5 questions, **one at a time**, built from their notes: above all
   the points you corrected, the doubts they raised and what they missed last
   time. They answer by voice or text, in Spanish or English; "I don't know" is
   fine. Check facts against the book (`locate_in_pdf`) when you are unsure.
4. After each answer give short, honest feedback: what was right, what was
   missing or wrong, and the section or page to reread.
5. At the end store every question with `record_quiz`: the question, their
   answer in their own words and language (speech noise removed, as in
   `reading-notes`; empty when they did not know), `lang`, the outcome
   (`good`, `partial`, `missed`), your feedback in English with any correction,
   and the section.
6. Show the result and the next date. No scores, streaks or praise.

If they stop halfway, store the questions they answered, only if they agree.
