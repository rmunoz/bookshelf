// Package catalog implements the bookshelf use cases. Every adapter (CLI,
// TUI, MCP, future HTTP API) talks to the catalog through Service.
package catalog

import (
	"time"
	"uuid"
)

// Level is how demanding a (technical) book is.
type Level string

const (
	LevelIntroductory Level = "introductory"
	LevelIntermediate Level = "intermediate"
	LevelAdvanced     Level = "advanced"
	LevelReference    Level = "reference"
)

// Levels lists the valid levels, easiest first.
var Levels = []Level{LevelIntroductory, LevelIntermediate, LevelAdvanced, LevelReference}

// Format is the kind of a copy.
type Format string

const (
	FormatPhysical Format = "physical"
	FormatPDF      Format = "pdf"
	FormatEPUB     Format = "epub"
	FormatOther    Format = "other"
)

// Formats lists the valid copy formats.
var Formats = []Format{FormatPhysical, FormatPDF, FormatEPUB, FormatOther}

// RelationKind is the type of a directed edge between two books.
type RelationKind string

const (
	RelPrerequisite RelationKind = "prerequisite" // from should be read before to
	RelFollowUp     RelationKind = "follow_up"    // to continues where from ends
	RelCompanion    RelationKind = "companion"    // read side by side
	RelAlternative  RelationKind = "alternative"  // similar ground, similar level
	RelNewEdition   RelationKind = "new_edition"  // to is a newer edition of from
)

// RelationKinds lists the valid relation kinds.
var RelationKinds = []RelationKind{RelPrerequisite, RelFollowUp, RelCompanion, RelAlternative, RelNewEdition}

// TOCKinds lists the valid kinds of TOC entries.
var TOCKinds = []string{"part", "chapter", "section", "appendix", "front", "back"}

// Book is the book document: the single interchange shape used by
// add --json, export/import, edit, and the MCP tools (DESIGN.md §7).
type Book struct {
	ID            uuid.UUID     `json:"id,omitzero"`
	Title         string        `json:"title"`
	Subtitle      string        `json:"subtitle,omitempty"`
	Edition       string        `json:"edition,omitempty"`
	Authors       []Contributor `json:"authors"`
	Publisher     string        `json:"publisher,omitempty"`
	PublishedYear int           `json:"published_year,omitzero"`
	ISBN13        string        `json:"isbn13,omitempty"`
	ISBN10        string        `json:"isbn10,omitempty"`
	Language      string        `json:"language,omitempty"`
	PageCount     int           `json:"page_count,omitzero"`
	Area          string        `json:"area"`
	Topics        []string      `json:"topics"`
	PrimaryTopic  string        `json:"primary_topic,omitempty"`
	Level         Level         `json:"level,omitempty"`
	Description   string        `json:"description,omitempty"`
	Prerequisites string        `json:"prerequisites,omitempty"`
	Series        *SeriesRef    `json:"series,omitempty"`
	Copies        []Copy        `json:"copies"`
	// Paper marks a scientific paper, listed apart from the books.
	Paper *Paper `json:"paper,omitempty"`
	// Wish marks a book the user does not own and may buy. Adding a copy
	// removes it.
	Wish *Wish      `json:"wish,omitempty"`
	TOC  []TOCEntry `json:"toc,omitempty"`
	// Relations are the outgoing edges of this book. Saving a document
	// replaces all of them.
	Relations   []Relation `json:"relations,omitempty"`
	SourceURL   string     `json:"source_url,omitempty"`
	NeedsReview bool       `json:"needs_review,omitzero"`
	ReviewNotes []string   `json:"review_notes,omitempty"`

	// Read-only fields, ignored on write.
	IncomingRelations []Relation `json:"incoming_relations,omitempty"`
	CreatedAt         time.Time  `json:"created_at,omitzero"`
	UpdatedAt         time.Time  `json:"updated_at,omitzero"`
	// AddedAt is when the book entered the library: when it was added or
	// bought off the wish list.
	AddedAt time.Time `json:"added_at,omitzero"`
}

// Contributor is an author, editor or translator.
type Contributor struct {
	Name string `json:"name"`
	Role string `json:"role,omitempty"` // author (default), editor, translator
}

// SeriesRef places a book in a series.
type SeriesRef struct {
	Name     string  `json:"name"`
	Position float64 `json:"position,omitzero"`
}

// Paper identifies a scientific paper.
type Paper struct {
	Venue  string `json:"venue,omitempty"` // journal or conference
	DOI    string `json:"doi,omitempty"`
	ArXiv  string `json:"arxiv,omitempty"`
	EPrint string `json:"eprint,omitempty"` // IACR ePrint, e.g. 2024/1287
}

// Wish is a place on the wish list.
type Wish struct {
	Priority string `json:"priority,omitempty"` // high, medium (default), low
	Note     string `json:"note,omitempty"`     // why it is wanted
	AddedOn  string `json:"added_on,omitempty"` // YYYY-MM-DD or YYYY-MM; default today
}

// Copy is something owned of a book.
type Copy struct {
	Format     Format `json:"format"`
	FilePath   string `json:"file_path,omitempty"`
	URL        string `json:"url,omitempty"`
	AcquiredOn string `json:"acquired_on,omitempty"` // YYYY-MM-DD or YYYY-MM
	Notes      string `json:"notes,omitempty"`
	// PageOffset maps printed pages to PDF pages (PDF page = printed page +
	// offset) for digital copies; nil when unknown.
	PageOffset *int `json:"page_offset,omitempty"`
}

// TOCEntry is a node of the table of contents.
type TOCEntry struct {
	ID        uuid.UUID  `json:"id,omitzero"`
	Kind      string     `json:"kind,omitempty"` // part, chapter, section (default), appendix, front, back
	Label     string     `json:"label,omitempty"`
	Title     string     `json:"title"`
	PageStart int        `json:"page_start,omitzero"`
	PageEnd   int        `json:"page_end,omitzero"`
	Children  []TOCEntry `json:"children,omitempty"`
}

// Relation is a typed edge to another book.
type Relation struct {
	Kind   RelationKind `json:"kind"`
	BookID uuid.UUID    `json:"book_id"`
	Note   string       `json:"note,omitempty"`
	Title  string       `json:"title,omitempty"` // read-only, for display
	// Links are the chapters that connect; from_entry belongs to the book
	// the relation starts at.
	Links []ChapterLink `json:"links,omitempty"`
}

// BookSummary is the compact form used in lists and search results.
type BookSummary struct {
	ID            uuid.UUID `json:"id"`
	Title         string    `json:"title"`
	Subtitle      string    `json:"subtitle,omitempty"`
	Edition       string    `json:"edition,omitempty"`
	Authors       []string  `json:"authors"`
	PublishedYear int       `json:"published_year,omitzero"`
	ISBN13        string    `json:"isbn13,omitempty"`
	Area          string    `json:"area"`
	Topics        []string  `json:"topics"`
	Level         Level     `json:"level,omitempty"`
	Formats       []Format  `json:"formats"`
	TOCEntries    int       `json:"toc_entries"`
	NeedsReview   bool      `json:"needs_review,omitzero"`
	// Usage, from the user's reading log (not part of the catalog).
	Reading   ReadingStatus `json:"reading,omitempty"` // status of the latest reading
	Notes     int           `json:"notes,omitzero"`
	Publisher string        `json:"publisher,omitempty"`
	Wish      *Wish         `json:"wish,omitempty"`
	Paper     *Paper        `json:"paper,omitempty"`
	AddedAt   time.Time     `json:"added_at,omitzero"`
}

// Area is a top-level field of knowledge. The set is small and closed.
type Area struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Books       int    `json:"books"`
}

// Topic is a node of the controlled, hierarchical topic vocabulary.
type Topic struct {
	Slug        string  `json:"slug"`
	Name        string  `json:"name"`
	Area        string  `json:"area"`
	Parent      string  `json:"parent,omitempty"`
	Description string  `json:"description,omitempty"`
	Books       int     `json:"books"`              // books tagged with exactly this topic
	Children    []Topic `json:"children,omitempty"` // only filled in trees
}
