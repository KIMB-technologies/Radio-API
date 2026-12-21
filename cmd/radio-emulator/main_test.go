package main

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"kimb-technologies.eu/radio-api/internal/emulator"
)

// The usage errors need no network: each returns 2 before the first request.
func TestRunUsageErrors(t *testing.T) {
	id := filepath.Join(t.TempDir(), "identity.json")
	tests := []struct {
		name string
		args []string
		msg  string
	}{
		{"no arguments", nil, "missing argument"},
		{"flags but no server", []string{"-lang", "de"}, "missing argument"},
		{"two server arguments", []string{"http://127.0.0.1:8080", "extra", "-identity", id}, "unexpected argument \"extra\""},
		{"neither URL nor IP", []string{"my-radio.com", "-identity", id}, "neither an API URL"},
		{"bad language", []string{"http://127.0.0.1:8080", "-lang", "fr", "-identity", id}, "-lang must be en or de"},
		{"bad MAC", []string{"http://127.0.0.1:8080", "-mac", "ABC", "-identity", id}, "-mac"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := run(tt.args, &out, &errOut); code != 2 {
				t.Fatalf("exit code %d, want 2 (stderr: %s)", code, errOut.String())
			}
			if !strings.Contains(errOut.String(), tt.msg) {
				t.Errorf("stderr %q does not contain %q", errOut.String(), tt.msg)
			}
		})
	}
}

// -h lists the flags, wherever it is, with the real default of -identity.
func TestHelpListsFlags(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"http://127.0.0.1:8080", "-h"}, {"-h", "http://127.0.0.1:8080"}} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 0 {
			t.Fatalf("%v: exit code %d, want 0", args, code)
		}
		help := errOut.String()
		for _, want := range []string{"-lang", "-radio", "-mac", "-rid", "-identity", "-run-test", "-script", "-allow-real", "-v", defaultIdentityPath()} {
			if !strings.Contains(help, want) {
				t.Errorf("%v: help lacks %q", args, want)
			}
		}
	}
}

// askReal: the real server is never run against silently. Without a terminal it stops unless -allow-real
// is given; in a terminal it asks, and only y or yes goes on.
func TestAskReal(t *testing.T) {
	real := emulator.RealCheck{Name: "hama.wifiradiofrontier.com", IP: "203.0.113.5", Real: true}
	notReal := emulator.RealCheck{Name: "hama.wifiradiofrontier.com", IP: "192.168.1.5"}
	tests := []struct {
		name        string
		rc          emulator.RealCheck
		checkErr    error
		allow       bool
		interactive bool
		answer      string
		proceed     bool
		asked       bool // the prompt was shown
		msg         string
	}{
		{name: "not the real server", rc: notReal, proceed: true},
		{name: "check failed goes on with a note", rc: notReal, checkErr: errors.New("no DNS"), proceed: true, msg: "could not check"},
		{name: "real, -allow-real", rc: real, allow: true, proceed: true, msg: "-allow-real"},
		{name: "real, no terminal", rc: real, proceed: false, msg: "Add -allow-real"},
		{name: "real, terminal, yes", rc: real, interactive: true, answer: "y\n", proceed: true, asked: true},
		{name: "real, terminal, YES", rc: real, interactive: true, answer: "YES\n", proceed: true, asked: true},
		{name: "real, terminal, enter", rc: real, interactive: true, answer: "\n", proceed: false, asked: true, msg: "not run"},
		{name: "real, terminal, no", rc: real, interactive: true, answer: "n\n", proceed: false, asked: true, msg: "not run"},
		{name: "real, terminal, closed input", rc: real, interactive: true, answer: "", proceed: false, asked: true, msg: "not run"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var errOut bytes.Buffer
			got := askReal(tt.rc, tt.checkErr, tt.allow, tt.interactive, strings.NewReader(tt.answer), &errOut)
			if got != tt.proceed {
				t.Errorf("proceed = %v, want %v (stderr: %s)", got, tt.proceed, errOut.String())
			}
			if asked := strings.Contains(errOut.String(), "[y/N]"); asked != tt.asked {
				t.Errorf("prompt shown = %v, want %v", asked, tt.asked)
			}
			if tt.msg != "" && !strings.Contains(errOut.String(), tt.msg) {
				t.Errorf("stderr %q does not contain %q", errOut.String(), tt.msg)
			}
		})
	}
}
