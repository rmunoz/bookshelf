package catalog

import (
	"testing"
	"uuid"
)

func TestNextEntry(t *testing.T) {
	id := func() uuid.UUID { return uuid.NewV7() }
	entry := func(label, kind string, children ...TOCEntry) TOCEntry {
		return TOCEntry{ID: id(), Label: label, Title: label, Kind: kind, Children: children}
	}
	toc := []TOCEntry{
		entry("preface", "front"),
		entry("1", "chapter",
			entry("1.1", "section"),
			entry("1.2", "section", entry("1.2.1", "section"), entry("1.2.2", "section")),
			entry("1.3", "section")),
		entry("2", "chapter", entry("2.1", "section")),
		entry("A", "appendix"),
	}
	byLabel := entryByLabel(toc, map[string]uuid.UUID{})
	for _, tc := range []struct {
		name          string
		done, skipped []string
		next, chapter string
	}{
		{name: "after the last done", done: []string{"1.1", "1.2"}, next: "1.3", chapter: "1"},
		{name: "inside a partly read section", done: []string{"1.1", "1.2.1"}, next: "1.2.2", chapter: "1"},
		{name: "next chapter", done: []string{"1"}, next: "2"},
		{name: "forward from a later one", done: []string{"1.3"}, next: "2"},
		{name: "skipped is passed over", done: []string{"1.1"}, skipped: []string{"1.2"}, next: "1.3", chapter: "1"},
		{name: "wraps to what was left", done: []string{"2"}, next: "1"},
		{name: "all read", done: []string{"1", "2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := marks{}
			for _, l := range tc.done {
				m[byLabel[l]] = mark{state: ProgressDone}
			}
			for _, l := range tc.skipped {
				m[byLabel[l]] = mark{state: ProgressSkipped}
			}
			next, chapter := nextEntry(toc, m)
			label := func(e *TOCEntry) string {
				if e == nil {
					return ""
				}
				return e.Label
			}
			if label(next) != tc.next || label(chapter) != tc.chapter {
				t.Errorf("got %q in %q, want %q in %q", label(next), label(chapter), tc.next, tc.chapter)
			}
		})
	}
}

func entryByLabel(es []TOCEntry, out map[string]uuid.UUID) map[string]uuid.UUID {
	for _, e := range es {
		out[e.Label] = e.ID
		entryByLabel(e.Children, out)
	}
	return out
}
