package radioapi

import (
	"testing"

	"kimb-technologies.eu/radio-api/internal/store"
)

// Stream links carry the MAC as the legacy app does. A JSON radio has no MAC, so its links must not
// carry an empty parameter; it identifies itself with its RID in the Authorization header.
func TestMacQueryOnlyForRadiosWithMAC(t *testing.T) {
	mac := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	withMAC := session{radio: store.Radio{MAC: &mac}}
	if got := withMAC.macQuery(); got != "&mac="+mac {
		t.Errorf("macQuery with MAC = %q", got)
	}
	withoutMAC := session{radio: store.Radio{}}
	if got := withoutMAC.macQuery(); got != "" {
		t.Errorf("macQuery without MAC = %q, want empty", got)
	}
}
