package radioapi

import (
	"strings"
	"testing"

	"kimb-technologies.eu/radio-api/internal/i18n"
)

func loadBundle(t *testing.T) *i18n.Bundle {
	t.Helper()
	b, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCleanTranslatesWithI18n(t *testing.T) {
	b := loadBundle(t)
	tests := []struct {
		lang, in  string
		translate bool
		want      string
	}{
		{"en", "Radio:Foo/bar", true, "Radio stations:Foobar"},
		{"de", "Radio:Foo/bar", true, "Radiosender:Foobar"},
		{"de", "Play Station", true, "Sender abspielen"},
		{"de", "Radio", false, "Radio"},
		{"de", "Unknown:text", true, "Unknown:text"},
		{"en", "a&b<c>\"d", true, "abcd"},
	}
	for _, tt := range tests {
		tx := NewText(b, tt.lang, "", false)
		if got := tx.Clean(tt.in, tt.translate); got != tt.want {
			t.Errorf("Clean(%q, %q, %v) = %q, want %q", tt.lang, tt.in, tt.translate, got, tt.want)
		}
	}
}

func TestNewTextFallsBackToEnglish(t *testing.T) {
	b := loadBundle(t)
	tx := NewText(b, "fr", "", false)
	if got := tx.Clean("Radio", true); got != "Radio stations" {
		t.Errorf("unknown language: got %q, want English", got)
	}
}

func TestCleanWithoutMessagesKeepsEnglish(t *testing.T) {
	if got := (Text{}).Clean("Radio", true); got != "Radio" {
		t.Errorf("no messages: got %q, want %q", got, "Radio")
	}
}

func TestCleanLimitsLength(t *testing.T) {
	long := strings.Repeat("ä", 150)
	if got := len([]rune((Text{}).Clean(long, false))); got != maxText {
		t.Errorf("length = %d, want %d", got, maxText)
	}
}

func TestLogoFallsBackToDefault(t *testing.T) {
	tx := Text{Base: "http://host/"}
	if got := tx.Logo(""); got != "http://host/media/default.png" {
		t.Errorf("empty logo = %q", got)
	}
	if got := tx.Logo("https://x/a.png"); got != "https://x/a.png" {
		t.Errorf("http logo = %q", got)
	}
}
