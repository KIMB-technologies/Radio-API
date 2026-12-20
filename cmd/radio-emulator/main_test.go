package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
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
		{"JSON radio not built yet", []string{"https://127.0.0.1:8443", "-identity", id}, "JSON radio is not built"},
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
		for _, want := range []string{"-lang", "-radio", "-mac", "-rid", "-identity", "-run-test", "-v", defaultIdentityPath()} {
			if !strings.Contains(help, want) {
				t.Errorf("%v: help lacks %q", args, want)
			}
		}
	}
}
