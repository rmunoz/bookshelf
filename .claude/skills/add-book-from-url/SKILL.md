---
name: add-book-from-url
description: Add one or more books to the user's bookshelf catalog from publisher or store pages (Springer, O'Reilly, Manning, Cambridge, MIT Press, AMS, Amazon, Goodreads…) or from bare ISBNs, extracting metadata and the table of contents and classifying them against the existing taxonomy. Use whenever the user pastes a book link or ISBN and wants it in their library, says "add this book", "I bought…", "catalog these", or similar — even if they don't name the skill.
---

# Add a book from a URL or ISBN

Goal: a complete, accurate book document in the catalog with as little typing
from the user as possible. Everything you write into the catalog is in
English.

The catalog is reached through the `bookshelf` MCP server (write mode in this
repository). If its tools are not available, fall back to the CLI:
`go run ./cmd/bookshelf …` (`lookup`, `topics`, `add --json -`, `relate`).

## 1. Gather

For each book:

1. **Read the page** the user gave. Plain web fetching is blocked by some
   publishers (Springer redirects fetchers to a login/cookie gate): use the
   built-in browser instead — navigate, decline optional cookies ("Reject
   optional cookies"), then read the page text. From publisher pages take:
   title, subtitle, edition, authors/editors, publisher, year, ISBNs (prefer
   the edition the user owns — ask if print/eBook ISBNs differ and it
   matters), page count, series, and the **table of contents**.
   - Springer: the "Bibliographic information" block has hardcover/eBook
     ISBNs, edition number, series and page count; "Table of contents"
     lists chapter titles with page ranges but **without chapter numbers**
     (number them 1..n when the book numbers its chapters, and skip the
     Front/Back Matter rows). Long books paginate the list ("Show all").
     Chapter pages show only the abstract, not the sections.
     Section-level TOCs are in the *Front Matter* PDF
     (`/content/pdf/bfm:<eBook ISBN>/1`, about 20 pages, free); fetching it
     is a download, so ask the user first — or offer `add-book-from-pdf` if
     they own the PDF. `curl` gets a bot-detection "Client Challenge" page
     instead of the PDF: do not try to get around it. Instead, with a
     Springer page open in the built-in browser, run
     [`pdf-text.js`](pdf-text.js) (set `PDF_URL`) with `javascript_tool`:
     it fetches the PDF in the page and returns its text. The "Contents"
     pages come last. Word spaces are often lost and symbols (σ, μ, ×) come
     out as control characters: restore them, keep printed typos, and put
     any guess in `review_notes`.
   - Cambridge (`cambridge.org/highereducation/books/…` or `/core/books/…`):
     the "Contents" tab lists chapters with page ranges only; the printed
     contents pages need an account. The free front matter, with the full
     contents, is at
     `https://assets.cambridge.org/<ISBN-13 digits 1–8>/<digits 9–13>/frontmatter/<ISBN-13>_frontmatter.pdf`
     (e.g. `97805218/65715/frontmatter/9780521865715_frontmatter.pdf`). It is
     a download: ask first (a link the user sends counts). `curl` gets it
     directly; `pdf-text.js` misreads its fonts, so read it with
     [`../add-book-from-pdf/pdf-text.swift`](../add-book-from-pdf/pdf-text.swift).
     Two-column layout can move page numbers after a run of titles; pair
     them in order and check against the chapter page ranges.
   - O'Reilly/Manning: the TOC is on the page (chapters and sections).
   - Store pages rarely have a TOC: say so and offer `add-book-from-pdf`.
2. **`lookup_isbn`** to fill gaps (it may also return a TOC from Open Library).
3. **Check for duplicates**: `get_book` with the ISBN, and `browse` with
   `text` set to the title. If the book exists, offer to update it instead
   (`update_book`), e.g. to add a PDF copy or a missing TOC.

## 2. Build the document

- **TOC**: keep labels exactly as printed ("3", "3.2", "A", "II"); use kinds
  `part`, `chapter`, `section`, `appendix`; nest sections under chapters;
  include `page_start` when known. Include every level the source gives (up
  to 3). Skip noise entries (Cover, Copyright, Index, About the Author);
  keep Preface/Introduction only if they carry content, and appendices
  always. Never invent entries.
- **Classification** — call `list_taxonomy` first:
  - `area`: one of the existing areas.
  - `topics`: 1–4 existing topic slugs, most specific that fit; first one is
    primary (or set `primary_topic`). If nothing fits, propose a new topic
    (name, slug, parent, one-line scope note) and create it with
    `manage_topics` only after the user agrees. Prefer a subtopic of an
    existing topic over a new top-level one. Fiction: genre topics
    (e.g. `epic-fantasy`), not plot themes.
  - `level` (technical books): introductory / intermediate / advanced /
    reference, judged from the TOC, the preface and the publisher's audience
    statement.
- **description**: one or two sentences in your own words on what the book
  covers and its approach. Do not copy the publisher blurb.
- **prerequisites**: short free text for technical books.
- **copies**: ask which formats the user owns (physical, PDF…) and, for PDFs,
  the file path — unless they already said.
- **series**: fiction series with position, or an academic series
  (e.g. "Undergraduate Texts in Mathematics") without position.
- Anything uncertain → `needs_review: true` with one `review_notes` line per
  doubt ("Section page numbers missing", "Could be 2nd or 3rd edition").

## 3. Relations

Relations are deliberately sparse. Reading order by level is already implied
by each book's `level`, `topics` and `prerequisites` text (the web graph links
books through shared topics, and `learning-path` orders steps from those), so
do not encode "introductory before advanced" as edges. Most books get no
relation at all.

Search the catalog (`search` with the book's main subjects) and propose a
relation only when it says something level and topics cannot:

- `prerequisite`: book B assumes the content of *this specific* book A
  (e.g. volume II referring to volume I), not "any introduction to X".
- `follow_up`: sequels, numbered volumes, "Part II" of the same work.
- `new_edition`: two editions of the same book.
- `alternative`: same material at the same level, read one or the other.
- `companion`: clear pairings, e.g. a problem book for a text, or one book
  developing in depth what the other covers in a chapter. Add a `note` saying
  which chapters.

When in doubt, leave it out.

## 4. Confirm, then write

Show the user a compact summary before writing anything:

```
Linear Algebra Done Right (4th ed., 2024) — Sheldon Axler · Springer
ISBN 9783031410253 · mathematics › linear-algebra ★ · introductory
Copies: physical, pdf (~/Books/axler-ladr-4e.pdf)
TOC: 9 chapters, 42 sections, pages ✓
New topics: none
Relations: —
Needs review: —
```

For several books, use one table. After the user confirms: `manage_topics`
(new topics) → `add_book` → `relate_books`. Report each saved book's short id
and any warnings returned. Ask only about what you could not determine.
Then refresh semantic search with `bookshelf embed` (Bash; it embeds only
new or changed items and takes seconds). If it reports that Ollama is not
reachable, say so in one line and carry on: text search still works.

Before adding, check the wish list too (`browse` with `wishlist: true`): if the
book is there, the user bought it — `update_book` with its copies instead.

## After adding

- **Paths:** follow "When something new arrives" in the `learning-path` skill.
- **Papers:** check the papers (`browse` with `papers: true`) for any this book
  explains or builds on, and propose `companion` links (`relate_books`).
