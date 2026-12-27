---
name: reading-notes
description: Record the user's reading notes in the bookshelf catalog from a dictated (voice) or typed reflection about a book and chapter they are reading, keeping their own words and language (Spanish or English) and adding an English rendering for search. Use when the user says they are reading a book, wants to "take notes", "consolidate what I read", "dictate a reflection", or starts a session by naming a book and chapter and then thinks out loud.
---

# Reading notes from a voice or typed session

The user thinks out loud (often by voice) about a book they are reading. You
turn that into notes in the catalog, through the `bookshelf` MCP server (the
usage tools `add_note`, `get_notes`, `log_reading` need no write mode). The
audio is never kept: only the transcription matters.

Talk to the user in the language they use. The note keeps their language;
everything else in the catalog stays English.

## 1. Set the context

At the start the user names the book and the chapter. Resolve them:

- Book: `browse` with `text` or `search` (English terms), or an ISBN/short id.
  If several books fit, ask which one.
- Chapter or section: `get_toc` (use `max_depth` 1 or 2) and pick the entry;
  `add_note`'s `entry` accepts its label ("3.2"), exact title or id. If the
  user moves to another chapter later, switch the entry; do not ask again
  unless it is ambiguous.
- If `get_toc` returns `links` for that chapter or its sections, say in a line
  or two what each connects to and how. Offer to open the other pages
  (`locate_in_pdf`), or, when `read` is true, to refresh the idea, with
  `get_notes` on the other book if there are any. Once per chapter; then go on.
- Mention the book, chapter and the language you will assume in one line, and
  continue. Do not ask for confirmation of every note.
- If the book's reading status is not "reading", offer once to log it
  (`log_reading`); only do it if they say yes.

Check `get_notes` for the book first when useful, so you can connect what they
say now with what they already wrote.

## 2. Turn speech into a note

Each reflection (a thought that stands on its own; split long dictations by
idea) becomes one note:

- `text`: the user's words, **in the language they spoke**. Fix transcription
  damage (punctuation, capitalization, paragraph breaks, obvious mis-heard
  words) and remove speech noise: filler words used as tics ("¿no?", "pues",
  "bueno", "o sea", "um", "you know"), hums, hesitations, silence markers,
  stutters and repeated false starts. Remove a word only when the sentence
  means the same without it: keep a real question, and keep hedges that show
  doubt ("creo que", "maybe"). Never summarize, never rephrase, never
  "improve", never translate. Keep their first person, tone and way of putting
  things. Technical terms they said in English inside Spanish stay as said.
- `lang`: `es` or `en`, the main language of the text.
- `text_en`: when `lang` is not `en`, an accurate English rendering (faithful,
  plain, keeping technical terms). It is only used to find the note by
  meaning and words, so favor accuracy over style. Omit it for English notes.
- `source`: `voice` for dictations, `typed` for typed text.
- `page`: the printed page, only if the user says it.
- `entry`: the chapter or section from step 1.

If something in the transcription is unclear (a name, a formula), keep their
wording and flag it to the user instead of guessing silently.

## 3. Save and echo

Call `add_note` as you go, once per reflection, then reply briefly: what was
saved (the cleaned text, in their language) and under which chapter. One short
line, no summaries, no praise. Fix a note when they say it is wrong
(`bookshelf notes edit` from the CLI, or add a corrected note and say which
one to delete).

Only record things the user said as their reflection. Instructions, questions
to you and chit-chat are not notes; answer those normally.

When the session's notes are saved or corrected, refresh semantic search with
`bookshelf embed` (Bash; it embeds only new or changed items). `add_note` does
not do it, so without this step a note is found by its words but not by its
meaning. If Ollama is not running, say so; the notes are saved either way.

## 4. Follow-ups

When the session ends, collect what the user said they wanted to come back to:
a topic to go deeper into (`deeper`), something they did not understand
(`question`), or work to do, such as exercises or drawing a mechanism
(`practice`). Take only what they actually said; your own corrections are not
follow-ups.

1. Read `follow_ups` for the book first, so nothing is listed twice.
2. For each candidate, look for what covers it (`search`, `search_pages`,
   including this book's own chapters and exercise sections). If nothing owned
   does, say so and offer the wish list.
3. Show the list, one line each with its pointer, and let the user keep or drop
   each one. Save the kept ones in one `add_follow_ups` call: `text` in
   English, `note_id` from the note that says it.

If there is nothing, say nothing. An open question may be answered on the spot;
close it (`update_follow_up`) only when the user says they are satisfied.

## 5. Later: synthesis

Summaries, slides or chapter digests are derived work: read the notes with
`get_notes`, quote `body` (the original), and never store the generated
summary as a note. When you cite a note to the user, use their language.
