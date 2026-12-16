package natural

import "testing"

func TestLess(t *testing.T) {
	ordered := []string{"Episode 2", "Episode 10", "episode 11", "Zeta"}
	for i := 0; i+1 < len(ordered); i++ {
		if !Less(ordered[i], ordered[i+1]) {
			t.Errorf("%q should sort before %q", ordered[i], ordered[i+1])
		}
		if Less(ordered[i+1], ordered[i]) {
			t.Errorf("%q should not sort before %q", ordered[i+1], ordered[i])
		}
	}
}

func TestLessEqualStrings(t *testing.T) {
	if Less("abc", "ABC") || Less("ABC", "abc") {
		t.Error("case-only differences must compare equal")
	}
	if !Less("", "a") || Less("a", "") {
		t.Error("empty string must sort first")
	}
}
