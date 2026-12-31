package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"kimb-technologies.eu/radio-api/internal/utils/auth"
)

// TestBusyLoginIs429: a password that could not be checked is no wrong password and no server error.
func TestBusyLoginIs429(t *testing.T) {
	rec := httptest.NewRecorder()
	writeStoreError(rec, fmt.Errorf("password hash: %w", auth.ErrBusy))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("status %d, Retry-After %q; want 429 with one", rec.Code, rec.Header().Get("Retry-After"))
	}
}
