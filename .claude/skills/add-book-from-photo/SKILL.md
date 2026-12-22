---
name: add-book-from-photo
description: Add physical books to the user's bookshelf catalog from photos — a cover, a copyright page, or a shelf of spines — identifying each book, looking up its ISBN and metadata, and adding it as a physical copy. Use when the user shares a photo or screenshot of books, a shelf or a cover and wants them catalogued ("add these", "here is my new shelf", "I bought these").
---

# Add books from a photo

Goal: catalogue physical books with minimal typing. A photo gives identity;
metadata and TOCs come from lookups, publisher pages or the user. Everything
written into the catalog is in English.

Use the `bookshelf` MCP server in write mode (this repository's `.mcp.json`).

## 1. Identify

Read the image(s) with the Read tool. For each visible book, note what you
can read with confidence: title, author(s), publisher logo, edition, series
(spine colour and design help, e.g. yellow Springer GTM/UTM). Use:

- **Back cover / copyright page**: the ISBN — best case; read it digit by
  digit and check its checksum.
- **Cover**: title, subtitle, authors, edition.
- **Spines**: title and author, often abbreviated; publisher at the bottom.

List anything you cannot read with confidence and ask; do not guess titles.
For a long shelf, confirm the list of identified books with the user before
doing lookups ("I read 14 spines; 2 unclear: …").

## 2. Look up

For each book:

1. If there is an ISBN: `lookup_isbn`. Otherwise search the web for the
   title + author + publisher to find the ISBN of the edition shown (ask if
   several editions are plausible and it matters).
2. Check duplicates: `get_book` with the ISBN and `browse` with the title.
   If the book exists, offer to add a physical copy to it instead.
3. For technical books, get the TOC the same way as `add-book-from-url`
   (publisher page; Springer front matter after asking to download). If no
   TOC is available, leave it out and set `needs_review` with the note "TOC
   missing — photograph the contents pages or add from PDF". The user can
   send photos of the contents pages: read them like a PDF TOC
   (`add-book-from-pdf` rules: labels exactly as printed, printed page
   numbers, nest sections).

## 3. Classify and confirm

Classify against `list_taxonomy` as in `add-book-from-url` (area, 1–4
existing topics, level, own-words description). Copies: `{"format":
"physical"}`. Show one table for the whole batch:

```
#  Title (ed., year) — Author            ISBN           Topics ★          Level   TOC
1  Algebra (3rd, 2002) — Lang            9780387953854  abstract-algebra  adv.    ✓ 21 ch.
2  Naive Set Theory — Halmos             9780387900926  set-theory        intro   — needs review
```

Write only after the user confirms (they may drop rows): `manage_topics` for
agreed new topics → `add_book` per book → `relate_books` for clear relations.
Report the short ids and anything left for review. Then refresh semantic search with `bookshelf embed` (Bash; it embeds only
new or changed items and takes seconds). If it reports that Ollama is not
reachable, say so in one line and carry on: text search still works.

Before adding, check the wish list too (`browse` with `wishlist: true`): if the
book is there, the user bought it — `update_book` with its copies instead.

## After adding

- **Paths:** follow "When something new arrives" in the `learning-path` skill.
- **Papers:** check the papers (`browse` with `papers: true`) for any this book
  explains or builds on, and propose `companion` links (`relate_books`).
