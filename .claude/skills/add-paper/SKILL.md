---
name: add-paper
description: Add scientific papers to the user's bookshelf catalog, from PDFs in the papers folder or from a DOI, arXiv or IACR ePrint link, and place them in learning paths. Use when the user shares a paper or preprint, says "add this paper", asks what to read for a topic in the research literature, or when bookshelf scan lists new PDFs in ~/Papers.
---

# Add a paper

A paper is a catalog entry with a `paper` object (`venue`, `doi`, `arxiv`,
`eprint`). It is listed apart from books and searched with them. PDFs live in
`~/Papers` (`papers_root`). Everything written is in English. Use the
`bookshelf` MCP server in write mode and confirm before writing.

## Get the PDF

Only free, legitimate sources: the authors' page, arXiv, IACR ePrint, an open
publisher. State file name, source and size and ask before downloading; never
overwrite. ePrint refuses automated requests: give the user the link and let
them save it to `~/Papers`. Name files `Author Year - Short title.pdf`.

## Describe

Read the first pages for title, authors, year, venue, identifiers and
abstract. Then:

- `paper`: what is known of venue and identifiers; leave the rest out.
- `description`: two or three sentences in your own words.
- `area` and `topics` from `list_taxonomy`; `level`.
- `toc`: the numbered sections, `page_start` as printed.
- `copies`: `{"format":"pdf","file_path":"~/Papers/<name>.pdf","page_offset":n}`
  (PDF page = printed page + n; 0 if pages start at 1).
- `relations`: `prerequisite` or `companion` to owned books when clear.

`add_book`, then `bookshelf index-pages` and `bookshelf embed`.

## Learning paths

Offer to add it where the reader is ready for it: read the path with
`learning_paths`, then `save_learning_path` with the whole path and the new item
(no `entry` for the whole paper).

## After adding

- **Books:** always look for the owned books that teach what the paper covers
  (`search`, `get_toc`) and propose `companion` links (`relate_books`) for the
  closest one or two, so each book's page shows its papers.
- **Paths:** follow "When something new arrives" in the `learning-path` skill.
