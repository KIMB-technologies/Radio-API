package radioserver

import (
	"context"
	"net/http"
	"testing"
)

// TestAllowedNetworksOfARadio checks that a radio with allowed networks answers only there, for both protocols, that
// other radios are not affected, and that removing the limit works at once.
func TestAllowedNetworksOfARadio(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rid := testRID
	jsonRadio, err := f.st.RegisterRadio(ctx, nil, &rid)
	if err != nil {
		t.Fatal(err)
	}

	// the test requests come from 192.0.2.1 (httptest.NewRequest)
	inside, outside := "192.0.2.0/24", "198.51.100.0/24, 2001:db8::/32"
	for _, tc := range []struct {
		name, path, other string
		header            map[string]string
		id                int
	}{
		{"XML", "/xml?mac=" + testMAC, "/xml?mac=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", nil, f.radio.ID},
		{"JSON", "/frontiersmart", "", jsonAuth(testRID), jsonRadio.ID},
	} {
		for _, step := range []struct {
			list *string
			want int
		}{{&inside, http.StatusOK}, {&outside, http.StatusForbidden}, {nil, http.StatusOK}} {
			if _, err := f.st.SetAllowedDomain(ctx, tc.id, step.list); err != nil {
				t.Fatal(err)
			}
			if rec := f.do(tc.path, tc.header); rec.Code != step.want {
				t.Errorf("%s with %v: status %d, want %d", tc.name, step.list, rec.Code, step.want)
			}
			if tc.other != "" {
				if rec := f.do(tc.other, nil); rec.Code != http.StatusOK {
					t.Errorf("%s: another radio got %d", tc.name, rec.Code)
				}
			}
		}
	}
}

// TestBrokenAllowedNetworksRefuse checks that a list that cannot be read lets no one in. The store refuses such a
// list, so the radio is given to the service directly.
func TestBrokenAllowedNetworksRefuse(t *testing.T) {
	f := newFixture(t)
	broken := "192.0.2.300"
	rd := f.radio
	rd.AllowedDomain = &broken
	if f.h.(*Server).svc.RadioAllows(rd, []byte{192, 0, 2, 1}) {
		t.Error("a list that cannot be read allows a client")
	}
}
