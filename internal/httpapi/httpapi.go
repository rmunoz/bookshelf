// Package httpapi serves a read-only JSON API over the catalog and the
// embedded web UI (DESIGN.md §11). It never writes to the catalog.
package httpapi

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

// Options configures the server.
type Options struct {
	// Static is the web UI to serve at /. Nil serves only the API.
	Static fs.FS
	// Covers lets the UI show cover images, fetched from Open Library by ISBN
	// the first time and then served from CoverDir.
	Covers bool
	// CoverDir is where downloaded covers are cached. Empty disables the
	// cache and the UI draws covers instead.
	CoverDir string
	// CoverURL overrides the Open Library covers endpoint (tests).
	CoverURL string
	// PDFRoot is pdf_root from the config: relative file paths of PDF copies
	// resolve against it. Empty disables serving PDFs and page search hits
	// still work, without links to the files.
	PDFRoot string
	Version string
	Logger  *slog.Logger
}

// Handler returns the HTTP handler: the API under /api/ and the UI at /.
func Handler(svc *catalog.Service, o Options) http.Handler {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	h := &handler{svc: svc, opts: o}
	if o.Covers && o.CoverDir != "" {
		h.covers = newCoverCache(o.CoverDir, o.CoverURL)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/config", h.config)
	mux.HandleFunc("GET /api/stats", h.stats)
	mux.HandleFunc("GET /api/taxonomy", h.taxonomy)
	mux.HandleFunc("GET /api/books", h.books)
	mux.HandleFunc("GET /api/books/{ref}", h.book)
	mux.HandleFunc("GET /api/books/{ref}/related", h.related)
	mux.HandleFunc("GET /api/books/{ref}/usage", h.usage)
	mux.HandleFunc("GET /api/reading", h.readingLog)
	mux.HandleFunc("GET /api/review", h.reviewQueue)
	mux.HandleFunc("GET /api/continue", h.continueReading)
	mux.HandleFunc("GET /api/paths", h.paths)
	mux.HandleFunc("GET /api/paths/{ref}", h.path)
	mux.HandleFunc("GET /api/notes", h.recentNotes)
	mux.HandleFunc("GET /api/followups", h.followUps)
	mux.HandleFunc("GET /api/reviews", h.reviews)
	mux.HandleFunc("GET /api/activity", h.activity)
	mux.HandleFunc("GET /api/search", h.search)
	mux.HandleFunc("GET /api/search/pages", h.searchPages)
	mux.HandleFunc("GET /api/books/{ref}/pdf", h.pdf)
	mux.HandleFunc("GET /api/graph", h.graph)
	mux.HandleFunc("GET /api/covers/{isbn}", h.cover)
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) {
		h.fail(w, r, http.StatusNotFound, errors.New("no such endpoint"))
	})
	if o.Static != nil {
		mux.Handle("GET /", http.FileServerFS(o.Static))
	}
	return securityHeaders(mux)
}

type handler struct {
	svc    *catalog.Service
	opts   Options
	covers *coverCache
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (h *handler) reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		h.opts.Logger.Error("encode response", "err", err)
	}
}

func (h *handler) fail(w http.ResponseWriter, r *http.Request, code int, err error) {
	if code >= 500 {
		h.opts.Logger.Error("request failed", "path", r.URL.Path, "err", err)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (h *handler) failFor(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, catalog.ErrNotFound) {
		h.fail(w, r, http.StatusNotFound, err)
		return
	}
	h.fail(w, r, http.StatusInternalServerError, err)
}

func (h *handler) config(w http.ResponseWriter, _ *http.Request) {
	h.reply(w, map[string]any{
		"version":        h.opts.Version,
		"covers":         h.covers != nil,
		"levels":         catalog.Levels,
		"formats":        catalog.Formats,
		"relation_kinds": catalog.RelationKinds,
		"reading":        catalog.ReadingStatuses,
	})
}

func (h *handler) stats(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Stats(r.Context())
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, st)
}

func (h *handler) taxonomy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	areas, err := h.svc.ListAreas(ctx)
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	tree, err := h.svc.TopicTree(ctx, "")
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"areas": areas, "topics": nonNil(tree)})
}

func filterFrom(r *http.Request) catalog.Filter {
	q := r.URL.Query()
	return catalog.Filter{
		Area:        q.Get("area"),
		Topic:       q.Get("topic"),
		Level:       catalog.Level(q.Get("level")),
		Format:      catalog.Format(q.Get("format")),
		NeedsReview: q.Get("needs_review") == "true",
		Text:        q.Get("text"),
		Reading:     catalog.ReadingStatus(q.Get("reading")),
		Wished:      q.Get("wished") == "true",
		Publisher:   q.Get("publisher"),
		Kind:        q.Get("kind"),
		Sort:        q.Get("sort"),
	}
}

func (h *handler) books(w http.ResponseWriter, r *http.Request) {
	books, err := h.svc.ListBooks(r.Context(), filterFrom(r))
	if _, bad := errors.AsType[*catalog.ValidationError](err); bad {
		h.fail(w, r, http.StatusBadRequest, err)
		return
	}
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"count": len(books), "books": books})
}

func (h *handler) book(w http.ResponseWriter, r *http.Request) {
	b, err := h.svc.FindBook(r.Context(), r.PathValue("ref"))
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, publicBook(b))
}

// publicBook hides local file paths: the UI only needs to know a PDF exists.
func publicBook(b catalog.Book) catalog.Book {
	copies := make([]catalog.Copy, len(b.Copies))
	for i, c := range b.Copies {
		c.FilePath = ""
		copies[i] = c
	}
	b.Copies = copies
	return b
}

func (h *handler) related(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	b, err := h.svc.FindBook(ctx, r.PathValue("ref"))
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	rel, err := h.svc.RelatedBooks(ctx, b.ID, intParam(r, "limit", 12))
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	links, err := h.svc.BookLinks(ctx, b.ID)
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"related": rel, "links": links})
}

func (h *handler) usage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	b, err := h.svc.FindBook(ctx, r.PathValue("ref"))
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	readings, err := h.svc.Readings(ctx, b.ID)
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	notes, err := h.svc.Notes(ctx, b.ID)
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	progress, err := h.svc.BookProgress(ctx, b.ID)
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	reviews, err := h.svc.Reviews(r.Context(), catalog.ReviewFilter{Book: b.ID, History: true})
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"readings": nonNil(readings), "notes": nonNil(notes), "progress": progress, "reviews": reviews})
}

func (h *handler) reviewQueue(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ReviewQueue(r.Context())
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"books": items})
}

func (h *handler) readingLog(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ReadingLog(r.Context(), catalog.ReadingStatus(r.URL.Query().Get("status")))
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"log": items})
}

func (h *handler) continueReading(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ContinueReading(r.Context())
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"books": items})
}

func (h *handler) paths(w http.ResponseWriter, r *http.Request) {
	paths, err := h.svc.Paths(r.Context())
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"paths": nonNil(paths)})
}

func (h *handler) path(w http.ResponseWriter, r *http.Request) {
	id, err := h.svc.FindPath(r.Context(), r.PathValue("ref"))
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	p, err := h.svc.GetPath(r.Context(), id)
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, p)
}

func (h *handler) recentNotes(w http.ResponseWriter, r *http.Request) {
	notes, err := h.svc.RecentNotes(r.Context(), intParam(r, "limit", 30))
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"notes": nonNil(notes)})
}

func (h *handler) followUps(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.FollowUps(r.Context(), catalog.FollowUpFilter{Status: catalog.FollowUpOpen})
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"follow_ups": items})
}

// reviews returns the reviews that are due, oldest first. Questions and
// answers stay out: they are in a book's usage.
func (h *handler) reviews(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.Reviews(r.Context(), catalog.ReviewFilter{Due: true})
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"reviews": items})
}

// activity returns the days with something done in the last year or so.
func (h *handler) activity(w http.ResponseWriter, r *http.Request) {
	// 53 weeks cover the grid whatever day of the week it is.
	days, err := h.svc.Activity(r.Context(), time.Now().AddDate(0, 0, -53*7).Format(time.DateOnly))
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, map[string]any{"days": days})
}

func (h *handler) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	if query == "" {
		h.fail(w, r, http.StatusBadRequest, errors.New("missing q"))
		return
	}
	res, err := h.svc.SearchDetailed(r.Context(), catalog.SearchOptions{
		Query: query, Filter: filterFrom(r), Limit: intParam(r, "limit", 30), EntriesPerBook: intParam(r, "entries", 5),
		Mode: r.URL.Query().Get("mode"),
	})
	if err != nil {
		h.fail(w, r, http.StatusBadRequest, err)
		return
	}
	h.reply(w, map[string]any{"count": len(res.Results), "results": res.Results, "semantic": res.Semantic})
}

func (h *handler) searchPages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	if query == "" {
		h.fail(w, r, http.StatusBadRequest, errors.New("missing q"))
		return
	}
	res, err := h.svc.SearchPages(r.Context(), catalog.PageSearchOptions{
		Query: query, Filter: filterFrom(r), Book: q.Get("book"),
		Limit: intParam(r, "limit", 8), PagesPerBook: intParam(r, "pages", 5),
	})
	if err != nil {
		h.fail(w, r, http.StatusBadRequest, err)
		return
	}
	h.reply(w, map[string]any{"count": len(res), "results": nonNil(res), "pdf": h.opts.PDFRoot != ""})
}

// pdf streams the PDF copy of a book so the browser's own viewer can open it
// (Range requests work, so a page deep in a large book loads quickly). Only
// the file registered on the book's PDF copy is ever served, never a path
// from the request.
func (h *handler) pdf(w http.ResponseWriter, r *http.Request) {
	loc, err := h.svc.LocateInPDF(r.Context(), r.PathValue("ref"), "", h.opts.PDFRoot)
	switch {
	case errors.Is(err, catalog.ErrNoPDF):
		h.fail(w, r, http.StatusNotFound, err)
		return
	case err != nil:
		h.failFor(w, r, err)
		return
	case !loc.Found || !strings.EqualFold(filepath.Ext(loc.Path), ".pdf"):
		h.fail(w, r, http.StatusNotFound, errors.New("the PDF file is not available"))
		return
	}
	f, err := os.Open(loc.Path)
	if err != nil {
		h.fail(w, r, http.StatusNotFound, errors.New("the PDF file is not available"))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		h.fail(w, r, http.StatusNotFound, errors.New("the PDF file is not available"))
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func (h *handler) graph(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	o := catalog.GraphOptions{
		Area: q.Get("area"), Topic: q.Get("topic"), Mode: q.Get("mode"),
		Neighbors: intParam(r, "neighbors", 15),
	}
	if v, err := strconv.ParseFloat(q.Get("min_similarity"), 64); err == nil {
		o.MinSimilarity = v
	}
	if ref := q.Get("book"); ref != "" {
		b, err := h.svc.FindBook(ctx, ref)
		if err != nil {
			h.failFor(w, r, err)
			return
		}
		o.Book = b.ID
	}
	g, err := h.svc.Graph(ctx, o)
	if err != nil {
		h.failFor(w, r, err)
		return
	}
	h.reply(w, g)
}

func intParam(r *http.Request, name string, def int) int {
	if n, err := strconv.Atoi(r.URL.Query().Get(name)); err == nil && n > 0 {
		return min(n, 500)
	}
	return def
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
