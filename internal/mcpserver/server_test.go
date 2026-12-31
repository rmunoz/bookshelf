package mcpserver_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/mcpserver"
	"github.com/rmunoz/bookshelf/internal/store"
)

func connect(t *testing.T, write bool) *mcp.ClientSession {
	t.Helper()
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	server := mcpserver.New(catalog.New(st), mcpserver.Options{Version: "test", Write: write})
	st1, st2 := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, st1, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, st2, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// call invokes a tool and decodes its JSON text result into out.
func call(t *testing.T, cs *mcp.ClientSession, name string, args any, out any) {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		t.Fatalf("%s: tool error: %s", name, text)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(text), out); err != nil {
			t.Fatalf("%s: decode %q: %v", name, text, err)
		}
	}
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
	}
	return names
}

func TestReadOnlyByDefault(t *testing.T) {
	cs := connect(t, false)
	names := toolNames(t, cs)
	if slices.Contains(names, "add_book") || !slices.Contains(names, "search") {
		t.Fatalf("tools: %v", names)
	}
	if !strings.Contains(cs.InitializeResult().Instructions, "bookshelf") {
		t.Error("missing instructions")
	}
}

func TestIntakeFlow(t *testing.T) {
	cs := connect(t, true)

	call(t, cs, "manage_topics", map[string]any{"action": "create", "name": "Linear Algebra", "area": "mathematics"}, nil)
	call(t, cs, "manage_topics", map[string]any{"action": "create", "name": "Functional Analysis", "area": "mathematics"}, nil)

	var added catalog.SaveResult
	call(t, cs, "add_book", map[string]any{"document": map[string]any{
		"title": "Linear Algebra Done Right", "authors": []any{map[string]any{"name": "Sheldon Axler"}},
		"isbn13": "9783031410253", "area": "mathematics", "topics": []any{"linear-algebra"},
		"level": "introductory", "copies": []any{map[string]any{"format": "physical"}},
		"toc": []any{map[string]any{"label": "6", "title": "Inner Product Spaces", "children": []any{
			map[string]any{"label": "6B", "title": "Orthonormal Bases"},
		}}},
	}}, &added)

	var second catalog.SaveResult
	call(t, cs, "add_book", map[string]any{"document": map[string]any{
		"title": "Introductory Functional Analysis with Applications", "authors": []any{map[string]any{"name": "Erwin Kreyszig"}},
		"area": "mathematics", "topics": []any{"functional-analysis"}, "copies": []any{map[string]any{"format": "pdf", "file_path": "/x.pdf"}},
	}}, &second)

	call(t, cs, "relate_books", map[string]any{"from": "9783031410253", "kind": "prerequisite", "to": catalog.ShortID(second.ID)}, nil)

	var search struct {
		Results []catalog.SearchResult `json:"results"`
	}
	call(t, cs, "search", map[string]any{"query": `"orthonormal basis" OR orthonormal`}, &search)
	if len(search.Results) != 1 || search.Results[0].Book.ID != added.ID || len(search.Results[0].Entries) == 0 {
		t.Fatalf("search: %+v", search)
	}

	var toc struct {
		TOC []catalog.TOCEntry `json:"toc"`
	}
	call(t, cs, "get_toc", map[string]any{"book": added.ID.String(), "max_depth": 1}, &toc)
	if len(toc.TOC) != 1 || toc.TOC[0].Children != nil {
		t.Fatalf("toc depth 1: %+v", toc)
	}

	// A chapter link shows with the contents of either book.
	call(t, cs, "relate_books", map[string]any{"from": "9783031410253", "kind": "companion", "to": catalog.ShortID(second.ID), "from_entry": "6B", "note": "why"}, nil)
	var linked struct {
		Links []catalog.BookLink `json:"links"`
	}
	call(t, cs, "get_toc", map[string]any{"book": added.ID.String(), "max_depth": 1}, &linked)
	if len(linked.Links) != 1 || linked.Links[0].Entry == nil || linked.Links[0].Entry.Label != "6B" {
		t.Fatalf("links: %+v", linked.Links)
	}
	call(t, cs, "relate_books", map[string]any{"from": "9783031410253", "kind": "companion", "to": catalog.ShortID(second.ID), "remove": true}, nil)

	var upd struct {
		Book catalog.BookSummary `json:"book"`
	}
	call(t, cs, "update_book", map[string]any{"book": "9783031410253", "changes": map[string]any{"level": "intermediate"}}, &upd)
	if upd.Book.Level != catalog.LevelIntermediate {
		t.Fatalf("update: %+v", upd)
	}

	var got struct {
		Book       catalog.Book `json:"book"`
		TOCEntries int          `json:"toc_entries"`
	}
	call(t, cs, "get_book", map[string]any{"book": catalog.ShortID(second.ID)}, &got)
	if len(got.Book.IncomingRelations) != 1 || got.TOCEntries != 0 {
		t.Fatalf("get_book: %+v", got)
	}

	var page struct {
		Books []catalog.BookSummary `json:"books"`
		Total int                   `json:"total"`
	}
	call(t, cs, "browse", map[string]any{"area": "mathematics", "limit": 1}, &page)
	if page.Total != 2 || len(page.Books) != 1 {
		t.Fatalf("browse: %+v", page)
	}

	// Invalid documents come back as tool errors, not protocol errors.
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "add_book", Arguments: map[string]any{"document": map[string]any{"title": "x", "area": "nope"}}})
	if err != nil || !res.IsError {
		t.Fatalf("want tool error, got %v %+v", err, res)
	}
}

func TestUsageTools(t *testing.T) {
	cs := connect(t, true)
	call(t, cs, "manage_topics", map[string]any{"action": "create", "name": "Linear Algebra", "area": "mathematics"}, nil)
	call(t, cs, "add_book", map[string]any{"document": map[string]any{
		"title": "Linear Algebra Done Right", "authors": []any{map[string]any{"name": "Sheldon Axler"}},
		"isbn13": "9783031410253", "area": "mathematics", "topics": []any{"linear-algebra"},
		"copies": []any{map[string]any{"format": "physical"}},
		"toc":    []any{map[string]any{"label": "6", "title": "Inner Product Spaces"}},
	}}, nil)

	call(t, cs, "log_reading", map[string]any{"book": "9783031410253", "status": "reading", "date": "2026-12-01"}, nil)
	call(t, cs, "add_note", map[string]any{"book": "9783031410253", "entry": "6", "text": "Gram–Schmidt finally clicked."}, nil)

	var log struct {
		Log []struct {
			Title string          `json:"title"`
			Read  catalog.Reading `json:"reading"`
		} `json:"log"`
	}
	call(t, cs, "reading_log", map[string]any{"status": "reading"}, &log)
	if len(log.Log) != 1 || log.Log[0].Read.StartedOn != "2026-12-01" {
		t.Fatalf("reading_log: %+v", log)
	}
	var notes struct {
		Notes []catalog.Note `json:"notes"`
	}
	call(t, cs, "get_notes", map[string]any{"book": "9783031410253"}, &notes)
	if len(notes.Notes) != 1 || notes.Notes[0].EntryLabel != "6" {
		t.Fatalf("get_notes: %+v", notes)
	}
	var got struct {
		Reading catalog.Reading `json:"reading"`
		Notes   int             `json:"notes"`
	}
	call(t, cs, "get_book", map[string]any{"book": "9783031410253"}, &got)
	if got.Reading.Status != catalog.ReadingNow || got.Notes != 1 {
		t.Fatalf("get_book usage: %+v", got)
	}
}

func TestUsageToolsInReadOnlyMode(t *testing.T) {
	names := toolNames(t, connect(t, false))
	for _, n := range []string{"reading_log", "get_notes", "log_reading", "add_note", "related_books"} {
		if !slices.Contains(names, n) {
			t.Errorf("missing %s in %v", n, names)
		}
	}
}

func TestFollowUpTools(t *testing.T) {
	cs := connect(t, true)
	var added catalog.SaveResult
	call(t, cs, "add_book", map[string]any{"document": map[string]any{
		"title": "Ciphers", "area": "computer-science",
		"toc": []any{map[string]any{"kind": "chapter", "label": "1", "title": "One"}},
	}}, &added)
	var made struct {
		Added []catalog.FollowUp `json:"added"`
	}
	call(t, cs, "add_follow_ups", map[string]any{"follow_ups": []any{map[string]any{
		"book": added.ID.String(), "kind": "deeper", "text": "More on one", "target_book": added.ID.String(), "target_entry": "1",
	}}}, &made)
	var toc, marked struct {
		FollowUps []catalog.FollowUp `json:"follow_ups"`
	}
	call(t, cs, "get_toc", map[string]any{"book": added.ID.String()}, &toc)
	call(t, cs, "mark_progress", map[string]any{"book": added.ID.String(), "entries": []string{"1"}}, &marked)
	if len(made.Added) != 1 || len(toc.FollowUps) != 1 || len(marked.FollowUps) != 1 {
		t.Fatalf("added %d, toc %d, ready %d", len(made.Added), len(toc.FollowUps), len(marked.FollowUps))
	}
	call(t, cs, "update_follow_up", map[string]any{"id": made.Added[0].ID.String(), "status": "done"}, nil)
	var left struct {
		Count int `json:"count"`
	}
	call(t, cs, "follow_ups", map[string]any{}, &left)
	if left.Count != 0 {
		t.Fatalf("still open: %d", left.Count)
	}
}

func TestQuizTools(t *testing.T) {
	cs := connect(t, true)
	var added catalog.SaveResult
	call(t, cs, "add_book", map[string]any{"document": map[string]any{
		"title": "Ciphers", "area": "computer-science",
		"toc": []any{map[string]any{"kind": "chapter", "label": "1", "title": "One"}},
	}}, &added)
	book := added.ID.String()
	call(t, cs, "schedule_quiz", map[string]any{"book": book, "entry": "1", "due": "2020-01-01"}, nil)

	var got struct {
		Quizzes []catalog.Review `json:"quizzes"`
	}
	call(t, cs, "quizzes", map[string]any{"due": true}, &got)
	if len(got.Quizzes) != 1 || !got.Quizzes[0].IsDue {
		t.Fatalf("due = %+v", got.Quizzes)
	}
	var done struct {
		NextDue string `json:"next_due"`
	}
	call(t, cs, "record_quiz", map[string]any{"book": book, "entry": "1", "answers": []any{map[string]any{
		"question": "Why?", "answer": "No sé", "lang": "es", "outcome": "missed", "feedback": "Because.",
	}}}, &done)
	call(t, cs, "quizzes", map[string]any{"book": book, "entry": "1"}, &got)
	if done.NextDue == "" || len(got.Quizzes) != 1 || len(got.Quizzes[0].Sessions) != 1 {
		t.Fatalf("next %q, history %+v", done.NextDue, got.Quizzes)
	}
}
