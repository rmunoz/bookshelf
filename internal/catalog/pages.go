package catalog

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/db"
)

// ErrNoPDFRoot means pdf_root is not configured.
var ErrNoPDFRoot = errors.New("pdf_root is not set: add pdf_root = \"~/Books\" to ~/.config/bookshelf/config.toml")

// --- scan --------------------------------------------------------------------

// ScanFile is a PDF found in the PDF folder.
type ScanFile struct {
	Path string `json:"path"` // relative to pdf_root
	Size int64  `json:"size"`
}

// ScanBook names a catalog book in a scan report.
type ScanBook struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
	Path  string    `json:"path,omitempty"` // the PDF copy's file_path as stored
}

// ScanMove is a book whose PDF is no longer at its registered path but was
// found, byte for byte, somewhere else in the folder.
type ScanMove struct {
	Book ScanBook `json:"book"`
	To   string   `json:"to"` // relative to pdf_root
}

// ScanReport compares the PDF folder with the catalog.
type ScanReport struct {
	Root       string     `json:"root"`
	Files      int        `json:"files"`      // PDFs found under the root
	Registered int        `json:"registered"` // of those, how many belong to a catalog copy
	New        []ScanFile `json:"new"`        // not in the catalog yet
	Moved      []ScanMove `json:"moved"`      // registered file missing, same content elsewhere
	Missing    []ScanBook `json:"missing"`    // registered file not found
	Unindexed  []ScanBook `json:"unindexed"`  // registered and found, page text not indexed (or file changed)
}

type pdfCopy struct {
	book    uuid.UUID
	rel     string // file_path as stored
	abs     string
	hasPath bool
}

// pdfCopies returns the first PDF copy with a file path of each book, as
// LocateInPDF picks it, with its resolved path.
func (s *Service) pdfCopies(ctx context.Context, root string) (map[uuid.UUID]pdfCopy, error) {
	rows, err := s.st.ListAllCopies(ctx)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]pdfCopy{}
	for _, c := range rows {
		id := c.BookID.UUID
		if c.Format != string(FormatPDF) || !c.FilePath.Valid || c.FilePath.String == "" {
			continue
		}
		if _, dup := out[id]; dup {
			continue
		}
		out[id] = pdfCopy{book: id, rel: c.FilePath.String, abs: filepath.Clean(resolvePath(c.FilePath.String, root)), hasPath: true}
	}
	return out, nil
}

func (s *Service) bookTitles(ctx context.Context) (map[uuid.UUID]string, error) {
	books, err := s.ListBooks(ctx, Filter{Kind: KindAny})
	if err != nil {
		return nil, err
	}
	m := make(map[uuid.UUID]string, len(books))
	for _, b := range books {
		m[b.ID] = b.Title
	}
	return m, nil
}

// ScanLibrary lists the PDFs under root (and any extra folders, such as the
// one for papers, whose files are named with that folder's prefix) that the catalog does not know yet,
// the registered files that went missing or moved, and those whose page text
// is not indexed. It never writes.
func (s *Service) ScanLibrary(ctx context.Context, root string, extra ...string) (ScanReport, error) {
	rep := ScanReport{New: []ScanFile{}, Moved: []ScanMove{}, Missing: []ScanBook{}, Unindexed: []ScanBook{}}
	if strings.TrimSpace(root) == "" {
		return rep, ErrNoPDFRoot
	}
	root = filepath.Clean(resolvePath(root, ""))
	rep.Root = root
	files, err := findPDFs(root)
	if err != nil {
		return rep, err
	}
	for _, dir := range extra {
		if dir == "" {
			continue
		}
		abs := filepath.Clean(resolvePath(dir, ""))
		if _, err := os.Stat(abs); abs == root || errors.Is(err, fs.ErrNotExist) {
			continue
		}
		more, err := findPDFs(abs)
		if err != nil {
			return rep, err
		}
		for _, f := range more {
			f.rel = filepath.Join(dir, f.rel) // the file_path to store
			files = append(files, f)
		}
	}
	rep.Files = len(files)

	copies, err := s.pdfCopies(ctx, root)
	if err != nil {
		return rep, err
	}
	titles, err := s.bookTitles(ctx)
	if err != nil {
		return rep, err
	}
	idx, err := s.st.ListPDFIndex(ctx)
	if err != nil {
		return rep, err
	}
	indexed := make(map[uuid.UUID]db.PdfIndex, len(idx))
	for _, r := range idx {
		indexed[r.BookID.UUID] = r
	}

	byPath := make(map[string]ScanFile, len(files))
	for _, f := range files {
		byPath[f.abs] = ScanFile{Path: f.rel, Size: f.size}
	}
	known := map[string]bool{}
	var missing []pdfCopy
	for _, c := range copies {
		known[c.abs] = true
		f, ok := byPath[c.abs]
		book := ScanBook{ID: c.book, Title: titles[c.book], Path: c.rel}
		if !ok {
			// Also absent outside the root (a path elsewhere on disk)?
			if _, err := os.Stat(c.abs); err != nil {
				missing = append(missing, c)
				rep.Missing = append(rep.Missing, book)
			}
			continue
		}
		rep.Registered++
		if r, has := indexed[c.book]; !has || r.FileSize != f.Size {
			rep.Unindexed = append(rep.Unindexed, book)
		}
	}

	// Unregistered files: a moved book (same content as a missing copy's
	// indexed file) or a new one.
	for _, f := range files {
		if known[f.abs] {
			continue
		}
		moved := false
		for i, c := range missing {
			r, has := indexed[c.book]
			if !has || r.FileSize != f.size {
				continue
			}
			if h, err := hashFile(f.abs); err == nil && h == r.FileHash {
				rep.Moved = append(rep.Moved, ScanMove{Book: ScanBook{ID: c.book, Title: titles[c.book], Path: c.rel}, To: f.rel})
				rep.Missing = slices.DeleteFunc(rep.Missing, func(b ScanBook) bool { return b.ID == c.book })
				missing = slices.Delete(missing, i, i+1)
				moved = true
				break
			}
		}
		if !moved {
			rep.New = append(rep.New, ScanFile{Path: f.rel, Size: f.size})
		}
	}
	slices.SortFunc(rep.Unindexed, func(a, b ScanBook) int { return cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)) })
	return rep, nil
}

type foundPDF struct {
	abs, rel string
	size     int64
}

// findPDFs walks root for *.pdf files, skipping hidden entries.
func findPDFs(root string) ([]foundPDF, error) {
	if _, err := os.Stat(root); err != nil {
		return nil, fmt.Errorf("pdf_root %s: %w", root, err)
	}
	var out []foundPDF
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != root && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !strings.EqualFold(filepath.Ext(d.Name()), ".pdf") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out = append(out, foundPDF{abs: p, rel: rel, size: info.Size()})
		return nil
	})
	slices.SortFunc(out, func(a, b foundPDF) int { return cmp.Compare(a.rel, b.rel) })
	return out, err
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// --- index -------------------------------------------------------------------

// IndexOptions configures IndexPages.
type IndexOptions struct {
	Force bool   // re-extract even when the file is unchanged
	Book  string // restrict to one book (id, short id or ISBN)
}

// IndexFailure is a book whose PDF could not be indexed.
type IndexFailure struct {
	Book  ScanBook `json:"book"`
	Error string   `json:"error"`
}

// IndexStats reports an IndexPages run.
type IndexStats struct {
	Books     int            `json:"books"`     // books with a PDF copy considered
	Indexed   int            `json:"indexed"`   // extracted and stored now
	Unchanged int            `json:"unchanged"` // file identical to the indexed one
	Pages     int            `json:"pages"`     // pages stored in this run
	Removed   int            `json:"removed"`   // index entries of books that lost their PDF
	Missing   []ScanBook     `json:"missing"`   // PDF file not found
	NoText    []ScanBook     `json:"no_text"`   // indexed but with almost no text (scanned?)
	Failed    []IndexFailure `json:"failed"`
}

// IndexPages extracts the text of every PDF copy and stores it page by page
// for full-text search (SearchPages). Unchanged files (same SHA-256) are
// skipped; progress, if set, is called after each book.
func (s *Service) IndexPages(ctx context.Context, root string, o IndexOptions, progress func(done, total int)) (IndexStats, error) {
	st := IndexStats{Missing: []ScanBook{}, NoText: []ScanBook{}, Failed: []IndexFailure{}}
	if strings.TrimSpace(root) == "" {
		return st, ErrNoPDFRoot
	}
	copies, err := s.pdfCopies(ctx, root)
	if err != nil {
		return st, err
	}
	titles, err := s.bookTitles(ctx)
	if err != nil {
		return st, err
	}
	idx, err := s.st.ListPDFIndex(ctx)
	if err != nil {
		return st, err
	}
	indexed := make(map[uuid.UUID]db.PdfIndex, len(idx))
	for _, r := range idx {
		indexed[r.BookID.UUID] = r
	}

	only := uuid.Nil()
	if o.Book != "" {
		b, err := s.FindBook(ctx, o.Book)
		if err != nil {
			return st, err
		}
		only = b.ID
		if _, ok := copies[only]; !ok {
			return st, fmt.Errorf("%q: %w", b.Title, ErrNoPDF)
		}
	}

	var todo []pdfCopy
	for _, c := range copies {
		if only == uuid.Nil() || c.book == only {
			todo = append(todo, c)
		}
	}
	slices.SortFunc(todo, func(a, b pdfCopy) int { return cmp.Compare(a.rel, b.rel) })
	st.Books = len(todo)

	extract := s.extract
	if extract == nil {
		extract = PDFText
	}
	for i, c := range todo {
		if err := ctx.Err(); err != nil {
			return st, err
		}
		book := ScanBook{ID: c.book, Title: titles[c.book], Path: c.rel}
		err := s.indexOne(ctx, c, indexed[c.book], o.Force, extract, &st, book)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			st.Missing = append(st.Missing, book)
		case err != nil:
			st.Failed = append(st.Failed, IndexFailure{Book: book, Error: err.Error()})
		}
		if progress != nil {
			progress(i+1, len(todo))
		}
	}

	// Drop index entries of books that lost their PDF copy (a whole-library
	// run only: a single-book run must not look at the others).
	if only == uuid.Nil() {
		for id := range indexed {
			if _, ok := copies[id]; !ok {
				if err := s.st.DeletePDFIndex(ctx, dbID(id)); err != nil {
					return st, err
				}
				st.Removed++
			}
		}
	}
	return st, store.PurgeOrphanPages(ctx, s.st.DB)
}

func (s *Service) indexOne(ctx context.Context, c pdfCopy, prev db.PdfIndex, force bool, extract PDFTextExtractor, st *IndexStats, book ScanBook) error {
	info, err := os.Stat(c.abs)
	if err != nil {
		return err
	}
	hash, err := hashFile(c.abs)
	if err != nil {
		return err
	}
	if !force && prev.FileHash == hash {
		st.Unchanged++
		return nil
	}
	pages, err := extract(ctx, c.abs)
	if err != nil {
		if errors.Is(err, ErrNoPDFToText) {
			return err
		}
		return fmt.Errorf("extract text: %w", err)
	}
	var rows []store.PageRow
	chars := 0
	for i, text := range pages {
		if text == "" {
			continue
		}
		chars += len([]rune(text))
		rows = append(rows, store.PageRow{Page: i + 1, Text: text})
	}
	err = s.st.InTx(ctx, func(tx store.Tx) error {
		if err := store.ReplacePages(ctx, tx.Tx, dbID(c.book), rows); err != nil {
			return err
		}
		return tx.UpsertPDFIndex(ctx, db.UpsertPDFIndexParams{
			BookID: dbID(c.book), FileHash: hash, FileSize: info.Size(),
			Pages: int64(len(pages)), Chars: int64(chars), IndexedAt: s.now(),
		})
	})
	if err != nil {
		return err
	}
	st.Indexed++
	st.Pages += len(rows)
	// A real page has hundreds of characters; scanned PDFs yield almost none.
	if len(pages) > 0 && chars < 40*len(pages) {
		st.NoText = append(st.NoText, book)
	}
	return nil
}

// --- search ------------------------------------------------------------------

// PageSearchOptions configures SearchPages.
type PageSearchOptions struct {
	Query        string
	Filter       Filter
	Book         string // restrict to one book (id, short id or ISBN)
	Limit        int    // books; default 8
	PagesPerBook int    // default 5
}

// PageHit is a matching page of a PDF.
type PageHit struct {
	PDFPage     int    `json:"pdf_page"`
	PrintedPage int    `json:"printed_page,omitzero"` // when the copy's page offset is known
	Section     string `json:"section,omitempty"`     // the TOC entry the page falls in
	Snippet     string `json:"snippet"`
}

// PageSearchResult is a book with its best matching pages.
type PageSearchResult struct {
	Book  BookSummary `json:"book"`
	Score float64     `json:"score"`
	Pages []PageHit   `json:"pages"`
	More  int         `json:"more_pages,omitzero"` // matching pages not shown
}

// SearchPages searches the text of the indexed PDF pages (bookshelf
// index-pages). Query accepts the same syntax as Search.
func (s *Service) SearchPages(ctx context.Context, o PageSearchOptions) ([]PageSearchResult, error) {
	o.Query = strings.TrimSpace(o.Query)
	if o.Query == "" {
		return nil, errors.New("empty search query")
	}
	if o.Limit <= 0 {
		o.Limit = 8
	}
	if o.PagesPerBook <= 0 {
		o.PagesPerBook = 5
	}
	if o.Filter.Kind == "" {
		o.Filter.Kind = KindAny
	}
	allowed, err := s.ListBooks(ctx, o.Filter)
	if err != nil {
		return nil, err
	}
	summary := make(map[uuid.UUID]BookSummary, len(allowed))
	for _, b := range allowed {
		summary[b.ID] = b
	}
	if o.Book != "" {
		b, err := s.FindBook(ctx, o.Book)
		if err != nil {
			return nil, err
		}
		only, ok := summary[b.ID]
		summary = map[uuid.UUID]BookSummary{}
		if ok {
			summary[b.ID] = only
		}
	}

	hits, _, err := matchFTS(o.Query, func(m string, limit int) ([]store.PageHit, error) {
		return store.SearchPages(ctx, s.st.DB, m, limit)
	})
	if err != nil {
		return nil, err
	}
	type group struct {
		hits []store.PageHit
	}
	groups := map[uuid.UUID]*group{}
	var order []uuid.UUID
	for _, h := range hits { // best first
		id := h.BookID.UUID
		if _, ok := summary[id]; !ok {
			continue
		}
		g := groups[id]
		if g == nil {
			g = &group{}
			groups[id] = g
			order = append(order, id)
		}
		g.hits = append(g.hits, h)
	}
	order = order[:min(o.Limit, len(order))]

	out := make([]PageSearchResult, 0, len(order))
	for _, id := range order {
		g := groups[id]
		b, err := s.GetBook(ctx, id)
		if err != nil {
			return nil, err
		}
		var offset *int
		for _, c := range b.Copies {
			if c.Format == FormatPDF && c.FilePath != "" {
				offset = c.PageOffset
				break
			}
		}
		res := PageSearchResult{Book: summary[id], Score: -g.hits[0].Score}
		if len(g.hits) > o.PagesPerBook {
			res.More = len(g.hits) - o.PagesPerBook
			g.hits = g.hits[:o.PagesPerBook]
		}
		flat := flattenTOC(b.TOC)
		for _, h := range g.hits {
			ph := PageHit{PDFPage: h.Page, Snippet: strings.Join(strings.Fields(h.Snippet), " ")}
			if offset != nil && h.Page-*offset > 0 {
				ph.PrintedPage = h.Page - *offset
				if e, ok := entryAt(flat, ph.PrintedPage); ok {
					ph.Section = join(" ", e.Label, e.Title)
				}
			}
			res.Pages = append(res.Pages, ph)
		}
		out = append(out, res)
	}
	return out, nil
}

// flattenTOC lists entries in book order.
func flattenTOC(toc []TOCEntry) []TOCEntry {
	var out []TOCEntry
	var walk func([]TOCEntry)
	walk = func(es []TOCEntry) {
		for _, e := range es {
			out = append(out, e)
			walk(e.Children)
		}
	}
	walk(toc)
	return out
}

// entryAt returns the last entry, in book order, that starts on or before the
// printed page: the deepest section the page falls in.
func entryAt(flat []TOCEntry, page int) (TOCEntry, bool) {
	var best TOCEntry
	found := false
	for _, e := range flat {
		if e.PageStart > 0 && e.PageStart <= page {
			best, found = e, true
		}
	}
	return best, found
}
