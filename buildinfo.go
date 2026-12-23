// Package buildinfo holds the version and the type (full or minimal) of this build. The VERSION file of the repo is embedded, so every
// build (go build, go test, scripts/build.sh) knows its version without extra flags.
package buildinfo

import (
	_ "embed"
	"errors"
	"regexp"
	"strings"
)

//go:embed VERSION
var versionFile string

// Info is the version of the build.
type Info struct {
	// Version is the first line of VERSION that is not empty and not a comment, e.g. "v3.0.2" or "ng-golang-dev".
	Version string
	// Development is false only for a release version of the form vX.Y.Z; every other version is a development build.
	Development bool
}

// releasePattern matches a release version: v, then three numbers, e.g. v3.0.2.
var releasePattern = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// ErrNoVersion means the VERSION file has no line that holds a version.
var ErrNoVersion = errors.New("VERSION has no version line")

// current is the version of this build, read from the embedded VERSION file once at start.
var current = mustParse(versionFile)

// Current returns the version of this build.
func Current() Info {
	return current
}

// Parse reads the content of a VERSION file. The version is the first line that is not empty and not a
// comment (a line starting with #), with surrounding whitespace removed. It is a release (Development false)
// only if it has the form vX.Y.Z.
func Parse(content string) (Info, error) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line) // also removes a CR of a CRLF line ending
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return Info{Version: line, Development: !releasePattern.MatchString(line)}, nil
	}
	return Info{}, ErrNoVersion
}

// mustParse is Parse for the embedded file. A VERSION file without a version breaks the build of the app,
// so it panics at start; the tests check the file in the repo.
func mustParse(content string) Info {
	info, err := Parse(content)
	if err != nil {
		panic(err)
	}
	return info
}
