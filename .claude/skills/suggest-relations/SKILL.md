---
name: suggest-relations
description: Propose non-obvious relations between books and papers in the bookshelf catalog — a chapter in one that connects to a chapter in another — for the user to approve one by one. Use when the user asks to "suggest relations", "find connections", "what links to this book", to enrich the relation graph, or after adding books when they want them connected.
---

# Suggest relations

Relations are sparse on purpose. One is worth storing only when the user could
not have guessed it from the two titles. Topic neighbours already appear on
book pages and in `related_books`; do not repeat them.

Use the `bookshelf` MCP server in write mode (this repository's `.mcp.json`).

## The bar

Every suggestion must pass all of these:

- **Not already visible**: these two chapters are not linked yet, and it is not
  simply two books on the same subject. A shared topic is fine only if the link itself is
  surprising. "Both cover elliptic curves" fails.
- **Anchored on both sides**: a chapter or section of each (for a paper with no
  TOC, the paper).
- **Says what one gives the other**: the same technique in another field, a
  proof of what the other assumes, the theory behind a tool, a different goal
  for the same question.
- **Honest about evidence**: say for each side whether you read the pages or go
  by the table of contents. A link resting on contents only is allowed.

At most three per book. Finding none is a normal result: say so rather than
lowering the bar.

## 1. Scope

A book or paper the user names, the ones just added (`browse` with
`sort: added`), or a session over the whole library. For a session, work
through a few books at a time.

## 2. Find candidates

1. `get_book` and `get_toc` of the source; `related_books` to see what is
   already connected or obvious.
2. Pick its distinctive ideas and techniques (random walks, continued
   fractions, Fourier analysis), not its subject.
3. Trace each elsewhere with `search` (English, synonyms, and a short natural
   description when `semantic` is on) and `search_pages`. Look first at other
   areas and topics.

Search rank is not evidence: the closest matches are usually the obvious ones.

## 3. Check

Where there is a PDF, read the few pages involved (`search_pages`,
`locate_in_pdf`) before claiming what they say. Drop the candidate if they do
not support it.

## 4. Propose

Number them, most surprising first, each as:

> **Book A** §x ↔ **Book B** §y
> One or two sentences: the connection and what the reader gains.
> Evidence: pages read (which) or contents only.

The user approves one by one. Never write an unapproved relation, and do not
propose a rejected one again in the session.

## 5. Save

`relate_books` for each approved one, with `from_entry` and `to_entry` (chapter
label, title or id; leave one out only for a paper without TOC). That stores a
chapter link: the book page marks the chapter, and Claude mentions it when the
user gets there. A pair can have several links; saving the same two chapters
again rewrites the note.

Kind is usually `companion`; `prerequisite`, `follow_up` and `alternative`
describe whole books, so use them only when that holds beyond the one chapter.

The `note` says how the two connect, readable from either book, ending with the
evidence:

```
The same continued fraction step finds Shor's period and recovers a small RSA key. (pages read)
```

Use `(contents only)` when that is the case.
