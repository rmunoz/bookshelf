package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/store"
)

func press(t *testing.T, m *model, keys ...string) {
	t.Helper()
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		default:
			for _, r := range k {
				m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
			continue
		}
		m.Update(msg)
	}
}

func TestBrowseAndSearch(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := catalog.New(st)
	svc.AddTopic(ctx, catalog.Topic{Name: "Linear Algebra", Area: "mathematics"})
	for _, b := range []catalog.Book{
		{Title: "Linear Algebra Done Right", Area: "mathematics", Topics: []string{"linear-algebra"},
			TOC: []catalog.TOCEntry{{Label: "6", Title: "Inner Product Spaces"}}},
		{Title: "The Name of the Wind", Area: "fiction"},
	} {
		if _, err := svc.AddBook(ctx, b); err != nil {
			t.Fatal(err)
		}
	}

	m, err := newModel(ctx, svc)
	if err != nil {
		t.Fatal(err)
	}
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	view := plain(m)
	for _, want := range []string{"Library", "Linear Algebra Done Right", "The Name of the Wind", "Inner Product Spaces"} {
		if !strings.Contains(view, want) {
			t.Errorf("library view lacks %q", want)
		}
	}

	press(t, m, "s", "inner product", "enter")
	view = plain(m)
	if !strings.Contains(view, `Search "inner product"`) || strings.Contains(view, "The Name of the Wind") {
		t.Errorf("search view:\n%s", view)
	}

	press(t, m, "esc")
	if !strings.Contains(plain(m), "The Name of the Wind") {
		t.Error("esc did not return to the library")
	}

	// Cycle areas: computer-science is first alphabetically, then fiction.
	press(t, m, "a", "a")
	view = plain(m)
	if !strings.Contains(view, "Fiction") || strings.Contains(view, "Linear Algebra Done Right") {
		t.Errorf("area filter view:\n%s", view)
	}
}

func TestOrderAndReview(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := catalog.New(st)
	for _, b := range []catalog.Book{
		{Title: "Zeta", Area: "fiction"},
		{Title: "Alpha", Area: "fiction", NeedsReview: true},
	} {
		if _, err := svc.AddBook(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	m, err := newModel(ctx, svc)
	if err != nil {
		t.Fatal(err)
	}
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	press(t, m, "o")
	if !strings.Contains(plain(m), "recently added") {
		t.Errorf("order view:\n%s", plain(m))
	}
	press(t, m, "o", "r")
	if view := plain(m); !strings.Contains(view, "to review") || strings.Contains(view, "Zeta") {
		t.Errorf("review view:\n%s", view)
	}
}

func plain(m *model) string { return ansi.Strip(m.View().Content) }
