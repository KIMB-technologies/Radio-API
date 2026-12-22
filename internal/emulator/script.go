package emulator

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// A script is a text file with one command per line. It drives a session the way a user does: it opens
// items of the current view, goes back, and checks what the view shows. The same script runs against the
// XML and the JSON radio, because it names items by their titles and positions, not by URLs.
//
//	# a comment, from # to the end of the line
//	start                      the start page; the other commands need it first (walk starts by itself)
//	walk                       the built-in walk of the default run (see runtest.go)
//	open "Radio"               the item with this title in the current view
//	open 3                     the third item of the view (from 1)
//	open first station         the first item of a kind: dir, station, episode or play (station or episode)
//	back                       from a station or an episode to its listing, else to the previous listing
//	refresh                    the current listing again
//	expect no errors           no error in the view, its stream or its logo
//	expect no warnings         no error and no warning
//	expect listing | detail    the kind of the view
//	expect title "Start"       the title of the view
//	expect item "Radio"        an item with this title is in the view
//	expect item 1 "Jazz"       the item at this position (from 1) has this title, e.g. to check the order
//	expect items 3             the view has three items
//	expect previous            the view has a previous page (back goes there); "expect no previous" is the opposite
//	expect stream "audio/mpeg" the stream of a detail view is checked and has this content type
//
// Quoted words keep their spaces and may contain #. A word that is not quoted is a keyword or a number.

//go:embed scripts/*.emu
var scriptFiles embed.FS

// DefaultScript is the script of -run-test: the built-in walk.
func DefaultScript() string {
	b, _ := scriptFiles.ReadFile("scripts/default.emu")
	return string(b)
}

// Command is one line of a script.
type Command struct {
	Line  int    // the line number, from 1
	Text  string // the command as written, for the report
	Op    string // start, walk, open, back, refresh or expect
	Pick  Pick   // open: the item
	Check string // expect: no errors, no warnings, listing, detail, title, item, items, previous, no previous, stream
	Value string // expect: the title, item or content type; for items, the number
	At    int    // expect item: the position of the item (from 1); 0 for any position
}

// Pick says which item of a view open means. Exactly one of its fields is set.
type Pick struct {
	Title string // the item with this title
	Index int    // the item at this position (from 1)
	First string // the first item of this kind: dir, station, episode or play
}

// token is one word of a line: quoted words keep their spaces and are never keywords.
type token struct {
	text   string
	quoted bool
}

// ParseScript reads a script. Every line that is wrong is reported with its number, in one error. A script
// with an error must not run.
func ParseScript(src string) ([]Command, error) {
	var cmds []Command
	var errs []error
	for n, line := range strings.Split(src, "\n") {
		toks, err := tokenize(line)
		if err != nil {
			errs = append(errs, fmt.Errorf("line %d: %v", n+1, err))
			continue
		}
		if len(toks) == 0 {
			continue
		}
		c, err := parseCommand(toks)
		if err != nil {
			errs = append(errs, fmt.Errorf("line %d: %v", n+1, err))
			continue
		}
		c.Line = n + 1
		c.Text = written(toks)
		cmds = append(cmds, c)
	}
	return cmds, errors.Join(errs...)
}

// tokenize splits a line into words. A # starts a comment, unless it is inside quotes.
func tokenize(line string) ([]token, error) {
	var out []token
	for i := 0; i < len(line); {
		switch c := line[i]; {
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '#':
			return out, nil
		case c == '"':
			j := strings.IndexByte(line[i+1:], '"')
			if j < 0 {
				return nil, errors.New("a quoted word has no closing quote")
			}
			out = append(out, token{text: line[i+1 : i+1+j], quoted: true})
			i += j + 2
		default:
			j := i
			for j < len(line) && !strings.ContainsRune(" \t\r", rune(line[j])) {
				j++
			}
			out = append(out, token{text: line[i:j]})
			i = j
		}
	}
	return out, nil
}

// written returns the words of a command as they are shown in a report.
func written(toks []token) string {
	words := make([]string, 0, len(toks))
	for _, t := range toks {
		if t.quoted {
			words = append(words, `"`+t.text+`"`)
		} else {
			words = append(words, t.text)
		}
	}
	return strings.Join(words, " ")
}

// parseCommand reads the words of one line.
func parseCommand(toks []token) (Command, error) {
	op := toks[0]
	args := toks[1:]
	if op.quoted {
		return Command{}, fmt.Errorf("the command %q is quoted; commands are not quoted", op.text)
	}
	switch op.text {
	case "start", "walk", "back", "refresh":
		if len(args) > 0 {
			return Command{}, fmt.Errorf("%s takes no arguments", op.text)
		}
		return Command{Op: op.text}, nil
	case "open":
		return parseOpen(args)
	case "expect":
		return parseExpect(args)
	}
	return Command{}, fmt.Errorf("unknown command %q (start, walk, open, back, refresh, expect)", op.text)
}

// parseOpen reads the item of an open command: a quoted title, a number, or first and a kind.
func parseOpen(args []token) (Command, error) {
	const usage = `open takes "Title", a number, or first dir, station, episode or play`
	switch {
	case len(args) == 1 && args[0].quoted:
		return Command{Op: "open", Pick: Pick{Title: args[0].text}}, nil
	case len(args) == 1 && !args[0].quoted:
		if n, err := strconv.Atoi(args[0].text); err == nil && n >= 1 {
			return Command{Op: "open", Pick: Pick{Index: n}}, nil
		}
	case len(args) == 2 && !args[0].quoted && args[0].text == "first" && !args[1].quoted:
		switch args[1].text {
		case "dir", "station", "episode", "play":
			return Command{Op: "open", Pick: Pick{First: args[1].text}}, nil
		}
	}
	return Command{}, errors.New(usage)
}

// parseExpect reads the check of an expect command.
func parseExpect(args []token) (Command, error) {
	if len(args) == 0 {
		return Command{}, errors.New("expect takes a check (no errors, listing, title \"...\", item \"...\", ...)")
	}
	word, rest := args[0], args[1:]
	if word.quoted {
		return Command{}, fmt.Errorf("unknown check %q", word.text)
	}
	c := Command{Op: "expect"}
	switch word.text {
	case "no":
		if len(rest) == 1 && !rest[0].quoted {
			switch rest[0].text {
			case "errors", "warnings", "previous":
				c.Check = "no " + rest[0].text
				return c, nil
			}
		}
		return Command{}, errors.New("expect no takes errors, warnings or previous")
	case "listing", "detail", "previous":
		if len(rest) == 0 {
			c.Check = word.text
			return c, nil
		}
	case "item":
		if len(rest) == 2 && !rest[0].quoted && rest[1].quoted {
			if n, err := strconv.Atoi(rest[0].text); err == nil && n >= 1 {
				c.Check, c.Value, c.At = "item", rest[1].text, n
				return c, nil
			}
		}
		if len(rest) == 1 && rest[0].quoted {
			c.Check, c.Value = word.text, rest[0].text
			return c, nil
		}
		return Command{}, errors.New(`expect item takes a quoted text, or a position and a quoted text`)
	case "title", "stream":
		if len(rest) == 1 && rest[0].quoted {
			c.Check, c.Value = word.text, rest[0].text
			return c, nil
		}
		return Command{}, fmt.Errorf("expect %s takes a quoted text", word.text)
	case "items":
		if len(rest) == 1 && !rest[0].quoted {
			if n, err := strconv.Atoi(rest[0].text); err == nil && n >= 0 {
				c.Check, c.Value = "items", rest[0].text
				return c, nil
			}
		}
		return Command{}, errors.New("expect items takes a number")
	}
	return Command{}, fmt.Errorf("unknown check %q", word.text)
}

// RunText runs a script against the session. It writes the radio and the identity first, then one line per
// step, and the warnings and failed checks of each. It returns the number of failed checks. A script that
// does not parse runs nothing, and its error lists the lines that are wrong.
func RunText(ctx context.Context, s *Session, src string, w io.Writer, verbose bool) (int, error) {
	cmds, err := ParseScript(src)
	if err != nil {
		return 0, err
	}
	fmt.Fprintf(w, "radio-emulator: %s radio, %s %s\n", s.target.Radio, s.target.Mode, s.target.Input)
	fmt.Fprintf(w, "identity: mac %s, rid %s\n\n", s.id.MAC, s.id.RID)
	failed, warnings := runCommands(ctx, s, cmds, &reporter{w: w, verbose: verbose})
	fmt.Fprintf(w, "\n%d failed check(s), %d warning(s)\n", failed, warnings)
	return failed, nil
}

// runCommands runs the commands in order. The current view is the one the last command left; a station or
// an episode keeps its listing on a stack, so back can return to it without a request. After a step that
// failed, the checks are skipped (they would test the view before that step) until the next step runs.
func runCommands(ctx context.Context, s *Session, cmds []Command, r *reporter) (failed, warnings int) {
	var cur View
	have, broken := false, false
	var listings []View
	fail := func(c Command, msg string) {
		r.step(c.Text, []Finding{errf("%s", msg)})
		broken = true
	}
	for _, c := range cmds {
		switch c.Op {
		case "start":
			cur, have, broken, listings = s.Start(ctx), true, false, nil
			r.view(c.Text, cur)
		case "walk":
			cur, have, broken, listings = walk(ctx, s, r), true, false, nil
		case "open":
			if !have {
				fail(c, "open before start: the script must start the radio first")
				continue
			}
			i, err := c.Pick.index(cur)
			if err != nil {
				fail(c, err.Error())
				continue
			}
			nv, err := s.Open(ctx, cur, i)
			if err != nil {
				fail(c, err.Error())
				continue
			}
			if nv.Kind == KindDetail {
				listings = append(listings, cur)
			}
			cur, broken = nv, false
			r.view(c.Text, cur)
		case "back":
			if !have {
				fail(c, "back before start")
				continue
			}
			if cur.Kind == KindDetail && len(listings) > 0 {
				cur, listings, broken = listings[len(listings)-1], listings[:len(listings)-1], false
				r.step(c.Text+" (to the listing)", nil)
				continue
			}
			nv, err := s.Back(ctx, cur)
			if err != nil {
				fail(c, err.Error())
				continue
			}
			cur, broken = nv, false
			r.view(c.Text, cur)
		case "refresh":
			if !have {
				fail(c, "refresh before start")
				continue
			}
			nv, err := s.Refresh(ctx, cur)
			if err != nil {
				fail(c, err.Error())
				continue
			}
			cur, broken = nv, false
			r.view(c.Text, cur)
		case "expect":
			switch {
			case !have:
				fail(c, "expect before start: the script must start the radio first")
			case broken:
				fmt.Fprintf(r.w, "skip %s (the step before it failed)\n", c.Text)
			default:
				r.step(c.Text, c.check(cur))
			}
		}
	}
	return r.failed, r.warnings
}

// index returns the position in the view of the item the pick names.
func (p Pick) index(v View) (int, error) {
	switch {
	case p.Index > 0:
		if p.Index > len(v.Items) {
			return 0, fmt.Errorf("the view has %d item(s), not %d", len(v.Items), p.Index)
		}
		return p.Index - 1, nil
	case p.Title != "":
		for i, it := range v.Items {
			if it.Title() == p.Title {
				return i, nil
			}
		}
		return 0, fmt.Errorf("no item titled %q in this view", p.Title)
	}
	want := map[string][]string{
		"dir":     {"Dir"},
		"station": {"Station"},
		"episode": {"ShowEpisode"},
		"play":    {"Station", "ShowEpisode"},
	}[p.First]
	for i, it := range v.Items {
		if contains(want, it.Type) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("no %s in this view", p.First)
}

// check evaluates an expect command against the view. It returns the findings of the check: none when it
// holds, one error when it does not.
func (c Command) check(v View) []Finding {
	fail := func(format string, a ...any) []Finding { return []Finding{errf(format, a...)} }
	switch c.Check {
	case "no errors":
		var errs []Finding
		for _, f := range viewFindings(v) {
			if f.Level == LevelError {
				errs = append(errs, f)
			}
		}
		if len(errs) > 0 {
			return fail("%d error(s), the first: %s", len(errs), errs[0].Text)
		}
	case "no warnings":
		for _, f := range viewFindings(v) {
			if f.Level >= LevelWarn {
				return fail("%s: %s", f.Level, f.Text)
			}
		}
	case "listing":
		if v.Kind != KindListing {
			return fail("the view is a detail, not a listing")
		}
	case "detail":
		if v.Kind != KindDetail {
			return fail("the view is a listing, not a detail")
		}
	case "title":
		if v.Title != c.Value {
			return fail("the title is %q", v.Title)
		}
	case "item":
		if c.At > 0 {
			if c.At > len(v.Items) {
				return fail("the view has %d item(s), none at %d; the items are %s", len(v.Items), c.At, titles(v))
			}
			if got := v.Items[c.At-1].Title(); got != c.Value {
				return fail("item %d is %q, not %q; the items are %s", c.At, got, c.Value, titles(v))
			}
			return nil
		}
		for _, it := range v.Items {
			if it.Title() == c.Value {
				return nil
			}
		}
		return fail("no item titled %q; the items are %s", c.Value, titles(v))
	case "items":
		n, _ := strconv.Atoi(c.Value)
		if len(v.Items) != n {
			return fail("the view has %d item(s), not %d", len(v.Items), n)
		}
	case "previous":
		if v.Previous == "" {
			return fail("the view has no previous page")
		}
	case "no previous":
		if v.Previous != "" {
			return fail("the view has a previous page: %s", v.Previous)
		}
	case "stream":
		if v.Kind != KindDetail || v.Detail == nil || v.Detail.Stream == nil {
			return fail("the view has no stream to check")
		}
		if got := v.Detail.Stream.ContentType; got != c.Value {
			return fail("the stream is %q, not %q", got, c.Value)
		}
	}
	return nil
}

// titles lists the titles of the items of a view, for a message.
func titles(v View) string {
	var out []string
	for _, it := range v.Items {
		out = append(out, strconv.Quote(it.Title()))
	}
	if len(out) == 0 {
		return "(none)"
	}
	return strings.Join(out, ", ")
}
