package radioapi

import (
	"net/url"
	"strings"

	"kimb-technologies.eu/radio-api/internal/i18n"
)

// maxText is the longest text a radio shows (legacy cleanText).
const maxText = 100

// Text prepares the texts and URLs of one response: it translates known
// words, removes characters a radio cannot show and fixes the URL scheme to
// the one of the request.
type Text struct {
	Msgs   i18n.Messages // texts of the response language, from the i18n bundle
	Secure bool          // the request came in over HTTPS
	Base   string        // radio base URL with trailing slash, e.g. http://host:8080/
}

// NewText returns the texts for a response in lang ("de" or "en"). An unknown
// language falls back to English.
func NewText(b *i18n.Bundle, lang, base string, secure bool) Text {
	t := Text{Secure: secure, Base: base}
	if b != nil {
		if !b.Has(lang) {
			lang = i18n.DefaultLang
		}
		t.Msgs = b.Messages(lang)
	}
	return t
}

// URL returns the absolute URL of a radio path, e.g. "list?tid=1".
func (t Text) URL(path string) string {
	return t.Base + path
}

// Clean removes the characters " & < > / and cuts the text to 100 characters
// (legacy cleanText). With translate, the part before the first colon is
// translated and the rest, including the colon, is kept.
func (t Text) Clean(s string, translate bool) string {
	s = strings.ToValidUTF8(s, "")
	if translate {
		suffix := ""
		if pos := strings.IndexByte(s, ':'); pos >= 0 {
			suffix = s[pos:]
			s = s[:pos]
		}
		if key, ok := radioTextKeys[s]; ok {
			if msg := t.Msgs[key]; msg != "" {
				s = msg
			}
		}
		s += suffix
	}
	s = strings.NewReplacer(`"`, "", "&", "", "<", "", ">", "", "/", "").Replace(s)
	if r := []rune(s); len(r) > maxText {
		s = string(r[:maxText])
	}
	return s
}

// CleanURL removes < and > and sets the scheme to http or https, as the
// request was made (legacy cleanUrl). With addHTTPS false, an http:// URL is
// kept as it is.
func (t Text) CleanURL(s string, addHTTPS bool) string {
	u := strings.NewReplacer("<", "", ">", "").Replace(strings.ToValidUTF8(s, ""))
	if !addHTTPS && strings.HasPrefix(u, "http://") {
		return u
	}
	scheme := "http:"
	if t.Secure {
		scheme = "https:"
	}
	i := strings.Index(u, "//")
	if i < 0 {
		i = 0
	}
	return scheme + u[i:]
}

// rawURLEncode is PHP rawurlencode: like url.QueryEscape, but a space is %20.
func rawURLEncode(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// phpEmpty reports whether a query value is empty in PHP terms, where "0" is empty too.
func phpEmpty(s string) bool {
	return s == "" || s == "0"
}

// radioTextKeys maps the legacy English texts of the radio protocol to their
// i18n keys. The translations themselves live in the locale files.
var radioTextKeys = map[string]string{
	"Index":                          "radio.index",
	"Podcast":                        "radio.podcast",
	"Radio":                          "radio.stations",
	"Radio-Browser":                  "radio.radio_browser",
	"Stream":                         "radio.stream",
	"GUI-Code":                       "radio.gui_code",
	"Play Station":                   "radio.play_station",
	"Play Episode":                   "radio.play_episode",
	"Play Stream":                    "radio.play_stream",
	"Error":                          "radio.error",
	"Episodes":                       "radio.episodes",
	"List":                           "radio.list",
	"Categories":                     "radio.categories",
	"Countries":                      "radio.countries",
	"All States":                     "radio.all_states",
	"Languages":                      "radio.languages",
	"My Last":                        "radio.my_last",
	"Tags":                           "radio.tags",
	"Top Click":                      "radio.top_click",
	"Top Vote":                       "radio.top_vote",
	"Next Page":                      "radio.next_page",
	"You do not have last stations.": "radio.no_last_stations",
}

// Logo returns the logo URL of a radio (legacy RadioLogo::logoUrl without the
// logo cache): a logo that is not an http URL is replaced by the default logo.
func (t Text) Logo(logo string) string {
	if !strings.HasPrefix(logo, "http") {
		return t.URL("media/default.png")
	}
	return logo
}
