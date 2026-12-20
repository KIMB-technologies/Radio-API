// Package tui is the terminal view of the radio emulator. The radio's display is on the left, the
// requests and answers behind it on the right. It only holds the state and calls the session; the
// session does the requests, as in the script run.
package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"

	"kimb-technologies.eu/radio-api/internal/emulator"
)

// frame is a listing the user left by opening an item, with its cursor, so Back returns to it.
type frame struct {
	view   emulator.View
	cursor int
}

// Model is the state of the terminal view.
type Model struct {
	ctx    context.Context
	s      *emulator.Session
	view   emulator.View
	cursor int     // the selected item of the listing
	stack  []frame // the listings above a detail view (the way back)
	exch   int     // the request of the view shown on the right
	right  bool    // the right pane has the focus
	scroll int     // the first line of the right pane shown
	busy   bool    // a request is running
	status string
	width  int
	height int
}

// result is the answer of a session call, sent back to Update.
type result struct {
	op   string
	view emulator.View
	err  error
}

// New returns the terminal view of session s. The start page is loaded when the program starts.
func New(ctx context.Context, s *emulator.Session) Model {
	return Model{ctx: ctx, s: s, status: "starting"}
}

// Init starts the first request, the radio's login and start page.
func (m Model) Init() tea.Cmd {
	m.busy = true
	return m.task("start", func() (emulator.View, error) { return m.s.Start(m.ctx), nil })
}

// task runs a session call in the background, so the view stays responsive while the server answers.
func (m Model) task(op string, fn func() (emulator.View, error)) tea.Cmd {
	return func() tea.Msg {
		v, err := fn()
		return result{op: op, view: v, err: err}
	}
}

// Update handles the window size, the answers of the session and the keys.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case result:
		m.busy = false
		if msg.err != nil {
			m.status = "error: " + msg.err.Error()
			return m, nil
		}
		m.apply(msg)
	case tea.KeyMsg:
		return m.key(msg.String())
	}
	return m, nil
}

// apply shows the answer of a session call.
func (m *Model) apply(res result) {
	switch res.op {
	case "start":
		m.stack = nil
		m.setView(res.view, true)
		m.status = "start page loaded"
	case "open":
		m.stack = append(m.stack, frame{view: m.view, cursor: m.cursor})
		m.setView(res.view, true)
		m.status = "opened " + res.view.Title
	case "back":
		m.stack = nil
		m.setView(res.view, true)
		m.status = "back"
	case "refresh":
		m.setView(res.view, false)
		m.status = "refreshed"
	}
}

// setView makes v the shown view. A new view starts at its first item and its last request; a refresh
// keeps the cursor where it was.
func (m *Model) setView(v emulator.View, reset bool) {
	m.view = v
	if reset {
		m.cursor = 0
		m.exch = len(v.Exchanges) - 1
		m.scroll = 0
	}
	m.clamp()
}

// clamp keeps the cursor and the request index in range.
func (m *Model) clamp() {
	if n := len(m.view.Items); m.cursor >= n {
		m.cursor = n - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if n := len(m.view.Exchanges); m.exch >= n {
		m.exch = n - 1
	}
	if m.exch < 0 {
		m.exch = 0
	}
}

// key handles one key. Quit works at any time; other keys wait while a request runs.
func (m Model) key(k string) (tea.Model, tea.Cmd) {
	if k == "q" || k == "ctrl+c" {
		return m, tea.Quit
	}
	if m.busy {
		return m, nil
	}
	switch k {
	case "tab":
		m.right = !m.right
	case "up", "k":
		if m.right {
			m.scrollBy(-1)
		} else {
			m.moveCursor(-1)
		}
	case "down", "j":
		if m.right {
			m.scrollBy(1)
		} else {
			m.moveCursor(1)
		}
	case "pgup":
		m.scrollBy(-10)
	case "pgdown":
		m.scrollBy(10)
	case "[", "p":
		if m.exch > 0 {
			m.exch--
			m.scroll = 0
		}
	case "]", "n":
		if m.exch < len(m.view.Exchanges)-1 {
			m.exch++
			m.scroll = 0
		}
	case "enter":
		if !m.right {
			return m.open()
		}
	case "backspace", "left", "esc", "h":
		return m.back()
	case "r":
		if m.view.Kind == emulator.KindListing {
			m.busy = true
			m.status = "refreshing"
			v := m.view
			return m, m.task("refresh", func() (emulator.View, error) { return m.s.Refresh(m.ctx, v) })
		}
	}
	return m, nil
}

// open opens the selected item of the listing, as the radio does when the user selects it.
func (m Model) open() (tea.Model, tea.Cmd) {
	if m.view.Kind != emulator.KindListing || len(m.view.Items) == 0 {
		return m, nil
	}
	it := m.view.Items[m.cursor]
	if it.Type == "Previous" {
		return m.back()
	}
	m.busy = true
	m.status = "opening " + it.Title()
	v, i := m.view, m.cursor
	return m, m.task("open", func() (emulator.View, error) { return m.s.Open(m.ctx, v, i) })
}

// back goes up: a detail view returns to the listing it came from; a listing fetches the page of its
// Previous item, as the radio does with its back button.
func (m Model) back() (tea.Model, tea.Cmd) {
	if m.view.Kind == emulator.KindDetail {
		if n := len(m.stack); n > 0 {
			f := m.stack[n-1]
			m.stack = m.stack[:n-1]
			m.setView(f.view, true)
			m.cursor = f.cursor
			m.clamp()
			m.status = "back to " + f.view.Title
		}
		return m, nil
	}
	if m.view.Previous == "" {
		m.status = "no previous page"
		return m, nil
	}
	m.busy = true
	m.status = "going back"
	v := m.view
	return m, m.task("back", func() (emulator.View, error) { return m.s.Back(m.ctx, v) })
}

func (m *Model) moveCursor(d int) {
	m.cursor += d
	m.clamp()
}

func (m *Model) scrollBy(d int) {
	m.scroll += d
	if m.scroll < 0 {
		m.scroll = 0
	}
}
