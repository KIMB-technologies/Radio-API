// Package i18n loads the UI texts from the INI files in locales/, embedded in the binary.
package i18n

import (
	"embed"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"gopkg.in/ini.v1"
)

//go:embed locales/*.ini
var localeFiles embed.FS

// DefaultLang is used when no supported language is requested.
const DefaultLang = "en"

// Messages maps message keys to their text.
type Messages map[string]string

// Bundle holds the messages of all languages.
type Bundle struct {
	langs map[string]Messages
}

// Load reads all locale files. Every language must have exactly the keys of DefaultLang.
func Load() (*Bundle, error) {
	entries, err := localeFiles.ReadDir("locales")
	if err != nil {
		return nil, err
	}
	b := &Bundle{langs: map[string]Messages{}}
	for _, e := range entries {
		data, err := localeFiles.ReadFile(path.Join("locales", e.Name()))
		if err != nil {
			return nil, err
		}
		file, err := ini.Load(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		msgs := Messages{}
		for _, key := range file.Section("").Keys() {
			msgs[key.Name()] = key.Value()
		}
		b.langs[strings.TrimSuffix(e.Name(), ".ini")] = msgs
	}

	base, ok := b.langs[DefaultLang]
	if !ok {
		return nil, errors.New("locales/" + DefaultLang + ".ini is missing")
	}
	for lang, msgs := range b.langs {
		for key := range base {
			if _, ok := msgs[key]; !ok {
				return nil, fmt.Errorf("%s.ini: missing key %s", lang, key)
			}
		}
		for key := range msgs {
			if _, ok := base[key]; !ok {
				return nil, fmt.Errorf("%s.ini: key %s is not in %s.ini", lang, key, DefaultLang)
			}
		}
	}
	return b, nil
}

// Has reports whether the bundle has messages for lang.
func (b *Bundle) Has(lang string) bool {
	_, ok := b.langs[lang]
	return ok
}

// Languages returns the supported language codes in alphabetical order.
func (b *Bundle) Languages() []string {
	out := make([]string, 0, len(b.langs))
	for lang := range b.langs {
		out = append(out, lang)
	}
	sort.Strings(out)
	return out
}

// Messages returns the messages of lang. It returns nil for an unsupported language; check with Has.
func (b *Bundle) Messages(lang string) Messages {
	return b.langs[lang]
}
