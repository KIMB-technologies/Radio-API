// Package natural compares strings in the order the legacy radio lists use.
package natural

import (
	"sort"
	"strings"
)

// Less reports whether a sorts before b. The comparison is case-insensitive and compares digit runs by their
// numeric value, so "Episode 2" sorts before "Episode 10".
func Less(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		if isDigit(a[0]) && isDigit(b[0]) {
			na, ra := splitDigits(a)
			nb, rb := splitDigits(b)
			na, nb = strings.TrimLeft(na, "0"), strings.TrimLeft(nb, "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = ra, rb
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

// SortBy sorts list by the key of each entry, in the order of Less. Entries with the same key keep their order.
func SortBy[T any](list []T, key func(T) string) {
	sort.SliceStable(list, func(i, j int) bool { return Less(key(list[i]), key(list[j])) })
}

// isDigit reports whether c is an ASCII digit.
func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// splitDigits splits s into its leading digit run and the rest.
func splitDigits(s string) (string, string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i], s[i:]
}
