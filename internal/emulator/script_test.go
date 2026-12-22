package emulator

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseScriptForms(t *testing.T) {
	src := "# comment\n\nstart # trailing comment\nopen \"Radio # 1\"\nopen 3\nopen first play\n" +
		"expect item \"Test FM\"\nexpect item 2 \"B\"\nexpect items 0\nexpect no previous\nexpect stream \"audio/mpeg\"\nback\nwalk\n"
	cmds, err := ParseScript(src)
	if err != nil {
		t.Fatal(err)
	}
	want := []Command{
		{Line: 3, Text: "start", Op: "start"},
		{Line: 4, Text: `open "Radio # 1"`, Op: "open", Pick: Pick{Title: "Radio # 1"}},
		{Line: 5, Text: "open 3", Op: "open", Pick: Pick{Index: 3}},
		{Line: 6, Text: "open first play", Op: "open", Pick: Pick{First: "play"}},
		{Line: 7, Text: `expect item "Test FM"`, Op: "expect", Check: "item", Value: "Test FM"},
		{Line: 8, Text: `expect item 2 "B"`, Op: "expect", Check: "item", Value: "B", At: 2},
		{Line: 9, Text: "expect items 0", Op: "expect", Check: "items", Value: "0"},
		{Line: 10, Text: "expect no previous", Op: "expect", Check: "no previous"},
		{Line: 11, Text: `expect stream "audio/mpeg"`, Op: "expect", Check: "stream", Value: "audio/mpeg"},
		{Line: 12, Text: "back", Op: "back"},
		{Line: 13, Text: "walk", Op: "walk"},
	}
	if len(cmds) != len(want) {
		t.Fatalf("%d commands, want %d", len(cmds), len(want))
	}
	for i := range want {
		if cmds[i] != want[i] {
			t.Errorf("command %d: %+v, want %+v", i, cmds[i], want[i])
		}
	}
}

// TestParseScriptErrors: each wrong line is reported with its number, and all of them are reported at once.
func TestParseScriptErrors(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"unknown command", "frobnicate", `line 1: unknown command "frobnicate"`},
		{"open without an item", "start\nopen", "line 2: open takes"},
		{"open with a wrong kind", "open first wrong", "line 1: open takes"},
		{"quoted command", `"start"`, `line 1: the command "start" is quoted`},
		{"argument to start", "start extra", "line 1: start takes no arguments"},
		{"unterminated quote", `open "Radio`, "line 1: a quoted word has no closing quote"},
		{"items not a number", "expect items many", "line 1: expect items takes a number"},
		{"title not quoted", "expect title Radio", "line 1: expect title takes a quoted text"},
		{"item at position 0", `expect item 0 "Radio"`, "line 1: expect item takes"},
		{"item position not quoted text", "expect item 2 Radio", "line 1: expect item takes"},
		{"expect without a check", "expect", "line 1: expect takes a check"},
		{"expect no alone", "expect no", "line 1: expect no takes errors, warnings or previous"},
		{"unknown check", "expect colour red", `line 1: unknown check "colour"`},
		{"two wrong lines", "bogus\n\nopen\n", "line 1: unknown command"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseScript(tt.src)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %v, want it to contain %q", err, tt.want)
			}
		})
	}
	_, err := ParseScript("bogus\n\nopen\n")
	if err == nil || !strings.Contains(err.Error(), "line 3: open takes") {
		t.Errorf("want the error of line 3 too, got %v", err)
	}
}

func TestDefaultScriptParses(t *testing.T) {
	cmds, err := ParseScript(DefaultScript())
	if err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 1 || cmds[0].Op != "walk" {
		t.Errorf("the default script is the walk, got %+v", cmds)
	}
}

// TestScriptFilesAgainstFakes runs each script of testdata against the fake radio its name names: xml-*.emu
// against the XML fake, json-*.emu against the JSON fake. Every check of a script must hold.
func TestScriptFilesAgainstFakes(t *testing.T) {
	files, err := filepath.Glob("testdata/*.emu")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 4 {
		t.Fatalf("found %d script files, want the examples", len(files))
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var s *Session
			switch name := filepath.Base(file); {
			case strings.HasPrefix(name, "xml-"):
				_, srv := newFakeServer(t, faults{})
				s = session(t, srv.URL)
			case strings.HasPrefix(name, "json-"):
				_, srv := newFakeJSON(t, jsonFaults{})
				s = session(t, srv.URL)
			default:
				t.Fatalf("name the script xml-... or json-..., so that it knows its radio")
			}
			var out bytes.Buffer
			failed, err := RunText(context.Background(), s, string(src), &out, false)
			if err != nil {
				t.Fatal(err)
			}
			if failed != 0 {
				t.Errorf("%d failed check(s):\n%s", failed, out.String())
			}
		})
	}
}

// TestScriptChecksFail: a radio that does not hold up gives a FAIL line for each check that does not hold.
// The script goes on after a failed step, but the checks after a failed open are skipped, since they would
// test the view before it.
func TestScriptChecksFail(t *testing.T) {
	_, srv := newFakeServer(t, faults{noLength: true})
	s := session(t, srv.URL)
	src := "start\nexpect no errors\nexpect item \"Nope\"\nexpect item 99 \"Nope\"\nopen \"Nope\"\nexpect title \"Start\"\n"
	var out bytes.Buffer
	failed, err := RunText(context.Background(), s, src, &out, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`FAIL expect no errors`,
		`FAIL expect item "Nope"`,
		`no item titled "Nope" in this view`,
		`FAIL expect item 99 "Nope"`,
		`skip expect title "Start" (the step before it failed)`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output has no %q:\n%s", want, out.String())
		}
	}
	if failed < 3 {
		t.Errorf("%d failed checks, want at least 3:\n%s", failed, out.String())
	}
}

// TestScriptNeedsStart: a command that needs a view before any start says so, and runs nothing.
func TestScriptNeedsStart(t *testing.T) {
	_, srv := newFakeServer(t, faults{})
	s := session(t, srv.URL)
	var out bytes.Buffer
	failed, err := RunText(context.Background(), s, "open 1\nexpect no errors\n", &out, false)
	if err != nil {
		t.Fatal(err)
	}
	if failed != 2 || !strings.Contains(out.String(), "open before start") || !strings.Contains(out.String(), "expect before start") {
		t.Errorf("failed %d, output:\n%s", failed, out.String())
	}
}

// TestScriptWithSyntaxErrorRunsNothing: a script that does not parse gives its errors and no request.
func TestScriptWithSyntaxErrorRunsNothing(t *testing.T) {
	fr, srv := newFakeServer(t, faults{})
	s := session(t, srv.URL)
	var out bytes.Buffer
	if _, err := RunText(context.Background(), s, "start\nbogus\n", &out, false); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("error %v, want line 2", err)
	}
	if out.Len() != 0 || len(fr.requests) != 0 {
		t.Errorf("a script with an error ran: output %q, %d request(s)", out.String(), len(fr.requests))
	}
}
