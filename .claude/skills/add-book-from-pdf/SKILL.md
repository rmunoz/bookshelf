---
name: add-book-from-pdf
description: Add a book to the user's bookshelf catalog, or complete an existing entry, from a PDF — the whole book or just its front matter / table-of-contents pages — extracting metadata from the title and copyright pages and a structured TOC. Use when the user shares or points to a PDF of a book, says "here is the index/TOC of…", or asks to add or fill in a table of contents from a file.
---

# Add a book (or its TOC) from a PDF

Everything written into the catalog is in English. The catalog is reached
through the `bookshelf` MCP server (write mode in this repository); if it is
not available, use `go run ./cmd/bookshelf …`.

## 1. Read the front matter

Read the PDF with the Read tool, a few pages at a time (`pages: "1-12"`, at
most 20 pages per call):

- **Title page / copyright page** (first ~6 pages): title, subtitle, edition,
  authors, publisher, year, ISBNs (print and electronic; record the one
  matching the user's copy, the other in `review_notes` if unsure), series.
- **Contents**: find where it starts and ends (often pages 5–20, longer for
  big books). Read it in chunks until the last entry (usually the index).
  Scanned PDFs work too: read the page images carefully.

If the Read tool cannot render PDFs here (it asks for poppler), get the text
layer with macOS PDFKit instead:
`swift .claude/skills/add-book-from-pdf/pdf-text.swift <file.pdf> [first] [last]`.
It prints one block per page; a scanned PDF without OCR prints nothing.

Note the offset between printed page numbers and PDF page numbers: TOC
`page_start` must be the **printed** page number, as in the book. Record the
offset on the PDF copy as `page_offset` (PDF page = printed page + offset,
e.g. printed page 1 on PDF page 15 → 14), so `locate_in_pdf` can later send
Claude straight to the pages of any chapter.

## 2. Build the TOC

- Keep labels exactly ("Chapter 3" → label "3"; "3.2"; "A"; "II").
- Kinds: `part`, `chapter`, `section`, `appendix`. Nest sections (and
  subsections, up to 3 levels) under their chapter.
- `page_start` for every entry that has one.
- Skip noise (Cover, Copyright, Dedication, Index); keep Preface or
  Introduction only when substantive; keep appendices.
- Never invent or "fix" titles; preserve the book's wording and math
  notation in plain text (`L^2`, `R^n`).
- Long TOCs: build it incrementally and double-check the count of chapters
  against the contents pages before saving.

## 3. New book or existing one?

`get_book` with the ISBN, and `browse` with the title as `text`.

- **Exists**: show what would change (e.g. "adds 214 TOC entries; adds PDF
  copy") and call `update_book` with only the changed fields (`toc`,
  `copies` — include the existing copies too, since the field is replaced).
- **New**: follow the classification, description, relations and
  confirmation steps of the `add-book-from-url` skill (area and topics from
  `list_taxonomy`, level, own-words description, copies, review notes).

The PDF itself is a digital copy: add `{"format": "pdf", "file_path": "<path>",
"page_offset": <n>}` to `copies` unless the user says it is not theirs to keep.
PDFs live in the user's `pdf_root` folder (`~/Books`): store the path
**relative to it** (`crypto/vol1.pdf`); use an absolute path only for a file
outside the folder. `scan_library` lists the PDFs there that are not in the
catalog yet, which is the natural to-do list for an intake session; it also
reports moved files, whose `file_path` should be updated.

## 4. Confirm, then write

Show the compact summary (title, authors, ISBN, area › topics, level, copies,
TOC counts, uncertainties) and write only after the user confirms. Report
the short id and any warnings. Then index the PDF's text with `bookshelf index-pages` (Bash; only new or
changed files are processed, so run it once after the batch) and refresh
semantic search with `bookshelf embed` (Bash; it embeds only
new or changed items and takes seconds). If it reports that Ollama is not
reachable, say so in one line and carry on: text search still works.

Before adding, check the wish list too (`browse` with `wishlist: true`): if the
book is there, the user bought it — `update_book` with its copies instead.

## After adding

- **Paths:** follow "When something new arrives" in the `learning-path` skill.
- **Papers:** check the papers (`browse` with `papers: true`) for any this book
  explains or builds on, and propose `companion` links (`relate_books`).
