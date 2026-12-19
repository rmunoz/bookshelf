package catalog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PDFLocation tells where a book, or one of its TOC entries, is in a PDF
// copy the user owns, so an assistant can read exactly those pages.
type PDFLocation struct {
	Book  BookSummary `json:"book"`
	Path  string      `json:"path"`
	Found bool        `json:"found"` // the file exists
	Entry *EntryHit   `json:"entry,omitempty"`
	// Printed page range of the entry (as in the TOC); 0 when unknown.
	PageStart int `json:"page_start,omitzero"`
	PageEnd   int `json:"page_end,omitzero"`
	// PDF page range (1-based), when the copy's page offset is known.
	PDFStart   int    `json:"pdf_page_start,omitzero"`
	PDFEnd     int    `json:"pdf_page_end,omitzero"`
	PageOffset *int   `json:"page_offset,omitempty"`
	Hint       string `json:"hint,omitempty"`
}

// ErrNoPDF means the book has no PDF copy with a file path.
var ErrNoPDF = errors.New("no PDF copy with a file path")

// LocateInPDF finds the user's PDF of a book and, when entry is given (an
// entry id, label such as "3.2", or exact title), the pages of that entry.
// Relative file paths are resolved against root (pdf_root in config.toml).
func (s *Service) LocateInPDF(ctx context.Context, ref, entry, root string) (PDFLocation, error) {
	b, err := s.FindBook(ctx, ref)
	if err != nil {
		return PDFLocation{}, err
	}
	loc := PDFLocation{Book: SummaryOf(b)}
	var copy *Copy
	for i, c := range b.Copies {
		if c.Format == FormatPDF && c.FilePath != "" {
			copy = &b.Copies[i]
			break
		}
	}
	if copy == nil {
		return loc, fmt.Errorf("%q: %w", b.Title, ErrNoPDF)
	}
	loc.Path = resolvePath(copy.FilePath, root)
	_, statErr := os.Stat(loc.Path)
	loc.Found = statErr == nil
	loc.PageOffset = copy.PageOffset

	if strings.TrimSpace(entry) == "" {
		if !loc.Found {
			loc.Hint = "The file is not at this path; ask the user where it is."
		}
		return loc, nil
	}
	e, ok := resolveEntry(b.TOC, entry)
	if !ok {
		return loc, fmt.Errorf("no TOC entry %q in %q", entry, b.Title)
	}
	loc.Entry = &EntryHit{ID: e.ID, Kind: e.Kind, Label: e.Label, Title: e.Title, PageStart: e.PageStart, PageEnd: e.PageEnd}
	loc.PageStart, loc.PageEnd = e.PageStart, e.PageEnd
	if loc.PageEnd == 0 && loc.PageStart != 0 {
		loc.PageEnd = endPage(b.TOC, e)
	}
	switch {
	case loc.PageStart == 0:
		loc.Hint = "The TOC has no page for this entry; find it from the PDF's outline or by reading a few pages."
	case copy.PageOffset != nil:
		loc.PDFStart = loc.PageStart + *copy.PageOffset
		if loc.PageEnd != 0 {
			loc.PDFEnd = loc.PageEnd + *copy.PageOffset
		}
	default:
		loc.Hint = "The PDF page offset is unknown: printed page N is usually PDF page N + (front-matter pages). " +
			"Read the PDF page where you expect the entry, compute the offset, and offer to save it on the copy (page_offset) with update_book."
	}
	if !loc.Found {
		loc.Hint = strings.TrimSpace("The file is not at this path; ask the user where it is. " + loc.Hint)
	}
	return loc, nil
}

// endPage estimates where an entry ends: the page before the next entry at
// the same or a shallower level starts.
func endPage(toc []TOCEntry, target TOCEntry) int {
	type flat struct {
		e     TOCEntry
		depth int
	}
	var all []flat
	var walk func([]TOCEntry, int)
	walk = func(es []TOCEntry, d int) {
		for _, e := range es {
			all = append(all, flat{e, d})
			walk(e.Children, d+1)
		}
	}
	walk(toc, 0)
	for i, f := range all {
		if f.e.ID != target.ID {
			continue
		}
		for _, next := range all[i+1:] {
			if next.depth <= f.depth && next.e.PageStart > 0 {
				return max(next.e.PageStart-1, target.PageStart)
			}
		}
	}
	return 0
}

func resolvePath(p, root string) string {
	if strings.HasPrefix(p, "~") {
		if home, err := os.UserHomeDir(); err == nil && (p == "~" || strings.HasPrefix(p, "~/")) {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	if filepath.IsAbs(p) || root == "" {
		return p
	}
	return filepath.Join(resolvePath(root, ""), p)
}
