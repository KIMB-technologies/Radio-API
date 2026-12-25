package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	buildinfo "kimb-technologies.eu/radio-api"
	"kimb-technologies.eu/radio-api/internal/media/images"
	"kimb-technologies.eu/radio-api/internal/update"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// TestVersionNeedsNoLogin checks the shape of GET /api/version: every key is there, latest and checked are
// null (no update check), and development and version come from the build.
func TestVersionNeedsNoLogin(t *testing.T) {
	f := newFixture(t)
	rec := f.do("GET", "/api/version", "", nil)
	f.expect(rec, http.StatusOK)

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	for _, key := range []string{"version", "build", "latest", "checked", "update_available", "development"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("key %q missing in %s", key, rec.Body.String())
		}
	}
	if string(raw["latest"]) != "null" || string(raw["checked"]) != "null" {
		t.Errorf("latest and checked = %s and %s, want null and null", raw["latest"], raw["checked"])
	}

	if string(raw["update_available"]) != "false" {
		t.Errorf("update_available = %s, want false", raw["update_available"])
	}

	info := buildinfo.Current()
	got := decode[Version](t, rec)
	if got.Version != info.Version || got.Development != info.Development {
		t.Errorf("version = %+v, want version %q development %v", got, info.Version, info.Development)
	}
	want := Minimal
	if images.Available {
		want = Full
	}
	if got.Build != want {
		t.Errorf("build = %q, want %q", got.Build, want)
	}
	if info.Version == "" {
		t.Error("the build has no version")
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
}

// TestVersionUpdate: the result of the update check is in the answer.
func TestVersionUpdate(t *testing.T) {
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `[{"tag_name":"v3.0.2"},{"tag_name":"v0.2.0","prerelease":true}]`)
	}))
	defer releases.Close()
	updates := update.New(outbound.NewClient(true), releases.URL, "v0.1.0")
	if err := updates.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	f.h = newTestServer(f.st, testOptions{Updates: updates}, func() time.Time { return f.now })
	got := decode[Version](t, f.do("GET", "/api/version", "", nil))
	if got.Latest == nil || *got.Latest != "v0.2.0" || got.Checked == nil || !got.UpdateAvailable {
		t.Errorf("version = %+v, want latest v0.2.0, checked and update_available", got)
	}
}

// TestVersionIgnoresBadToken: the route is open, so a wrong token does not matter either.
func TestVersionIgnoresBadToken(t *testing.T) {
	f := newFixture(t)
	f.expect(f.do("GET", "/api/version", "not-a-token", nil), http.StatusOK)
	f.expect(f.do("GET", "/api/healthz", "not-a-token", nil), http.StatusOK)
}

func TestHealthzOK(t *testing.T) {
	f := newFixture(t)
	rec := f.do("GET", "/api/healthz", "", nil)
	f.expect(rec, http.StatusOK)
	got := decode[Health](t, rec)
	if got.Status != HealthStatusOk || got.Checks["database"] != HealthChecksOk || len(got.Checks) != 1 {
		t.Errorf("healthz = %+v, want status ok and database ok", got)
	}
}

// TestHealthzDatabaseDown: a closed database fails the check, so the answer is 503 and the status error.
func TestHealthzDatabaseDown(t *testing.T) {
	f := newFixture(t)
	if err := f.st.Close(); err != nil {
		t.Fatal(err)
	}
	rec := f.do("GET", "/api/healthz", "", nil)
	f.expect(rec, http.StatusServiceUnavailable)
	got := decode[Health](t, rec)
	if got.Status != HealthStatusError || got.Checks["database"] != HealthChecksError {
		t.Errorf("healthz = %+v, want status error and database error", got)
	}
}

// newHealthFixture is newFixture with a logo cache (nil for IMAGE_CACHE off).
func newHealthFixture(t *testing.T, cache *images.Cache) *fixture {
	t.Helper()
	f := &fixture{t: t, st: openStore(t), now: time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)}
	if err := EnsureInitialAdmin(context.Background(), f.st, adminUser, adminPW); err != nil {
		t.Fatal(err)
	}
	f.h = newTestServer(f.st, testOptions{TokenExpire: 2 * time.Hour, AllowRegister: true, ImageCache: cache}, func() time.Time { return f.now })
	return f
}

// TestHealthzImageCacheOff: without a logo cache, only the database is checked.
func TestHealthzImageCacheOff(t *testing.T) {
	f := newHealthFixture(t, nil)
	got := decode[Health](t, f.do("GET", "/api/healthz", "", nil))
	if _, ok := got.Checks["image_cache"]; ok || len(got.Checks) != 1 {
		t.Errorf("checks = %v, want only the database", got.Checks)
	}
}

// TestHealthzImageCache: a writable logo cache passes; a cache directory that is gone fails the check with 503,
// while the database check still passes.
func TestHealthzImageCache(t *testing.T) {
	if !images.Available {
		t.Skip("minimal build: no logo cache")
	}
	dir := filepath.Join(t.TempDir(), "logos")
	cache, err := images.New(dir, outbound.NewClient(true), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	f := newHealthFixture(t, cache)

	rec := f.do("GET", "/api/healthz", "", nil)
	f.expect(rec, http.StatusOK)
	got := decode[Health](t, rec)
	if got.Checks["image_cache"] != HealthChecksOk || got.Checks["database"] != HealthChecksOk || got.Checks["image_conversion"] != HealthChecksOk {
		t.Errorf("checks = %v, want database, image_cache and image_conversion ok", got.Checks)
	}

	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	rec = f.do("GET", "/api/healthz", "", nil)
	f.expect(rec, http.StatusServiceUnavailable)
	got = decode[Health](t, rec)
	if got.Status != HealthStatusError || got.Checks["image_cache"] != HealthChecksError || got.Checks["database"] != HealthChecksOk {
		t.Errorf("healthz = %+v, want status error, image_cache error, database ok", got)
	}
}
