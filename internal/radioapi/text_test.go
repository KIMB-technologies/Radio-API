package radioapi

import (
	"strings"
	"testing"

	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/service"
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

func TestImageURLs(t *testing.T) {
	tx := Text{Base: "http://host/"}
	tests := []struct {
		name string
		img  service.Image
		want string
	}{
		{"no logo, no image route", service.Image{}, "http://host/logo-default.png"},
		{"outside logo", service.Image{URL: "https://x/a.png"}, "https://x/a.png"},
		{"outside logo that is not http", service.Image{URL: "ftp://x/a.png"}, "http://host/logo-default.png"},
		{"image route", service.Image{RadioID: 7, ImageID: "1001", URL: "https://x/a.png"}, "http://host/api/radios/7/utils/image/1001"},
		{"image route of a Radio-Browser station", service.Image{RadioID: 7, ImageID: "0123456789abcdef0123456789abcdef"}, "http://host/api/radios/7/utils/image/0123456789abcdef0123456789abcdef"},
		{"non-http scheme starting with http", service.Image{URL: "http-evil:foo"}, "http://host/logo-default.png"},
	}
	for _, tt := range tests {
		if got := tx.Image(tt.img); got != tt.want {
			t.Errorf("%s: Image = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestCleanURLWithoutScheme(t *testing.T) {
	tx := Text{Secure: true, Base: "https://host/"}
	if got := tx.CleanURL("/xml/stations", true); got != "/xml/stations" {
		t.Errorf("CleanURL relative = %q, want /xml/stations", got)
	}
	if got := tx.CleanURL("", true); got != "" {
		t.Errorf("CleanURL empty = %q, want empty", got)
	}
}
