// Package radioid validates the identifiers used by the radio protocols.
package radioid

import "regexp"

var (
	macPattern = regexp.MustCompile(`^[0-9a-f]{28,40}$`)
	ridPattern = regexp.MustCompile(`^[0-9A-Z]{10,20}$`)
)

// ValidMAC reports whether s has the form of an old XML radio's MAC.
func ValidMAC(s string) bool { return macPattern.MatchString(s) }

// ValidRID reports whether s has the form of a new JSON radio's R-ID.
func ValidRID(s string) bool { return ridPattern.MatchString(s) }
