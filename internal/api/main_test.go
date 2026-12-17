package api

import (
	"os"
	"testing"

	"kimb-technologies.eu/radio-api/internal/auth"
)

// TestMain lowers the PBKDF2 work factor: the tests log in many times, and the real count takes about 0.3 s per hash.
func TestMain(m *testing.M) {
	auth.SetTestIterations(1000)
	os.Exit(m.Run())
}
