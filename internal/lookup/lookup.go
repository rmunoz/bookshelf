// Package lookup fetches book metadata by ISBN from public catalogs
// (Open Library first, Google Books to fill gaps).
package lookup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

const userAgent = "bookshelf-cli/0.1 (personal library catalog)"

// ErrNotFound means no source knows the ISBN.
var ErrNotFound = errors.New("no metadata found for ISBN")

// Result is a draft book document plus hints that do not map to fields.
type Result struct {
	Book     catalog.Book `json:"book"`
	Subjects []string     `json:"subjects,omitempty"` // free-form subjects from the sources
	Sources  []string     `json:"sources"`
}

// Client queries the metadata sources.
type Client struct {
	HTTP           *http.Client
	OpenLibraryURL string
	GoogleBooksURL string
}

// New returns a client with sensible timeouts.
func New() *Client {
	return &Client{
		HTTP:           &http.Client{Timeout: 15 * time.Second},
		OpenLibraryURL: "https://openlibrary.org/api/books",
		GoogleBooksURL: "https://www.googleapis.com/books/v1/volumes",
	}
}

// ISBN looks up an ISBN. The returned book is a draft: area, topics, level
// and copies are left for the caller to decide.
func (c *Client) ISBN(ctx context.Context, isbn string) (Result, error) {
	isbn13, isbn10, err := catalog.ParseISBN(isbn)
	if err != nil {
		return Result{}, err
	}
	r := Result{Book: catalog.Book{ISBN13: isbn13, ISBN10: isbn10}}

	var errs []error
	if err := c.openLibrary(ctx, isbn13, &r); err != nil {
		errs = append(errs, err)
	}
	if err := c.googleBooks(ctx, isbn13, &r); err != nil {
		errs = append(errs, err)
	}
	if len(r.Sources) == 0 {
		if len(errs) > 0 && !allNotFound(errs) {
			return r, errors.Join(errs...)
		}
		return r, ErrNotFound
	}
	return r, nil
}

func allNotFound(errs []error) bool {
	for _, e := range errs {
		if !errors.Is(e, ErrNotFound) {
			return false
		}
	}
	return true
}

func (c *Client) getJSON(ctx context.Context, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", req.URL.Host, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

// --- Open Library ----------------------------------------------------------

type olBook struct {
	Title         string                  `json:"title"`
	Subtitle      string                  `json:"subtitle"`
	Authors       []struct{ Name string } `json:"authors"`
	Publishers    []struct{ Name string } `json:"publishers"`
	PublishDate   string                  `json:"publish_date"`
	NumberOfPages int                     `json:"number_of_pages"`
	Subjects      []struct{ Name string } `json:"subjects"`
	URL           string                  `json:"url"`
	TOC           []struct {
		Level   int    `json:"level"`
		Label   string `json:"label"`
		Title   string `json:"title"`
		PageNum string `json:"pagenum"`
	} `json:"table_of_contents"`
}

func (c *Client) openLibrary(ctx context.Context, isbn13 string, r *Result) error {
	q := url.Values{"bibkeys": {"ISBN:" + isbn13}, "format": {"json"}, "jscmd": {"data"}}
	var resp map[string]olBook
	if err := c.getJSON(ctx, c.OpenLibraryURL+"?"+q.Encode(), &resp); err != nil {
		return fmt.Errorf("open library: %w", err)
	}
	ol, ok := resp["ISBN:"+isbn13]
	if !ok {
		return fmt.Errorf("open library: %w", ErrNotFound)
	}
	b := &r.Book
	b.Title, b.Subtitle = ol.Title, ol.Subtitle
	for _, a := range ol.Authors {
		b.Authors = append(b.Authors, catalog.Contributor{Name: a.Name})
	}
	if len(ol.Publishers) > 0 {
		b.Publisher = ol.Publishers[0].Name
	}
	b.PublishedYear = year(ol.PublishDate)
	b.PageCount = ol.NumberOfPages
	b.SourceURL = ol.URL
	for _, s := range ol.Subjects {
		r.Subjects = append(r.Subjects, s.Name)
	}
	b.TOC = olTOC(ol)
	r.Sources = append(r.Sources, "openlibrary")
	return nil
}

// olTOC rebuilds a tree from Open Library's flat, levelled TOC.
func olTOC(ol olBook) []catalog.TOCEntry {
	var roots []catalog.TOCEntry
	// path holds pointers into the tree being built, one per level.
	var path []*[]catalog.TOCEntry
	path = append(path, &roots)
	for _, e := range ol.TOC {
		title := strings.TrimSpace(e.Title)
		if title == "" {
			continue
		}
		lvl := max(e.Level, 0)
		if lvl >= len(path) {
			lvl = len(path) - 1
		}
		path = path[:lvl+1]
		page, _ := strconv.Atoi(strings.TrimSpace(e.PageNum))
		list := path[lvl]
		*list = append(*list, catalog.TOCEntry{Label: strings.TrimSpace(e.Label), Title: title, PageStart: page})
		path = append(path, &(*list)[len(*list)-1].Children)
	}
	return roots
}

// --- Google Books ----------------------------------------------------------

type gbResponse struct {
	Items []struct {
		VolumeInfo struct {
			Title         string   `json:"title"`
			Subtitle      string   `json:"subtitle"`
			Authors       []string `json:"authors"`
			Publisher     string   `json:"publisher"`
			PublishedDate string   `json:"publishedDate"`
			Description   string   `json:"description"`
			PageCount     int      `json:"pageCount"`
			Categories    []string `json:"categories"`
			Language      string   `json:"language"`
			InfoLink      string   `json:"infoLink"`
		} `json:"volumeInfo"`
	} `json:"items"`
}

func (c *Client) googleBooks(ctx context.Context, isbn13 string, r *Result) error {
	var resp gbResponse
	if err := c.getJSON(ctx, c.GoogleBooksURL+"?"+url.Values{"q": {"isbn:" + isbn13}}.Encode(), &resp); err != nil {
		return fmt.Errorf("google books: %w", err)
	}
	if len(resp.Items) == 0 {
		return fmt.Errorf("google books: %w", ErrNotFound)
	}
	v := resp.Items[0].VolumeInfo
	b := &r.Book
	fill := func(dst *string, src string) {
		if *dst == "" {
			*dst = strings.TrimSpace(src)
		}
	}
	fill(&b.Title, v.Title)
	fill(&b.Subtitle, v.Subtitle)
	fill(&b.Publisher, v.Publisher)
	fill(&b.Language, v.Language)
	fill(&b.SourceURL, v.InfoLink)
	if len(b.Authors) == 0 {
		for _, a := range v.Authors {
			b.Authors = append(b.Authors, catalog.Contributor{Name: a})
		}
	}
	if b.PublishedYear == 0 {
		b.PublishedYear = year(v.PublishedDate)
	}
	if b.PageCount == 0 {
		b.PageCount = v.PageCount
	}
	// Publisher blurbs are kept as a subject-like hint, not as our description.
	if v.Description != "" {
		r.Subjects = append(r.Subjects, "publisher description: "+v.Description)
	}
	r.Subjects = append(r.Subjects, v.Categories...)
	r.Sources = append(r.Sources, "googlebooks")
	return nil
}

var yearRE = regexp.MustCompile(`\b(1[5-9]\d\d|20\d\d)\b`)

func year(date string) int {
	y, _ := strconv.Atoi(yearRE.FindString(date))
	return y
}
