package phpurl

import "testing"

func TestRawURLEncode(t *testing.T) {
	for in, want := range map[string]string{
		"jazz":         "jazz",
		"rock & roll":  "rock%20%26%20roll",
		"a/b":          "a%2Fb",
		"Baden-Württ.": "Baden-W%C3%BCrtt.",
		"~_.-":         "~_.-",
	} {
		if got := RawURLEncode(in); got != want {
			t.Errorf("RawURLEncode(%q) = %q, want %q", in, got, want)
		}
	}
}
