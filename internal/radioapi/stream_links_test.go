package radioapi

import (
	"testing"

	"kimb-technologies.eu/radio-api/internal/store"
)

// Stream links carry the identity of the radio: mac for old radios, as the legacy app sent it, and rid for
// JSON radios, which have no MAC and send no Authorization header to audio streams.
func TestRadioParamOfStreamLinks(t *testing.T) {
	mac := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rid := "NAJJG59PI2T0K1L7L5Y8"
	if got := (session{radio: store.Radio{MAC: &mac}}).radioParam(); got != "&mac="+mac {
		t.Errorf("old radio: radioParam = %q, want mac", got)
	}
	if got := (session{radio: store.Radio{RID: &rid}}).radioParam(); got != "&rid="+rid {
		t.Errorf("JSON radio: radioParam = %q, want rid", got)
	}
	if got := (session{radio: store.Radio{}}).radioParam(); got != "" {
		t.Errorf("radio without identifiers: radioParam = %q, want empty", got)
	}
}
