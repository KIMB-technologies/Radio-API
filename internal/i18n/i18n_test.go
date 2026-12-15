package i18n

import "testing"

func TestLoadBundle(t *testing.T) {
	b, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := b.Languages(); len(got) != 2 || got[0] != "de" || got[1] != "en" {
		t.Errorf("Languages() = %v, want [de en]", got)
	}
	if b.Has("fr") || !b.Has("de") {
		t.Error("Has reports the wrong languages")
	}
	for _, lang := range []string{"de", "en"} {
		if msg := b.Messages(lang)["app.title"]; msg != "Radio-API" {
			t.Errorf("Messages(%s)[app.title] = %q", lang, msg)
		}
	}
	if b.Messages("de")["user.heading"] != "Ihre Radios" {
		t.Errorf("German text = %q", b.Messages("de")["user.heading"])
	}
}
