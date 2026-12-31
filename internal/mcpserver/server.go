// Package mcpserver exposes the catalog to Claude as an MCP server.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/lookup"
)

const instructions = `bookshelf is the user's personal library catalog: several hundred books they own (physical and PDF), mostly in English — mathematics, computer science, physics, philosophy and fiction — with tables of contents for technical books.

When the user asks about, or wants to learn, a technical, mathematical, scientific or philosophical topic, call search and briefly mention owned books and chapters that are clearly relevant ("you own X; chapter 4 covers this"). Search terms must be in English even if the conversation is not; expand the query with synonyms and related terms using FTS5 syntax, e.g. "hilbert space" OR "inner product space" OR "functional analysis". Do not mention the library when nothing relevant is found, and do not interrupt unrelated tasks.

Work in levels to save context: search (compact hits) → get_book (metadata) → get_toc (only for the few books you will discuss; use max_depth 1 for chapters only). Use list_taxonomy to see areas and topics, and browse to list books by area/topic/level.

Book references accept a full id, the short id (last 8 characters) or an ISBN.

The user's reading log and notes are kept apart from the catalog: reading_log shows what they are reading, want to read or have finished, and get_notes what they wrote about a book or chapter (in the language they wrote it, with an English rendering for search when it is not English; search also finds their notes). Use them to connect new questions to what they already read. Only call log_reading or add_note when the user asks you to record something.

Scientific papers are entries with a paper object: search covers them, browse and counts list books unless papers=true. A paper can be a learning path item.

Books on the wish list are not owned: search, browse and counts leave them out. browse with wishlist=true lists them (check it too before adding a book). In write mode, add_book with a wish object and no copies adds one; update_book with copies marks it bought.

Saved learning paths (ordered steps through chapters of owned books, with progress, also shown in the web UI) are in learning_paths: check them when the user asks what to read next or where they are. Call save_learning_path only after the user has seen the path and agreed, and mark_path_progress only when they say what they finished.

When the user owns a PDF of a book and wants to go into a chapter or section (explain it, work through it, check a definition), call locate_in_pdf and read just those pages of the file with your file reading tool; do not read whole books. To find where a concept is actually discussed inside the PDFs (not just in titles and chapter names), call search_pages: it matches the text of every indexed PDF page and returns the PDF page, printed page and section, ready to read.

get_toc and related_books return links: chapters of this book that connect to a chapter of another, with how, and whether the user has read the other side. When the user starts, is reading or is about to start a chapter that has links, say so in a line or two; offer to open the other pages, or to refresh the idea if they already read it.

Follow-ups are what the user said they wanted to come back to (a topic, an open question, practice), each with the owned chapter that covers it. get_toc returns the open ones of a chapter: mention them in a line when the user starts it. follow_ups lists them when the user asks what is pending. mark_progress and mark_path_progress return those whose target was just finished: ask whether each is settled. Add one only after the user has kept it, and close one only when they say so.

Reviews bring a chapter back some time after it was read. When the user finishes a chapter (exercise sections do not count), offer to schedule one and accept a no. When a reading session starts, call quizzes with due=true and mention the oldest one, only that one. To quiz: read the chapter's notes and its past quizzes (quizzes with book and entry), ask 3 to 5 questions one at a time, above all on points you corrected or they missed, give feedback after each with the section to reread, and at the end store all of them with record_quiz. A chapter without notes is reviewed only on request.`

const writeInstructions = `

Write tools are enabled (intake and curation session). Always reuse existing topics (list_taxonomy) before creating new ones, and show the user what you are about to add or change before calling add_book, update_book, manage_topics or relate_books.`

// Options configures the server.
type Options struct {
	Version    string
	Write      bool   // expose write tools
	PDFRoot    string // resolves relative PDF paths (pdf_root in config.toml)
	PapersRoot string // second folder for scan_library
}

// New builds the MCP server.
func New(svc *catalog.Service, o Options) *mcp.Server {
	instr := instructions
	if o.Write {
		instr += writeInstructions
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "bookshelf", Version: o.Version}, &mcp.ServerOptions{Instructions: instr})
	h := &handlers{svc: svc, lookup: lookup.New(), pdfRoot: o.PDFRoot, papersRoot: o.PapersRoot}

	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "search",
		Description: "Search the user's books: titles, authors, topics, descriptions and every table-of-contents entry. Returns matching books with their best matching chapters/sections and the user's own notes that match (a book also appears when only its notes do). Use English terms and FTS5 syntax: \"exact phrase\", OR, NOT, prefix*. Plain words must all match (falling back to any). When the library is embedded (semantic: \"on\" in the result), it also matches by meaning, so a short natural-language description of the topic works too; match tells how each book was found.",
		Annotations: readOnly,
	}, h.search)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_book",
		Description: "Full metadata of one book (authors, topics, level, copies, description, relations) without its table of contents.",
		Annotations: readOnly,
	}, h.getBook)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_toc",
		Description: "Table of contents of one book, or the subtree under one entry. Use max_depth 1 for chapters only.",
		Annotations: readOnly,
	}, h.getTOC)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "browse",
		Description: "List books (compact) filtered by area, topic (includes subtopics), level, format or text in title/author. Paginated.",
		Annotations: readOnly,
	}, h.browse)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "review_queue",
		Description: "Books flagged for review, each with the notes on what was uncertain and the fields that are empty.",
		Annotations: readOnly,
	}, h.reviewQueue)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_taxonomy",
		Description: "Areas and the hierarchical topic vocabulary, with book counts and scope notes.",
		Annotations: readOnly,
	}, h.listTaxonomy)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "related_books",
		Description: "Books related to one book: explicit relations in both directions (prerequisites, follow-ups, companions, alternatives, editions) and the closest books by shared or nearby topics.",
		Annotations: readOnly,
	}, h.relatedBooks)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "reading_log",
		Description: "The user's reading log: each book's latest reading status (want, reading, finished, abandoned, reference) with dates and rating, most recent first.",
		Annotations: readOnly,
	}, h.readingLog)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_notes",
		Description: "The user's notes on one book (with the chapter/section they refer to), or their most recent notes across all books.",
		Annotations: readOnly,
	}, h.getNotes)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "locate_in_pdf",
		Description: "Where a book, or one chapter/section of it, is in the user's PDF copy: the local file path and the PDF page range to read (printed pages are converted with the copy's page_offset when known; otherwise follow the hint). Then read only those pages of the file with your file reading tool.",
		Annotations: readOnly,
	}, h.locateInPDF)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "search_pages",
		Description: "Full-text search inside the text of the user's PDFs, page by page (only books indexed with `bookshelf index-pages`). Use English terms and FTS5 syntax: \"exact phrase\", OR, NOT, prefix*. Returns books with their best matching pages: PDF page (to read with your file tool), printed page and the section it falls in, with a snippet. Use it to find where something is discussed or defined; use search for books and chapters.",
		Annotations: readOnly,
	}, h.searchPages)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "scan_library",
		Description: "Compare the user's PDF folders (books and papers) with the catalog: PDFs not in the catalog yet (candidates for add-book-from-pdf), registered files that moved or went missing, and PDF copies not indexed for search_pages. Read-only.",
		Annotations: readOnly,
	}, h.scanLibrary)
	// Usage writes touch only the reading log and notes, never the catalog.
	mcp.AddTool(s, &mcp.Tool{
		Name:        "log_reading",
		Description: "Record where a book stands for the user: want, reading, finished, abandoned or reference, with an optional date (YYYY-MM-DD or YYYY-MM, default today) and rating 1–5. Only when the user asks.",
	}, h.logReading)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_note",
		Description: "Add a note from the user to a book, optionally attached to a TOC entry (label such as \"3.2\", exact title, or entry id). Keep the user's words and language (text, lang); when it is not English also pass an English rendering (text_en). Only when the user asks.",
	}, h.addNote)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_follow_ups",
		Description: "Record things the user wants to come back to, taken from their notes or words. Search the library first and set target_book/target_entry to what covers each one, or leave them empty when nothing owned does. Only the ones the user has seen and kept.",
	}, h.addFollowUps)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "follow_ups",
		Description: "The user's follow-ups: what they wanted to come back to and what covers it. Open ones by default.",
		Annotations: readOnly,
	}, h.followUps)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_follow_up",
		Description: "Close (done or dropped), reopen or repoint a follow-up. Only when the user says so.",
	}, h.updateFollowUp)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "quizzes",
		Description: "Chapters to be quizzed on again (review questions), oldest due first, with the next date and how the last quiz went. With book and entry it also returns every past quiz with the questions, the user's answers and the feedback; do not show those to the user before asking a new quiz.",
		Annotations: readOnly,
	}, h.reviews)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "schedule_quiz",
		Description: "Schedule a quiz on a chapter (default in a week), move it to another date, or drop it. Only when the user says so.",
	}, h.scheduleReview)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "record_quiz",
		Description: "Store a finished quiz: every question, the user's answer in their words and language, the outcome and the feedback given. Plans the next quiz and returns its date.",
	}, h.recordReview)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "learning_paths",
		Description: "The user's saved learning paths. Without path: every path with its progress and next item. With path (id, short id or title): its steps and items, with item ids, chapters, pages and what is done.",
		Annotations: readOnly,
	}, h.learningPaths)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "save_learning_path",
		Description: "Save a learning path, or replace one when id is given (send the whole path; items that stay keep their progress). One item per chapter or section, using TOC entry ids from get_toc; things that are not in an owned book go in task, with url. Only after the user has seen the path and agreed.",
	}, h.savePath)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "mark_progress",
		Description: "Record what the user finished or skipped in a book (chapters, sections or the whole book), or set it pending again; returns the percentage. Learning paths share this record. Only when the user says so.",
	}, h.markProgress)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "book_progress",
		Description: "How far the user got in a book: percentage and the TOC entry ids done or skipped.",
		Annotations: readOnly,
	}, h.bookProgress)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "mark_path_progress",
		Description: "Record what the user finished in a learning path: item ids (short ids work) or step numbers. undo marks them pending again. Only when the user says so.",
	}, h.markPath)

	if o.Write {
		mcp.AddTool(s, &mcp.Tool{
			Name:        "lookup_isbn",
			Description: "Fetch public metadata for an ISBN (Open Library, Google Books) as a draft book document. Area, topics, level and copies are left empty.",
			Annotations: readOnly,
		}, h.lookupISBN)
		mcp.AddTool(s, &mcp.Tool{
			Name:        "add_book",
			Description: "Add a book from a book document. " + documentHelp,
		}, h.addBook)
		mcp.AddTool(s, &mcp.Tool{
			Name:        "update_book",
			Description: "Update a book with a partial document: every top-level field given replaces the stored one (e.g. {\"toc\": [...]} replaces the whole TOC; {\"topics\": [...]} replaces all topics). Keep TOC entry ids when editing an existing TOC.",
		}, h.updateBook)
		mcp.AddTool(s, &mcp.Tool{
			Name:        "manage_topics",
			Description: "Create, update (rename/move/describe), merge or delete topics. Topics are a controlled vocabulary: prefer reusing and merging over creating near-duplicates. Slugs are lowercase-dashed; a parent must be in the same area.",
		}, h.manageTopics)
		mcp.AddTool(s, &mcp.Tool{
			Name:        "relate_books",
			Description: "Add or remove a relation from one book to another. Kinds: prerequisite (from before to), follow_up (to continues from), companion, alternative, new_edition (to is newer). With from_entry and/or to_entry it links those chapters instead, note required; a pair can have several.",
		}, h.relateBooks)
	}
	return s
}

// Run serves over stdio until the client disconnects.
func Run(ctx context.Context, svc *catalog.Service, o Options) error {
	return New(svc, o).Run(ctx, &mcp.StdioTransport{})
}

const documentHelp = `Fields: title (required), subtitle, edition, authors [{name, role: author|editor|translator}], publisher, published_year, isbn13/isbn10, language (default "en"), page_count, area (slug, required), topics [slugs, must exist], primary_topic, level (introductory|intermediate|advanced|reference), description (short, own words), prerequisites, series {name, position}, copies [{format: physical|pdf|epub|other, file_path, url}], toc [{kind: part|chapter|section|appendix|front|back, label, title, page_start, page_end, children: [...]}], relations [{kind, book_id, note, links [{from_entry, to_entry, note}]}] (keep existing links when rewriting relations), source_url, needs_review, review_notes [strings: what is uncertain].`

// result returns v as compact JSON text only. Structured content would send
// the same payload twice and double its cost in the model's context.
func result(v any) (*mcp.CallToolResult, any, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
}

type handlers struct {
	svc        *catalog.Service
	lookup     *lookup.Client
	pdfRoot    string
	papersRoot string
}

// --- read tools ------------------------------------------------------------

type searchIn struct {
	Query          string `json:"query" jsonschema:"English search terms; FTS5 syntax allowed"`
	Area           string `json:"area,omitempty" jsonschema:"area slug filter"`
	Topic          string `json:"topic,omitempty" jsonschema:"topic slug filter (includes subtopics)"`
	Level          string `json:"level,omitempty" jsonschema:"introductory, intermediate, advanced or reference"`
	Format         string `json:"format,omitempty" jsonschema:"physical, pdf, epub or other"`
	Limit          int    `json:"limit,omitempty" jsonschema:"maximum books (default 8)"`
	EntriesPerBook int    `json:"entries_per_book,omitempty" jsonschema:"maximum TOC entries per book (default 5)"`
	Mode           string `json:"mode,omitempty" jsonschema:"text (words only), meaning (semantic only) or empty for both"`
}

func (h *handlers) search(ctx context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, any, error) {
	if in.Limit == 0 {
		in.Limit = 8
	}
	res, err := h.svc.SearchDetailed(ctx, catalog.SearchOptions{
		Query: in.Query, Limit: in.Limit, EntriesPerBook: in.EntriesPerBook, Mode: in.Mode,
		Filter: catalog.Filter{Area: in.Area, Topic: in.Topic, Level: catalog.Level(in.Level), Format: catalog.Format(in.Format)},
	})
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{"results": res.Results, "count": len(res.Results), "semantic": res.Semantic}
	if res.SemanticError != "" {
		out["semantic_error"] = res.SemanticError
	}
	return result(out)
}

type bookRef struct {
	Book string `json:"book" jsonschema:"book id, short id (last 8 characters) or ISBN"`
}

func (h *handlers) getBook(ctx context.Context, _ *mcp.CallToolRequest, in bookRef) (*mcp.CallToolResult, any, error) {
	b, err := h.svc.FindBook(ctx, in.Book)
	if err != nil {
		return nil, nil, err
	}
	n := catalog.SummaryOf(b).TOCEntries
	b.TOC = nil
	out := map[string]any{"book": b, "toc_entries": n}
	if rs, err := h.svc.Readings(ctx, b.ID); err == nil && len(rs) > 0 {
		out["reading"] = rs[0]
	}
	if notes, err := h.svc.Notes(ctx, b.ID); err == nil && len(notes) > 0 {
		out["notes"] = len(notes)
	}
	return result(out)
}

type tocIn struct {
	Book     string `json:"book" jsonschema:"book id, short id or ISBN"`
	EntryID  string `json:"entry_id,omitempty" jsonschema:"only the subtree under this TOC entry id"`
	MaxDepth int    `json:"max_depth,omitempty" jsonschema:"levels to include (1 = chapters only); 0 for all"`
}

func (h *handlers) getTOC(ctx context.Context, _ *mcp.CallToolRequest, in tocIn) (*mcp.CallToolResult, any, error) {
	b, err := h.svc.FindBook(ctx, in.Book)
	if err != nil {
		return nil, nil, err
	}
	var o catalog.TOCOptions
	o.MaxDepth = in.MaxDepth
	if in.EntryID != "" {
		if o.EntryID, err = uuid.Parse(in.EntryID); err != nil {
			return nil, nil, fmt.Errorf("entry_id: %w", err)
		}
	}
	toc, err := h.svc.GetTOC(ctx, b.ID, o)
	if err != nil {
		return nil, nil, err
	}
	links, err := h.svc.BookLinks(ctx, b.ID)
	if err != nil {
		return nil, nil, err
	}
	if o.EntryID != uuid.Nil() {
		// The whole subtree, whatever max_depth cut off.
		full, err := h.svc.GetTOC(ctx, b.ID, catalog.TOCOptions{EntryID: o.EntryID})
		if err != nil {
			return nil, nil, err
		}
		links = catalog.LinksUnder(links, full[0])
	}
	followUps, err := h.svc.FollowUps(ctx, catalog.FollowUpFilter{Status: catalog.FollowUpOpen, Book: b.ID})
	if err != nil {
		return nil, nil, err
	}
	if o.EntryID != uuid.Nil() {
		full, err := h.svc.GetTOC(ctx, b.ID, catalog.TOCOptions{EntryID: o.EntryID})
		if err != nil {
			return nil, nil, err
		}
		followUps = catalog.FollowUpsUnder(followUps, b.ID, full[0])
	}
	out := map[string]any{"book_id": b.ID, "title": b.Title, "toc": toc}
	if len(links) > 0 {
		out["links"] = links
	}
	if len(followUps) > 0 {
		out["follow_ups"] = followUps
	}
	return result(out)
}

type browseIn struct {
	Area        string `json:"area,omitempty" jsonschema:"area slug"`
	Topic       string `json:"topic,omitempty" jsonschema:"topic slug (includes subtopics)"`
	Level       string `json:"level,omitempty" jsonschema:"introductory, intermediate, advanced or reference"`
	Format      string `json:"format,omitempty" jsonschema:"physical, pdf, epub or other"`
	Text        string `json:"text,omitempty" jsonschema:"substring of title, subtitle or author"`
	NeedsReview bool   `json:"needs_review,omitempty" jsonschema:"only books flagged for review"`
	Reading     string `json:"reading,omitempty" jsonschema:"latest reading status: want, reading, finished, abandoned, reference, or none"`
	Wishlist    bool   `json:"wishlist,omitempty" jsonschema:"list the wish list (books not owned) instead of the library"`
	Publisher   string `json:"publisher,omitempty" jsonschema:"substring of the publisher name"`
	Papers      bool   `json:"papers,omitempty" jsonschema:"list the scientific papers instead of the books"`
	Limit       int    `json:"limit,omitempty" jsonschema:"page size (default 50)"`
	Sort        string `json:"sort,omitempty" jsonschema:"added: most recently added first (default: by title)"`
	Offset      int    `json:"offset,omitempty" jsonschema:"items to skip"`
}

func (h *handlers) browse(ctx context.Context, _ *mcp.CallToolRequest, in browseIn) (*mcp.CallToolResult, any, error) {
	kind := ""
	if in.Papers {
		kind = catalog.KindPaper
	}
	books, err := h.svc.ListBooks(ctx, catalog.Filter{
		Kind: kind,
		Area: in.Area, Topic: in.Topic, Level: catalog.Level(in.Level), Format: catalog.Format(in.Format),
		Text: in.Text, NeedsReview: in.NeedsReview, Reading: catalog.ReadingStatus(in.Reading),
		Wished: in.Wishlist, Publisher: in.Publisher, Sort: in.Sort,
	})
	if err != nil {
		return nil, nil, err
	}
	if in.Limit <= 0 {
		in.Limit = 50
	}
	total := len(books)
	start := min(max(in.Offset, 0), total)
	end := min(start+in.Limit, total)
	return result(map[string]any{"books": books[start:end], "total": total, "offset": start})
}

func (h *handlers) reviewQueue(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
	queue, err := h.svc.ReviewQueue(ctx)
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"books": queue, "total": len(queue)})
}

type taxonomyIn struct {
	Area string `json:"area,omitempty" jsonschema:"only this area"`
}

func (h *handlers) listTaxonomy(ctx context.Context, _ *mcp.CallToolRequest, in taxonomyIn) (*mcp.CallToolResult, any, error) {
	areas, err := h.svc.ListAreas(ctx)
	if err != nil {
		return nil, nil, err
	}
	tree, err := h.svc.TopicTree(ctx, in.Area)
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"areas": areas, "topics": tree})
}

func (h *handlers) relatedBooks(ctx context.Context, _ *mcp.CallToolRequest, in bookRef) (*mcp.CallToolResult, any, error) {
	b, err := h.svc.FindBook(ctx, in.Book)
	if err != nil {
		return nil, nil, err
	}
	near, err := h.svc.RelatedBooks(ctx, b.ID, 8)
	if err != nil {
		return nil, nil, err
	}
	type nearBook struct {
		ID           uuid.UUID `json:"id"`
		Title        string    `json:"title"`
		Score        float64   `json:"score"`
		SharedTopics []string  `json:"shared_topics,omitempty"`
		NearTopics   []string  `json:"near_topics,omitempty"`
	}
	byTopic := []nearBook{}
	for _, r := range near {
		if len(r.SharedTopics)+len(r.NearTopics) > 0 {
			byTopic = append(byTopic, nearBook{r.Book.ID, r.Book.Title, float64(int(r.Score*100)) / 100, r.SharedTopics, r.NearTopics})
		}
	}
	links, err := h.svc.BookLinks(ctx, b.ID)
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{
		"book_id": b.ID, "title": b.Title, "outgoing": b.Relations, "incoming": b.IncomingRelations, "links": links, "by_topic": byTopic,
	})
}

type readingLogIn struct {
	Status string `json:"status,omitempty" jsonschema:"only this latest status: want, reading, finished, abandoned or reference"`
}

func (h *handlers) readingLog(ctx context.Context, _ *mcp.CallToolRequest, in readingLogIn) (*mcp.CallToolResult, any, error) {
	items, err := h.svc.ReadingLog(ctx, catalog.ReadingStatus(in.Status))
	if err != nil {
		return nil, nil, err
	}
	type entry struct {
		BookID  uuid.UUID       `json:"book_id"`
		Title   string          `json:"title"`
		Area    string          `json:"area"`
		Read    catalog.Reading `json:"reading"`
		Percent *int            `json:"percent,omitempty"`
	}
	out := make([]entry, len(items))
	for i, it := range items {
		it.Reading.BookID = uuid.UUID{}
		out[i] = entry{it.Book.ID, it.Book.Title, it.Book.Area, it.Reading, it.Percent}
	}
	return result(map[string]any{"log": out, "count": len(out)})
}

type notesIn struct {
	Book  string `json:"book,omitempty" jsonschema:"book id, short id or ISBN; empty for the most recent notes"`
	Limit int    `json:"limit,omitempty" jsonschema:"recent notes: how many (default 20)"`
}

func (h *handlers) getNotes(ctx context.Context, _ *mcp.CallToolRequest, in notesIn) (*mcp.CallToolResult, any, error) {
	if in.Book == "" {
		notes, err := h.svc.RecentNotes(ctx, in.Limit)
		if err != nil {
			return nil, nil, err
		}
		return result(map[string]any{"notes": notes})
	}
	b, err := h.svc.FindBook(ctx, in.Book)
	if err != nil {
		return nil, nil, err
	}
	notes, err := h.svc.Notes(ctx, b.ID)
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"book_id": b.ID, "title": b.Title, "notes": notes})
}

type locateIn struct {
	Book  string `json:"book" jsonschema:"book id, short id or ISBN"`
	Entry string `json:"entry,omitempty" jsonschema:"TOC entry: label such as \"3.2\", exact title, or entry id; empty for the whole book"`
}

func (h *handlers) locateInPDF(ctx context.Context, _ *mcp.CallToolRequest, in locateIn) (*mcp.CallToolResult, any, error) {
	loc, err := h.svc.LocateInPDF(ctx, in.Book, in.Entry, h.pdfRoot)
	if err != nil {
		return nil, nil, err
	}
	return result(loc)
}

type searchPagesIn struct {
	Query        string `json:"query" jsonschema:"English search terms; FTS5 syntax allowed"`
	Book         string `json:"book,omitempty" jsonschema:"limit to one book: id, short id or ISBN"`
	Area         string `json:"area,omitempty" jsonschema:"area slug filter"`
	Topic        string `json:"topic,omitempty" jsonschema:"topic slug filter (includes subtopics)"`
	Limit        int    `json:"limit,omitempty" jsonschema:"maximum books (default 8)"`
	PagesPerBook int    `json:"pages_per_book,omitempty" jsonschema:"maximum pages per book (default 5)"`
}

func (h *handlers) searchPages(ctx context.Context, _ *mcp.CallToolRequest, in searchPagesIn) (*mcp.CallToolResult, any, error) {
	res, err := h.svc.SearchPages(ctx, catalog.PageSearchOptions{
		Query: in.Query, Book: in.Book, Limit: in.Limit, PagesPerBook: in.PagesPerBook,
		Filter: catalog.Filter{Area: in.Area, Topic: in.Topic},
	})
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"results": res, "count": len(res)})
}

func (h *handlers) scanLibrary(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
	rep, err := h.svc.ScanLibrary(ctx, h.pdfRoot, h.papersRoot)
	if err != nil {
		return nil, nil, err
	}
	return result(rep)
}

type logReadingIn struct {
	Book   string `json:"book" jsonschema:"book id, short id or ISBN"`
	Status string `json:"status" jsonschema:"want, reading, finished, abandoned or reference"`
	Date   string `json:"date,omitempty" jsonschema:"YYYY-MM-DD or YYYY-MM; default today"`
	Rating int    `json:"rating,omitempty" jsonschema:"1 to 5"`
	Again  bool   `json:"again,omitempty" jsonschema:"start a new reading (a re-read)"`
}

func (h *handlers) logReading(ctx context.Context, _ *mcp.CallToolRequest, in logReadingIn) (*mcp.CallToolResult, any, error) {
	b, err := h.svc.FindBook(ctx, in.Book)
	if err != nil {
		return nil, nil, err
	}
	r, err := h.svc.SetReading(ctx, b.ID, catalog.ReadingChange{
		Status: catalog.ReadingStatus(in.Status), Date: in.Date, Rating: in.Rating, New: in.Again,
	})
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"title": b.Title, "reading": r})
}

type addNoteIn struct {
	Book   string `json:"book" jsonschema:"book id, short id or ISBN"`
	Entry  string `json:"entry,omitempty" jsonschema:"TOC entry: label (\"3.2\"), exact title or id"`
	Text   string `json:"text" jsonschema:"the note in the user's own words and language, only cleaned up for punctuation and paragraphs (never rewritten)"`
	Lang   string `json:"lang,omitempty" jsonschema:"language of text, ISO 639-1 (\"es\", \"en\"); default en"`
	TextEN string `json:"text_en,omitempty" jsonschema:"English rendering of text when it is not English; used only to find the note by meaning and words"`
	Source string `json:"source,omitempty" jsonschema:"typed (default), voice (dictated and transcribed) or other"`
	Page   int    `json:"page,omitempty" jsonschema:"printed page the note refers to"`
}

func (h *handlers) addNote(ctx context.Context, _ *mcp.CallToolRequest, in addNoteIn) (*mcp.CallToolResult, any, error) {
	b, err := h.svc.FindBook(ctx, in.Book)
	if err != nil {
		return nil, nil, err
	}
	n, err := h.svc.AddNote(ctx, b.ID, catalog.NoteInput{Entry: in.Entry, Body: in.Text, Lang: in.Lang, BodyEN: in.TextEN, Source: in.Source, Page: in.Page})
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"added": n.ID, "title": b.Title, "entry": strings.TrimSpace(n.EntryLabel + " " + n.EntryTitle), "lang": n.Lang, "source": n.Source})
}

type pathsIn struct {
	Path string `json:"path,omitempty" jsonschema:"path id, short id or title; empty to list all"`
}

func (h *handlers) learningPaths(ctx context.Context, _ *mcp.CallToolRequest, in pathsIn) (*mcp.CallToolResult, any, error) {
	if in.Path == "" {
		paths, err := h.svc.Paths(ctx)
		if err != nil {
			return nil, nil, err
		}
		return result(map[string]any{"paths": paths, "count": len(paths)})
	}
	id, err := h.svc.FindPath(ctx, in.Path)
	if err != nil {
		return nil, nil, err
	}
	p, err := h.svc.GetPath(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return result(p)
}

func (h *handlers) savePath(ctx context.Context, _ *mcp.CallToolRequest, in catalog.PathInput) (*mcp.CallToolResult, any, error) {
	p, err := h.svc.SavePath(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"saved": p.ID, "title": p.Title, "steps": len(p.Steps), "items": p.Total, "done": p.Done})
}

type markPathIn struct {
	Path  string   `json:"path" jsonschema:"path id, short id or title"`
	Items []string `json:"items" jsonschema:"item ids or step numbers"`
	Undo  bool     `json:"undo,omitempty" jsonschema:"mark as pending instead of done"`
	Date  string   `json:"date,omitempty" jsonschema:"YYYY-MM-DD or YYYY-MM; default today"`
}

func (h *handlers) markPath(ctx context.Context, _ *mcp.CallToolRequest, in markPathIn) (*mcp.CallToolResult, any, error) {
	id, err := h.svc.FindPath(ctx, in.Path)
	if err != nil {
		return nil, nil, err
	}
	p, err := h.svc.MarkPath(ctx, id, catalog.ProgressChange{Items: in.Items, Done: !in.Undo, Date: in.Date})
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{"title": p.Title, "done": p.Done, "total": p.Total, "next": p.Next}
	if len(p.Ready) > 0 {
		out["follow_ups"] = p.Ready
	}
	return result(out)
}

type markProgressIn struct {
	Book    string   `json:"book" jsonschema:"book id, short id or ISBN"`
	Entries []string `json:"entries,omitempty" jsonschema:"TOC entry ids (preferred), labels or titles; empty for the whole book"`
	State   string   `json:"state,omitempty" jsonschema:"done (default), skipped or pending"`
	Date    string   `json:"date,omitempty" jsonschema:"YYYY-MM-DD or YYYY-MM; default today"`
}

func (h *handlers) markProgress(ctx context.Context, _ *mcp.CallToolRequest, in markProgressIn) (*mcp.CallToolResult, any, error) {
	b, err := h.svc.FindBook(ctx, in.Book)
	if err != nil {
		return nil, nil, err
	}
	if in.State == "" {
		in.State = string(catalog.ProgressDone)
	}
	p, err := h.svc.MarkProgress(ctx, b.ID, catalog.ProgressMark{Entries: in.Entries, State: catalog.ProgressState(in.State), Date: in.Date})
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{"title": b.Title, "percent": p.Percent}
	if len(p.Ready) > 0 {
		out["follow_ups"] = p.Ready
	}
	return result(out)
}

type bookProgressIn struct {
	Book string `json:"book" jsonschema:"book id, short id or ISBN"`
}

func (h *handlers) bookProgress(ctx context.Context, _ *mcp.CallToolRequest, in bookProgressIn) (*mcp.CallToolResult, any, error) {
	b, err := h.svc.FindBook(ctx, in.Book)
	if err != nil {
		return nil, nil, err
	}
	p, err := h.svc.BookProgress(ctx, b.ID)
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"title": b.Title, "progress": p})
}

type addFollowUpsIn struct {
	FollowUps []catalog.FollowUpInput `json:"follow_ups"`
}

func (h *handlers) addFollowUps(ctx context.Context, _ *mcp.CallToolRequest, in addFollowUpsIn) (*mcp.CallToolResult, any, error) {
	added, err := h.svc.AddFollowUps(ctx, in.FollowUps)
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"added": added})
}

type followUpsIn struct {
	Book   string `json:"book,omitempty" jsonschema:"only those from or about this book: id, short id or ISBN"`
	Status string `json:"status,omitempty" jsonschema:"open (default), done, dropped or all"`
}

func (h *handlers) followUps(ctx context.Context, _ *mcp.CallToolRequest, in followUpsIn) (*mcp.CallToolResult, any, error) {
	filter := catalog.FollowUpFilter{Status: catalog.FollowUpStatus(in.Status)}
	switch in.Status {
	case "":
		filter.Status = catalog.FollowUpOpen
	case "all":
		filter.Status = ""
	}
	if in.Book != "" {
		b, err := h.svc.FindBook(ctx, in.Book)
		if err != nil {
			return nil, nil, err
		}
		filter.Book = b.ID
	}
	items, err := h.svc.FollowUps(ctx, filter)
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"follow_ups": items, "count": len(items)})
}

type updateFollowUpIn struct {
	ID          string `json:"id" jsonschema:"follow-up id (short ids work)"`
	Status      string `json:"status,omitempty" jsonschema:"done, dropped or open"`
	Resolution  string `json:"resolution,omitempty" jsonschema:"one line in English on how it was settled"`
	TargetBook  string `json:"target_book,omitempty" jsonschema:"repoint it to this book or paper; none removes the target"`
	TargetEntry string `json:"target_entry,omitempty" jsonschema:"chapter or section of target_book"`
}

func (h *handlers) updateFollowUp(ctx context.Context, _ *mcp.CallToolRequest, in updateFollowUpIn) (*mcp.CallToolResult, any, error) {
	id, err := h.svc.FindFollowUp(ctx, in.ID)
	if err != nil {
		return nil, nil, err
	}
	f, err := h.svc.UpdateFollowUp(ctx, id, catalog.FollowUpChange{
		Status: catalog.FollowUpStatus(in.Status), Resolution: in.Resolution,
		TargetBook: in.TargetBook, TargetEntry: in.TargetEntry,
	})
	if err != nil {
		return nil, nil, err
	}
	return result(f)
}

type reviewsIn struct {
	Book  string `json:"book,omitempty" jsonschema:"only this book: id, short id or ISBN"`
	Entry string `json:"entry,omitempty" jsonschema:"with book: only this chapter, with its past quizzes"`
	Due   bool   `json:"due,omitempty" jsonschema:"only those due today or earlier"`
}

func (h *handlers) reviews(ctx context.Context, _ *mcp.CallToolRequest, in reviewsIn) (*mcp.CallToolResult, any, error) {
	filter := catalog.ReviewFilter{Due: in.Due, History: in.Book != "" && in.Entry != ""}
	if in.Book != "" {
		b, err := h.svc.FindBook(ctx, in.Book)
		if err != nil {
			return nil, nil, err
		}
		filter.Book = b.ID
	}
	items, err := h.svc.Reviews(ctx, filter)
	if err != nil {
		return nil, nil, err
	}
	if in.Entry != "" {
		if in.Book == "" {
			return nil, nil, errors.New("entry needs a book")
		}
		toc, err := h.svc.GetTOC(ctx, filter.Book, catalog.TOCOptions{})
		if err != nil {
			return nil, nil, err
		}
		e, ok := catalog.ResolveEntry(toc, in.Entry)
		if !ok {
			return nil, nil, fmt.Errorf("no TOC entry %q: %w", in.Entry, catalog.ErrNotFound)
		}
		items = slices.DeleteFunc(items, func(r catalog.Review) bool { return r.Entry == nil || r.Entry.ID != e.ID })
	}
	return result(map[string]any{"quizzes": items, "count": len(items)})
}

type scheduleReviewIn struct {
	Book  string `json:"book" jsonschema:"book or paper: id, short id or ISBN"`
	Entry string `json:"entry,omitempty" jsonschema:"chapter or section: entry id, label or exact title; empty for all of it"`
	Due   string `json:"due,omitempty" jsonschema:"YYYY-MM-DD; default a week from today"`
	Drop  bool   `json:"drop,omitempty" jsonschema:"stop reviewing it; past quizzes are kept"`
}

func (h *handlers) scheduleReview(ctx context.Context, _ *mcp.CallToolRequest, in scheduleReviewIn) (*mcp.CallToolResult, any, error) {
	var r catalog.Review
	var err error
	if in.Drop {
		r, err = h.svc.DropReview(ctx, in.Book, in.Entry)
	} else {
		r, err = h.svc.ScheduleReview(ctx, in.Book, in.Entry, in.Due)
	}
	if err != nil {
		return nil, nil, err
	}
	r.Sessions = nil
	return result(r)
}

type recordReviewIn struct {
	Book    string                `json:"book" jsonschema:"book or paper: id, short id or ISBN"`
	Entry   string                `json:"entry,omitempty" jsonschema:"chapter or section reviewed: entry id, label or exact title"`
	Date    string                `json:"date,omitempty" jsonschema:"YYYY-MM-DD; default today"`
	Answers []catalog.AnswerInput `json:"answers"`
}

func (h *handlers) recordReview(ctx context.Context, _ *mcp.CallToolRequest, in recordReviewIn) (*mcp.CallToolResult, any, error) {
	r, err := h.svc.RecordReview(ctx, in.Book, in.Entry, in.Date, in.Answers)
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"title": r.BookTitle, "next_due": r.Due, "result": r.Last})
}

// --- write tools -----------------------------------------------------------

type isbnIn struct {
	ISBN string `json:"isbn" jsonschema:"ISBN-10 or ISBN-13"`
}

func (h *handlers) lookupISBN(ctx context.Context, _ *mcp.CallToolRequest, in isbnIn) (*mcp.CallToolResult, any, error) {
	res, err := h.lookup.ISBN(ctx, in.ISBN)
	if err != nil {
		return nil, nil, err
	}
	return result(res)
}

type addIn struct {
	Document map[string]any `json:"document" jsonschema:"the book document"`
}

func (h *handlers) addBook(ctx context.Context, _ *mcp.CallToolRequest, in addIn) (*mcp.CallToolResult, any, error) {
	data, err := json.Marshal(in.Document)
	if err != nil {
		return nil, nil, err
	}
	b, err := catalog.DecodeBook(data)
	if err != nil {
		return nil, nil, err
	}
	res, err := h.svc.AddBook(ctx, b)
	if err != nil {
		return nil, nil, err
	}
	return result(res)
}

type updateIn struct {
	Book    string         `json:"book" jsonschema:"book id, short id or ISBN"`
	Changes map[string]any `json:"changes" jsonschema:"top-level fields to replace"`
}

func (h *handlers) updateBook(ctx context.Context, _ *mcp.CallToolRequest, in updateIn) (*mcp.CallToolResult, any, error) {
	cur, err := h.svc.FindBook(ctx, in.Book)
	if err != nil {
		return nil, nil, err
	}
	patch, err := json.Marshal(in.Changes)
	if err != nil {
		return nil, nil, err
	}
	b, res, err := h.svc.PatchBook(ctx, cur.ID, patch)
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"result": res, "book": catalog.SummaryOf(b)})
}

type topicsIn struct {
	Action      string  `json:"action" jsonschema:"create, update, merge or delete"`
	Slug        string  `json:"slug,omitempty" jsonschema:"topic to update/merge/delete; for create, optional (derived from name)"`
	Name        string  `json:"name,omitempty" jsonschema:"create: name; update: new name"`
	Area        string  `json:"area,omitempty" jsonschema:"create: area slug (required); update: move to this area"`
	Parent      *string `json:"parent,omitempty" jsonschema:"parent topic slug; on update, empty string moves to the top level"`
	Description string  `json:"description,omitempty" jsonschema:"scope note: what belongs in this topic"`
	NewSlug     string  `json:"new_slug,omitempty" jsonschema:"update: new slug"`
	Into        string  `json:"into,omitempty" jsonschema:"merge: target topic slug"`
}

func (h *handlers) manageTopics(ctx context.Context, _ *mcp.CallToolRequest, in topicsIn) (*mcp.CallToolResult, any, error) {
	switch in.Action {
	case "create":
		t := catalog.Topic{Slug: in.Slug, Name: in.Name, Area: in.Area, Description: in.Description}
		if in.Parent != nil {
			t.Parent = *in.Parent
		}
		t, err := h.svc.AddTopic(ctx, t)
		if err != nil {
			return nil, nil, err
		}
		return result(map[string]any{"created": t.Slug})
	case "update":
		var ch catalog.TopicChange
		str := func(s string) *string {
			if s == "" {
				return nil
			}
			return &s
		}
		ch.Name, ch.Area, ch.Description, ch.Slug, ch.Parent = str(in.Name), str(in.Area), str(in.Description), str(in.NewSlug), in.Parent
		if err := h.svc.UpdateTopic(ctx, in.Slug, ch); err != nil {
			return nil, nil, err
		}
		return result(map[string]any{"updated": in.Slug})
	case "merge":
		if err := h.svc.MergeTopic(ctx, in.Slug, in.Into); err != nil {
			return nil, nil, err
		}
		return result(map[string]any{"merged": in.Slug, "into": in.Into})
	case "delete":
		if err := h.svc.DeleteTopic(ctx, in.Slug); err != nil {
			return nil, nil, err
		}
		return result(map[string]any{"deleted": in.Slug})
	}
	return nil, nil, fmt.Errorf("unknown action %q (create, update, merge, delete)", in.Action)
}

type relateIn struct {
	From   string `json:"from" jsonschema:"book id, short id or ISBN"`
	Kind   string `json:"kind" jsonschema:"prerequisite, follow_up, companion, alternative or new_edition"`
	To     string `json:"to" jsonschema:"book id, short id or ISBN"`
	Note   string `json:"note,omitempty" jsonschema:"why they are related; with an entry, how the two chapters connect"`
	Remove bool   `json:"remove,omitempty" jsonschema:"remove the relation instead of adding it (with an entry, only that chapter link)"`

	FromEntry string `json:"from_entry,omitempty" jsonschema:"chapter or section of the from book: label (\"3.2\"), exact title or TOC entry id; makes this a chapter link"`
	ToEntry   string `json:"to_entry,omitempty" jsonschema:"chapter or section of the to book, like from_entry"`
}

func (h *handlers) relateBooks(ctx context.Context, _ *mcp.CallToolRequest, in relateIn) (*mcp.CallToolResult, any, error) {
	from, err := h.svc.FindBook(ctx, in.From)
	if err != nil {
		return nil, nil, err
	}
	to, err := h.svc.FindBook(ctx, in.To)
	if err != nil {
		return nil, nil, err
	}
	kind := catalog.RelationKind(in.Kind)
	chapters := in.FromEntry != "" || in.ToEntry != ""
	switch {
	case chapters && in.Remove:
		err = h.svc.UnlinkChapters(ctx, from.ID, kind, to.ID, in.FromEntry, in.ToEntry)
	case chapters:
		err = h.svc.LinkChapters(ctx, from.ID, kind, to.ID, in.FromEntry, in.ToEntry, in.Note)
	case in.Remove:
		err = h.svc.Unrelate(ctx, from.ID, kind, to.ID)
	default:
		err = h.svc.Relate(ctx, from.ID, kind, to.ID, in.Note)
	}
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"from": from.Title, "kind": kind, "to": to.Title, "removed": in.Remove})
}
