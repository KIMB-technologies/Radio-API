package buildinfo

import (
	"errors"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    Info
	}{
		{"release", "v3.0.2\n", Info{Version: "v3.0.2", Development: false}},
		{"release without newline", "v10.12.7", Info{Version: "v10.12.7", Development: false}},
		{"release with CRLF", "v1.2.3\r\n", Info{Version: "v1.2.3", Development: false}},
		{"release after blank lines and comments", "\n# Versions\n\n  v1.0.0\nv0.9.0\n", Info{Version: "v1.0.0", Development: false}},
		{"indented comment", "   # comment\nv2.0.0", Info{Version: "v2.0.0", Development: false}},
		{"pre-release is development", "v1.2.3-rc1\n", Info{Version: "v1.2.3-rc1", Development: true}},
		{"missing v is development", "1.2.3\n", Info{Version: "1.2.3", Development: true}},
		{"two parts is development", "v1.2\n", Info{Version: "v1.2", Development: true}},
		{"four parts is development", "v1.2.3.4\n", Info{Version: "v1.2.3.4", Development: true}},
		{"branch name is development", "ng-golang-dev\n", Info{Version: "ng-golang-dev", Development: true}},
		{"version is kept as written", "  ng-golang-dev  \n", Info{Version: "ng-golang-dev", Development: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.content)
			if err != nil {
				t.Fatalf("Parse(%q) error: %v", tt.content, err)
			}
			if got != tt.want {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.content, got, tt.want)
			}
		})
	}
}

func TestParseWithoutVersion(t *testing.T) {
	for _, content := range []string{"", "\n\n", "# only a comment\n# another\n", "   \r\n"} {
		if _, err := Parse(content); !errors.Is(err, ErrNoVersion) {
			t.Errorf("Parse(%q) error = %v, want ErrNoVersion", content, err)
		}
	}
}

// TestEmbeddedVersion checks the VERSION file of the repo: the build must always find a version in it.
func TestEmbeddedVersion(t *testing.T) {
	info := Current()
	if info.Version == "" {
		t.Fatal("the embedded VERSION file has no version")
	}
	if want := mustParse(versionFile); info != want {
		t.Errorf("Current() = %+v, want %+v", info, want)
	}
}
