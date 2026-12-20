package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"kimb-technologies.eu/radio-api/internal/emulator"
)

// session is a session for a server that is never called: the tests here use views they build themselves.
func session(t *testing.T) *emulator.Session {
	t.Helper()
	tg, err := emulator.ParseTarget("http://127.0.0.1:9", "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := emulator.NewSession(tg, emulator.Identity{MAC: "c0d414e16b8a0789796e088387337fab", RID: "NAJJG59PI2T0K1L7L5Y8"}, "en")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func listingView() emulator.View {
	return emulator.View{
		Kind:     emulator.KindListing,
		Title:    "Start",
		URL:      "http://hama.wifiradiofrontier.com/?gofile=",
		Previous: "",
		Items: []emulator.Item{
			{Type: "Dir", Fields: []emulator.Field{{Name: "Title", Value: "Radio"}, {Name: "UrlDir", Value: "http://x/list"}}},
			{Type: "Station", Fields: []emulator.Field{{Name: "StationId", Value: "1000"}, {Name: "StationName", Value: "Test FM"}}},
		},
		Exchanges: []emulator.Exchange{{Method: "GET", URL: "http://hama.wifiradiofrontier.com/?gofile=", Host: "hama.wifiradiofrontier.com", Status: 200, StatusText: "200 OK"}},
	}
}

func model(t *testing.T, v emulator.View) Model {
	t.Helper()
	m := New(context.Background(), session(t))
	m.width, m.height = 100, 30
	m.view = v
	m.exch = len(v.Exchanges) - 1
	return m
}

func press(m Model, k string) Model {
	next, _ := m.key(k)
	return next.(Model)
}

func TestCursorStaysInTheList(t *testing.T) {
	m := model(t, listingView())
	m = press(m, "down")
	m = press(m, "down")
	m = press(m, "down")
	if m.cursor != 1 {
		t.Errorf("cursor %d, want the last item 1", m.cursor)
	}
	m = press(m, "up")
	m = press(m, "up")
	m = press(m, "up")
	if m.cursor != 0 {
		t.Errorf("cursor %d, want 0", m.cursor)
	}
}

func TestTabSwitchesPaneAndKeysScrollTheRight(t *testing.T) {
	m := model(t, listingView())
	m = press(m, "tab")
	if !m.right {
		t.Fatal("tab did not move the focus to the right pane")
	}
	m = press(m, "pgdown")
	m = press(m, "down")
	if m.scroll != 11 {
		t.Errorf("scroll %d, want 11", m.scroll)
	}
	m = press(m, "up")
	m = press(m, "pgup")
	m = press(m, "pgup")
	if m.scroll != 0 {
		t.Errorf("scroll %d, want 0 (never negative)", m.scroll)
	}
	if m.cursor != 0 {
		t.Errorf("the list moved while the right pane had the focus: cursor %d", m.cursor)
	}
}

func TestRequestsCycle(t *testing.T) {
	v := listingView()
	v.Exchanges = append(v.Exchanges, emulator.Exchange{Method: "HEAD", URL: "http://x/stream"})
	m := model(t, v)
	if m.exch != 1 {
		t.Fatalf("a new view shows its last request, got %d", m.exch)
	}
	m = press(m, "[")
	m = press(m, "[")
	if m.exch != 0 {
		t.Errorf("exch %d, want 0", m.exch)
	}
	m = press(m, "]")
	m = press(m, "]")
	if m.exch != 1 {
		t.Errorf("exch %d, want 1", m.exch)
	}
}

func TestBackOnTheStartPageHasNowhere(t *testing.T) {
	m := model(t, listingView())
	m = press(m, "backspace")
	if m.status != "no previous page" {
		t.Errorf("status %q", m.status)
	}
	if m.busy {
		t.Error("back without a Previous item must not start a request")
	}
}

func TestDetailBackReturnsToListing(t *testing.T) {
	m := model(t, listingView())
	m.stack = []frame{{view: listingView(), cursor: 1}}
	m.view = emulator.View{Kind: emulator.KindDetail, Title: "Test FM", Exchanges: []emulator.Exchange{{Method: "GET", URL: "u"}}}
	m = press(m, "esc")
	if m.view.Kind != emulator.KindListing || m.cursor != 1 || len(m.stack) != 0 {
		t.Errorf("back from a detail: kind %v, cursor %d, stack %d", m.view.Kind, m.cursor, len(m.stack))
	}
}

// TestViewKeepsItsSizeWithOddText: tabs, wide characters, control characters and a long host must not
// make the screen taller or wider than the terminal.
func TestViewKeepsItsSizeWithOddText(t *testing.T) {
	v := listingView()
	v.Exchanges[0].Host = strings.Repeat("h", 120) + ".example"
	v.Exchanges[0].Body = "<?xml version=\"1.0\"?>\n<ListOfItems>\n\t<Item>\r\n\t\t<Title>Podcast\u00e9 \u4e2d\u6587 \U0001F3B5 \x1b[31mred</Title>\n\t</Item>\n</ListOfItems>"
	v.Items[0].Fields[0].Value = "\tTab\tTitle \u4e2d\u6587\u4e2d\u6587\u4e2d\u6587\u4e2d\u6587\u4e2d\u6587\u4e2d\u6587"
	for _, size := range [][2]int{{100, 30}, {40, 12}, {20, 8}} {
		m := model(t, v)
		m.width, m.height = size[0], size[1]
		lines := strings.Split(m.View(), "\n")
		if len(lines) != m.height {
			t.Errorf("%dx%d: %d lines, want %d", m.width, m.height, len(lines), m.height)
		}
		for i, l := range lines {
			if w := lipgloss.Width(l); w > m.width {
				t.Errorf("%dx%d: line %d is %d wide", m.width, m.height, i, w)
			}
		}
	}
}

func TestViewDrawsTheScreen(t *testing.T) {
	m := model(t, listingView())
	out := m.View()
	lines := strings.Split(out, "\n")
	if len(lines) != m.height {
		t.Errorf("%d lines, want the terminal height %d", len(lines), m.height)
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w > m.width {
			t.Errorf("line %d is %d wide, the terminal is %d", i, w, m.width)
		}
	}
	for _, want := range []string{"[radio]", "Test FM", "[dir]", "Checks", "Request 1 of 1", "Host: hama.wifiradiofrontier.com"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q", want)
		}
	}
}

func TestSmallTerminal(t *testing.T) {
	m := model(t, listingView())
	m.width, m.height = 10, 4
	if out := m.View(); !strings.Contains(out, "too small") {
		t.Errorf("view of a tiny terminal: %q", out)
	}
}

func TestExchangeShowsErrorsAndNoAnswer(t *testing.T) {
	lines := exchangeLines(emulator.Exchange{Method: "GET", URL: "http://x", Err: errString("connection refused")}, 60)
	if !strings.Contains(strings.Join(lines, "\n"), "connection refused") {
		t.Errorf("lines %v", lines)
	}
	lines = exchangeLines(emulator.Exchange{Method: "HEAD", URL: "http://x", BodySkipped: true}, 60)
	if !strings.Contains(strings.Join(lines, "\n"), "not read") {
		t.Errorf("media check lines %v", lines)
	}
}

type errString string

func (e errString) Error() string { return string(e) }
