package tui

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"kimb-technologies.eu/radio-api/internal/emulator"
)

// maxBodyLines is how many lines of a body are shown; the rest is counted, not drawn.
const maxBodyLines = 300

var (
	styleBold = lipgloss.NewStyle().Bold(true)
	styleMute = lipgloss.NewStyle().Faint(true)
	styleSel  = lipgloss.NewStyle().Reverse(true)
	styleHead = lipgloss.NewStyle().Bold(true).Background(lipgloss.Color("4")).Foreground(lipgloss.Color("15"))
	styleErr  = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	styleWarn = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	styleOK   = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	styleInfo = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
)

// View draws the screen: a header, the radio's display on the left, the checks and the request on the
// right, and the status and keys at the bottom.
func (m Model) View() string {
	if m.width < 20 || m.height < 8 {
		return "the terminal is too small for the emulator (at least 20 x 8)"
	}
	paneH := m.height - 3
	// the left pane gets two fifths, each pane at least 10 columns (the minimum width is 20)
	lw := m.width * 2 / 5
	if lw < 10 {
		lw = 10
	}
	rw := m.width - lw
	if rw < 10 {
		rw = 10
		lw = m.width - rw
	}
	innerH := paneH - 2

	left, sel := m.leftLines(lw - 2)
	left = window(left, offsetFor(sel, innerH), innerH)
	right := m.rightLines(rw - 2)
	right = window(right, m.scroll, innerH)

	body := lipgloss.JoinHorizontal(lipgloss.Top,
		pane(left, lw, paneH, !m.right),
		pane(right, rw, paneH, m.right))
	return m.header() + "\n" + body + "\n" + m.footer()
}

// header is the first line: the radio the emulator acts as, its server and its identity.
func (m Model) header() string {
	t := m.s.Target()
	id := m.s.Identity()
	ident := "mac " + id.MAC
	if t.Radio == emulator.RadioJSON {
		ident = "rid " + id.RID
	}
	text := fmt.Sprintf(" radio-emulator  %s radio  %s %s  %s", t.Radio, t.Mode, t.Input, ident)
	return styleHead.Render(clip(text, m.width))
}

// footer is the status line and the keys.
func (m Model) footer() string {
	status := m.status
	if m.busy {
		status = "working: " + status
	}
	keys := "up/down move  enter open  bksp back  tab pane  n/p request  pgup/pgdn scroll  r refresh  q quit"
	return clip(status, m.width) + "\n" + styleMute.Render(clip(keys, m.width))
}

// leftLines is the radio's display: the title and the items, or for a station or an episode its fields.
// It returns the lines and the line of the selected item (-1 if none).
func (m Model) leftLines(w int) ([]string, int) {
	lines := []string{styleBold.Render(clip(m.view.Title, w)), ""}
	if m.view.Kind == emulator.KindDetail {
		lines = append(lines, styleMute.Render("the radio shows:"))
		if m.view.Detail != nil {
			for _, f := range m.view.Detail.Item.Fields {
				lines = append(lines, wrapText(f.Name+": "+f.Value, w)...)
			}
		}
		return lines, -1
	}
	if len(m.view.Items) == 0 {
		lines = append(lines, styleMute.Render("(no items)"))
		return lines, -1
	}
	sel := -1
	for i, it := range m.view.Items {
		row := clip(fmt.Sprintf("%-10s %s", label(it.Type), it.Title()), w)
		if i == m.cursor {
			sel = len(lines)
			row = styleSel.Render(row)
		}
		lines = append(lines, row)
	}
	return lines, sel
}

// rightLines is the checks of the view and the request selected: its Host, the address it went to, the
// headers sent and received, the redirects, and the body.
func (m Model) rightLines(w int) []string {
	var lines []string
	lines = append(lines, styleBold.Render("Checks"))
	fs := m.findings()
	if len(fs) == 0 {
		lines = append(lines, styleMute.Render("  none"))
	}
	for _, f := range fs {
		style := styleInfo
		switch f.Level {
		case emulator.LevelError:
			style = styleErr
		case emulator.LevelWarn:
			style = styleWarn
		}
		// the level in a column of 8, the text wrapped after it
		for i, l := range wrapText(f.Text, w-8) {
			prefix := "        "
			if i == 0 {
				prefix = fmt.Sprintf("  %-5s ", f.Level)
			}
			lines = append(lines, style.Render(prefix+l))
		}
	}

	lines = append(lines, "")
	n := len(m.view.Exchanges)
	if n == 0 {
		return append(lines, styleMute.Render("no request"))
	}
	lines = append(lines, styleBold.Render(clip(fmt.Sprintf("Request %d of %d  (n/p to change)", m.exch+1, n), w)))
	return append(lines, exchangeLines(m.view.Exchanges[m.exch], w)...)
}

// findings are the checks of the view, and of its stream and logo when it is a detail view.
func (m Model) findings() []emulator.Finding {
	fs := append([]emulator.Finding{}, m.view.Findings...)
	if m.view.Detail != nil {
		if m.view.Detail.Stream != nil {
			fs = append(fs, m.view.Detail.Stream.Findings...)
		}
		if m.view.Detail.Logo != nil {
			fs = append(fs, m.view.Detail.Logo.Findings...)
		}
	}
	return fs
}

// exchangeLines describes one request and its answer, for a pane w wide.
func exchangeLines(ex emulator.Exchange, w int) []string {
	var lines []string
	for _, l := range wrapText(ex.Method+" "+ex.URL, w-2) {
		lines = append(lines, styleBold.Render("> "+l))
	}
	lines = append(lines, wrapText("  Host: "+ex.Host, w)...)
	dialed := ex.Dialed
	if dialed == "" {
		dialed = "(not connected)"
	}
	lines = append(lines, wrapText("  connected to: "+dialed, w)...)
	for _, k := range sortedKeys(ex.Sent) {
		lines = append(lines, wrapText("  sent "+k+": "+strings.Join(ex.Sent[k], ", "), w)...)
	}
	if ex.Err != nil {
		for _, l := range wrapText("  error: "+ex.Err.Error(), w) {
			lines = append(lines, styleErr.Render(l))
		}
		return lines
	}
	if ex.Status == 0 {
		lines = append(lines, styleErr.Render("< no answer"))
	} else {
		lines = append(lines, statusStyle(ex.Status).Render("< "+ex.StatusText))
	}
	for _, k := range sortedKeys(ex.Received) {
		lines = append(lines, wrapText("  "+k+": "+strings.Join(ex.Received[k], ", "), w)...)
	}
	for _, hop := range ex.Redirects {
		lines = append(lines, wrapText("  redirected to "+hop, w)...)
	}
	lines = append(lines, "  took "+ex.Took.Round(time.Millisecond).String())
	if ex.Note != "" {
		lines = append(lines, wrapText("  note: "+ex.Note, w)...)
	}
	if ex.BodySkipped {
		return append(lines, styleMute.Render("  body: not read (media check)"))
	}
	lines = append(lines, fmt.Sprintf("  body: %d bytes", len(ex.Body)))
	if ex.BodyCut {
		lines = append(lines, styleWarn.Render("  body is longer than the emulator keeps; the rest is cut"))
	}
	body := strings.Split(ex.Body, "\n")
	for i, l := range body {
		if i == maxBodyLines {
			lines = append(lines, styleMute.Render(fmt.Sprintf("  ... %d more lines", len(body)-maxBodyLines)))
			break
		}
		lines = append(lines, wrapText(l, w)...)
	}
	return lines
}

// statusStyle colours an answer's status: success green, redirect yellow, anything else red.
func statusStyle(code int) lipgloss.Style {
	switch {
	case code >= 200 && code < 300:
		return styleOK
	case code >= 300 && code < 400:
		return styleWarn
	}
	return styleErr
}

// label is the short name of an item type, as shown in the list.
func label(t string) string {
	switch t {
	case "Dir":
		return "[dir]"
	case "Station":
		return "[radio]"
	case "ShowOnDemand":
		return "[show]"
	case "ShowEpisode":
		return "[episode]"
	case "Previous":
		return "[back]"
	}
	return "[?]"
}

// pane draws lines in a box of w by h, with the focused box in a brighter border.
func pane(lines []string, w, h int, focused bool) string {
	inner, innerH := w-2, h-2
	rows := make([]string, innerH)
	for i := range rows {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		// a row is one terminal line: a longer one is cut, never wrapped into more lines
		if i < len(lines) {
			line = ansi.Truncate(lines[i], inner, "")
		}
		rows[i] = lipgloss.NewStyle().Width(inner).Render(line)
	}
	color := lipgloss.Color("8")
	if focused {
		color = lipgloss.Color("12")
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(color).
		Render(strings.Join(rows, "\n"))
}

// window returns the lines from off on, at most h of them. The offset is kept in range.
func window(lines []string, off, h int) []string {
	if off > len(lines)-h {
		off = len(lines) - h
	}
	if off < 0 {
		off = 0
	}
	end := off + h
	if end > len(lines) {
		end = len(lines)
	}
	return lines[off:end]
}

// offsetFor is the first line to draw so that line sel is visible in h lines.
func offsetFor(sel, h int) int {
	if sel < 0 || h <= 0 || sel < h {
		return 0
	}
	return sel - h + 1
}

// plain makes text from the radio or the server safe to draw: a tab becomes spaces, and carriage returns
// and other control characters (such as the escape that starts a terminal sequence) are dropped.
func plain(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case r == '\r' || unicode.IsControl(r):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// clip cuts s to w terminal columns, with an ellipsis when it is cut. Wide characters count as two columns.
// It is for plain text, before styling.
func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = plain(s)
	if lipgloss.Width(s) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		cw := lipgloss.Width(string(r))
		if used+cw > w-1 {
			break
		}
		b.WriteRune(r)
		used += cw
	}
	return b.String() + "…"
}

// wrapText splits s into lines of at most w terminal columns. It is for plain text.
func wrapText(s string, w int) []string {
	if w < 8 {
		w = 8
	}
	s = plain(s)
	if s == "" {
		return []string{""}
	}
	var out []string
	var cur strings.Builder
	used := 0
	for _, r := range s {
		cw := lipgloss.Width(string(r))
		if used+cw > w && used > 0 {
			out = append(out, cur.String())
			cur.Reset()
			used = 0
		}
		cur.WriteRune(r)
		used += cw
	}
	return append(out, cur.String())
}

// sortedKeys returns the header names in order, so the view does not change between redraws.
func sortedKeys(h http.Header) []string {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
