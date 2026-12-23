package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

func TestNewest(t *testing.T) {
	php := []release{{TagName: "v3.0.2"}, {TagName: "v3.0.0-php8-5-12"}, {TagName: "v2.9.2-note", Prerelease: true}, {TagName: "v1.0"}}
	tests := []struct {
		name     string
		releases []release
		want     string
	}{
		{"none", nil, ""},
		{"only PHP", php, ""},
		{"v0 is a prerelease", append([]release{{TagName: "v0.1.0", Prerelease: true}}, php...), "v0.1.0"},
		{"by number, not by order or text", []release{{TagName: "v0.9.1"}, {TagName: "v0.10.0"}, {TagName: "v0.2.30"}}, "v0.10.0"},
		{"v4 is above v0", []release{{TagName: "v0.10.0"}, {TagName: "v4.0.0"}, {TagName: "v3.9.9"}}, "v4.0.0"},
		{"v4 prerelease does not count", []release{{TagName: "v4.1.0", Prerelease: true}, {TagName: "v4.0.0"}}, "v4.0.0"},
		{"draft and other forms do not count", []release{{TagName: "v0.3.0", Draft: true}, {TagName: "v0.4.0-rc1"}, {TagName: "0.5.0"}, {TagName: "v0.2.0"}}, "v0.2.0"},
		{"number too large", []release{{TagName: "v99999999999999999999.0.0"}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := newest(tt.releases); got != tt.want {
				t.Errorf("newest = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCheck(t *testing.T) {
	const list = `[{"tag_name":"v3.0.2"},{"tag_name":"v0.2.0","prerelease":true},{"tag_name":"v0.1.0","prerelease":true}]`
	tests := []struct {
		current, body, latest string
		available             bool
	}{
		{"v0.1.0", list, "v0.2.0", true},
		{"v0.2.0", list, "v0.2.0", false},
		{"v0.3.0", list, "v0.2.0", false},
		{"ng-golang-dev", list, "v0.2.0", false},
		{"v0.1.0", `[]`, "", false},
	}
	for _, tt := range tests {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("User-Agent") != "KIMB-technologies/Radio-API/Go" {
				t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
			}
			fmt.Fprint(w, tt.body)
		}))
		c := New(outbound.NewClient(true), srv.URL, tt.current)
		if err := c.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		got := c.Status()
		if got.Latest != tt.latest || got.Available != tt.available || got.Checked.IsZero() {
			t.Errorf("%s: status = %+v, want latest %q, available %v", tt.current, got, tt.latest, tt.available)
		}
	}
}

// TestCheckFailureKeepsResult: an error answer (such as the rate limit) or a broken body changes nothing.
func TestCheckFailureKeepsResult(t *testing.T) {
	status, body := http.StatusOK, `[{"tag_name":"v0.2.0"}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	c := New(outbound.NewClient(true), srv.URL, "v0.1.0")
	if err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := c.Status()

	status = http.StatusForbidden
	if err := c.Check(context.Background()); err == nil {
		t.Error("status 403: no error")
	}
	status, body = http.StatusOK, `{"message":"not a list"}`
	if err := c.Check(context.Background()); err == nil {
		t.Error("broken body: no error")
	}
	if c.Status() != before {
		t.Errorf("status = %+v, want %+v", c.Status(), before)
	}
}

func TestNilChecker(t *testing.T) {
	var c *Checker
	if c.Status() != (Status{}) {
		t.Error("a nil checker has a result")
	}
}

// roundTrip is a fake transport: synctest needs a client without real connections.
type roundTrip func() (*http.Response, error)

func (f roundTrip) RoundTrip(*http.Request) (*http.Response, error) { return f() }

// TestRunSchedule: the first check is after a day, a failed one is repeated after a day, then every three days.
func TestRunSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var days []int
		client := &http.Client{Transport: roundTrip(func() (*http.Response, error) {
			days = append(days, int(time.Since(start)/(24*time.Hour)))
			rec := httptest.NewRecorder()
			if len(days) == 1 {
				rec.WriteHeader(http.StatusBadGateway)
			}
			fmt.Fprint(rec, `[]`)
			return rec.Result(), nil
		})}
		ctx, cancel := context.WithTimeout(t.Context(), 9*24*time.Hour)
		defer cancel()
		New(client, "https://example.org/", "v0.1.0").Run(ctx) // returns when ctx ends
		if want := []int{1, 2, 5, 8}; fmt.Sprint(days) != fmt.Sprint(want) {
			t.Errorf("checks on days %v, want %v", days, want)
		}
	})
}
