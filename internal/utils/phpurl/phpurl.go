// Package phpurl escapes URL parts as the legacy PHP app did, so that the paths of the Radio-API and of the
// Radio-Browser requests stay the same.
package phpurl

import (
	"net/url"
	"strings"
)

// RawURLEncode is PHP rawurlencode: like url.QueryEscape, but a space is %20.
func RawURLEncode(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}
