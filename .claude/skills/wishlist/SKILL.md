---
name: wishlist
description: Keep the user's wish list of books they may buy and help decide what to buy — add a book to the list, mark one as bought, or rank the list when they mention a sale or offer (Springer, CRC Press…). Use when the user says "wish list", "I want this book someday", "Springer has a sale", "what should I buy", or "I bought" a wished book.
---

# Wish list

A wished book is a normal catalog entry with `wish` set and no copies. It is
not owned: search, browse, counts, study plans and learning paths leave it out.
Use the `bookshelf` MCP server in write mode. Confirm before writing.

## Add

Follow `add-book-from-url` (or `-from-photo`) for metadata, contents and
classification, but with `"copies": []` and
`"wish": {"priority": "high|medium|low", "note": "why it is wanted"}`. The table
of contents matters: it is what later comparisons use. Ask for the priority if
the user did not say; default medium.

## Decide on an offer

1. `browse` with `wishlist: true` (and `publisher` for a publisher's sale; CRC
   books may be listed under Routledge or Taylor & Francis).
2. `learning_paths`, then each path with its gaps.
3. For the likely candidates, compare `get_toc` with what is owned (`search`
   for the main chapter topics).
4. Recommend: for each, the gap or path step it serves, how much it repeats
   owned books, and its priority. Say which to skip and why.

Prices are not stored: use the ones the user gives.

## Bought

`update_book` with `copies` (and `page_offset` for a PDF, see
`add-book-from-pdf`). The wish is removed. Offer to add it to a learning path.

## Priority

When adding a wish, propose the priority and say why: the path gap or step it
would serve (see "When something new arrives" in the `learning-path` skill) and
how much it repeats owned books. The user decides; put the reason in the note.
After a path changes, check whether any wish deserves a different priority and
suggest it.
