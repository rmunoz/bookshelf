// Package tui implements the interactive library browser.
package tui

import (
	"context"
	"fmt"
	"strings"
	"uuid"

	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/render"
)

// Run starts the library browser.
func Run(ctx context.Context, svc *catalog.Service) error {
	m, err := newModel(ctx, svc)
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(m, tea.WithContext(ctx)).Run()
	return err
}

var (
	accent      = lipgloss.Color("#7D56F4")
	subtle      = lipgloss.Color("#777777")
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(accent).Padding(0, 1)
	modeStyle   = lipgloss.NewStyle().Foreground(accent).Bold(true).PaddingLeft(1)
	helpStyle   = lipgloss.NewStyle().Foreground(subtle).PaddingLeft(1)
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#E5484D")).PaddingLeft(1)
	paneStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(subtle)
	activePane  = paneStyle.BorderForeground(accent)
	searchStyle = lipgloss.NewStyle().PaddingLeft(1)
)

// item is a book in the list.
type item struct {
	sum   catalog.BookSummary
	extra string // e.g. matching entries in search mode
}

func (i item) Title() string {
	t := i.sum.Title
	if i.sum.NeedsReview {
		t += " ⚑"
	}
	return t
}

func (i item) Description() string {
	var parts []string
	if len(i.sum.Authors) > 0 {
		parts = append(parts, strings.Join(i.sum.Authors, ", "))
	}
	if i.sum.PublishedYear != 0 {
		parts = append(parts, fmt.Sprint(i.sum.PublishedYear))
	}
	if i.sum.Level != "" {
		parts = append(parts, string(i.sum.Level))
	}
	if i.extra != "" {
		parts = append(parts, i.extra)
	}
	return strings.Join(parts, " · ")
}

func (i item) FilterValue() string {
	return i.sum.Title + " " + i.sum.Subtitle + " " + strings.Join(i.sum.Authors, " ") + " " + strings.Join(i.sum.Topics, " ")
}

type focus int

const (
	focusList focus = iota
	focusDetail
	focusSearch
)

type model struct {
	ctx context.Context
	svc *catalog.Service

	list   list.Model
	detail viewport.Model
	input  textinput.Model
	focus  focus

	width, height int
	dark          bool

	areas   []catalog.Area
	areaIdx int    // -1: all areas
	query   string // active full-text query, "" in library mode
	showTOC bool
	newest  bool // order the library by arrival instead of title
	review  bool // only books flagged for review

	current  uuid.UUID
	renderer *glamour.TermRenderer
	rendered map[uuid.UUID]string
	err      error
}

func newModel(ctx context.Context, svc *catalog.Service) (*model, error) {
	areas, err := svc.ListAreas(ctx)
	if err != nil {
		return nil, err
	}
	delegate := list.NewDefaultDelegate()
	l := list.New(nil, delegate, 0, 0)
	l.SetShowTitle(false)
	l.SetShowHelp(false)
	l.SetStatusBarItemName("book", "books")

	in := textinput.New()
	in.Placeholder = `full-text search, e.g. hilbert space or "spectral theorem" OR eigenvalue`
	in.Prompt = "search › "

	m := &model{
		ctx: ctx, svc: svc, list: l, detail: viewport.New(), input: in,
		areas: areas, areaIdx: -1, showTOC: true, dark: true,
		rendered: map[uuid.UUID]string{},
	}
	if err := m.reload(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *model) Init() tea.Cmd { return tea.RequestBackgroundColor }

// reload fills the list for the current mode (library or search).
func (m *model) reload() error {
	f := catalog.Filter{NeedsReview: m.review}
	if m.newest {
		f.Sort = catalog.SortAdded
	}
	if m.areaIdx >= 0 {
		f.Area = m.areas[m.areaIdx].Slug
	}
	var items []list.Item
	if m.query == "" {
		books, err := m.svc.ListBooks(m.ctx, f)
		if err != nil {
			return err
		}
		for _, b := range books {
			items = append(items, item{sum: b})
		}
	} else {
		res, err := m.svc.Search(m.ctx, catalog.SearchOptions{Query: m.query, Filter: f, Limit: 100, EntriesPerBook: 3})
		if err != nil {
			return err
		}
		for _, r := range res {
			extra := ""
			if n := len(r.Entries) + r.More; n > 0 {
				extra = fmt.Sprintf("%d matching sections", n)
			}
			items = append(items, item{sum: r.Book, extra: extra})
		}
	}
	m.list.ResetFilter()
	m.list.SetItems(items)
	m.list.Select(0)
	m.current = uuid.Nil()
	return m.refreshDetail()
}

// refreshDetail renders the selected book if the selection changed.
func (m *model) refreshDetail() error {
	sel, ok := m.list.SelectedItem().(item)
	if !ok {
		m.current = uuid.Nil()
		m.detail.SetContent(helpStyle.Render("No books here. Add some with Claude or `bookshelf add`."))
		return nil
	}
	if sel.sum.ID == m.current {
		return nil
	}
	m.current = sel.sum.ID
	out, ok := m.rendered[sel.sum.ID]
	if !ok {
		b, err := m.svc.GetBook(m.ctx, sel.sum.ID)
		if err != nil {
			return err
		}
		md := render.BookMarkdown(b, render.BookOptions{TOC: m.showTOC})
		out = md
		if m.renderer != nil {
			if r, err := m.renderer.Render(md); err == nil {
				out = r
			}
		}
		m.rendered[sel.sum.ID] = out
	}
	m.detail.SetContent(out)
	m.detail.GotoTop()
	return nil
}

// invalidate drops rendered details (after a resize or option change).
func (m *model) invalidate() {
	m.rendered = map[uuid.UUID]string{}
	m.current = uuid.Nil()
}

func (m *model) layout() {
	listW := max(36, m.width*2/5)
	detailW := max(20, m.width-listW-4)
	bodyH := max(5, m.height-4) // title line, help line, borders
	m.list.SetSize(listW, bodyH)
	m.detail.SetWidth(detailW)
	m.detail.SetHeight(bodyH)
	m.input.SetWidth(m.width - 4)

	style := "light"
	if m.dark {
		style = "dark"
	}
	if r, err := glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(detailW-2)); err == nil {
		m.renderer = r
	}
	m.invalidate()
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		m.err = m.refreshDetail()
		return m, nil

	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
		if m.width > 0 {
			m.layout()
			m.err = m.refreshDetail()
		}
		return m, nil

	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.focus {
		case focusSearch:
			return m.updateSearch(msg)
		case focusDetail:
			return m.updateDetail(msg)
		}
		if m.list.SettingFilter() {
			break
		}
		switch msg.String() {
		case "q":
			return m, tea.Quit
		case "s":
			m.focus = focusSearch
			m.input.SetValue(m.query)
			return m, m.input.Focus()
		case "esc":
			if m.query != "" && m.list.FilterState() == list.Unfiltered {
				m.query = ""
				m.err = m.reload()
				return m, nil
			}
		case "a":
			m.areaIdx++
			if m.areaIdx >= len(m.areas) {
				m.areaIdx = -1
			}
			m.err = m.reload()
			return m, nil
		case "o":
			// Search results are ordered by relevance.
			if m.query == "" {
				m.newest = !m.newest
				m.err = m.reload()
			}
			return m, nil
		case "r":
			m.review = !m.review
			m.err = m.reload()
			return m, nil
		case "t":
			m.showTOC = !m.showTOC
			m.invalidate()
			m.err = m.refreshDetail()
			return m, nil
		case "tab", "enter", "right", "l":
			if m.current != uuid.Nil() {
				m.focus = focusDetail
			}
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	if err := m.refreshDetail(); err != nil {
		m.err = err
	}
	return m, cmd
}

func (m *model) updateSearch(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.focus = focusList
		m.input.Blur()
		return m, nil
	case "enter":
		m.focus = focusList
		m.input.Blur()
		m.query = strings.TrimSpace(m.input.Value())
		m.err = m.reload()
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *model) updateDetail(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "tab", "esc", "left", "h":
		m.focus = focusList
		return m, nil
	case "t":
		m.showTOC = !m.showTOC
		m.invalidate()
		m.err = m.refreshDetail()
		return m, nil
	}
	var cmd tea.Cmd
	m.detail, cmd = m.detail.Update(msg)
	return m, cmd
}

func (m *model) View() tea.View {
	if m.width == 0 {
		v := tea.NewView("Loading…")
		v.AltScreen = true
		return v
	}

	area := "all areas"
	if m.areaIdx >= 0 {
		area = m.areas[m.areaIdx].Name
	}
	mode := "Library · " + area
	if m.newest {
		mode += " · recently added"
	}
	if m.query != "" {
		mode = fmt.Sprintf("Search %q · %s", m.query, area)
	}
	if m.review {
		mode += " · to review"
	}
	header := titleStyle.Render("bookshelf") + modeStyle.Render(mode)
	if m.focus == focusSearch {
		header = titleStyle.Render("bookshelf") + searchStyle.Render(m.input.View())
	}

	left, right := paneStyle, paneStyle
	if m.focus == focusDetail {
		right = activePane
	} else {
		left = activePane
	}
	body := lipgloss.JoinHorizontal(lipgloss.Top,
		left.Width(m.list.Width()+2).Render(m.list.View()),
		right.Width(m.detail.Width()+2).Render(m.detail.View()),
	)

	help := "↑/↓ move · / filter · s search · a area · o order · r review · t toc · tab details · q quit"
	switch {
	case m.focus == focusDetail:
		help = "↑/↓ scroll · pgup/pgdn page · t toc · tab back · q quit"
	case m.focus == focusSearch:
		help = "enter search · esc cancel"
	case m.query != "":
		help = "esc back to library · " + help
	}
	footer := helpStyle.Render(help)
	if m.err != nil {
		footer = errStyle.Render(m.err.Error())
	}

	v := tea.NewView(lipgloss.JoinVertical(lipgloss.Left, header, body, footer))
	v.AltScreen = true
	v.WindowTitle = "bookshelf"
	return v
}
