package i18n

import "strings"

// radioKeys maps the English texts of the radio tree (directory names, titles) to their i18n keys.
// The translations themselves live in the locale files.
var radioKeys = map[string]string{
	"Index":                           "radio.index",
	"Podcast":                         "radio.podcast",
	"Radio":                           "radio.stations",
	"Recent":                          "radio.recent",
	"Radio-Browser":                   "radio.radio_browser",
	"Stream":                          "radio.stream",
	"GUI-Code":                        "radio.gui_code",
	"Play Station":                    "radio.play_station",
	"Play Episode":                    "radio.play_episode",
	"Play Stream":                     "radio.play_stream",
	"Error":                           "radio.error",
	"Episodes":                        "radio.episodes",
	"List":                            "radio.list",
	"Categories":                      "radio.categories",
	"Countries":                       "radio.countries",
	"All States":                      "radio.all_states",
	"Languages":                       "radio.languages",
	"My Last":                         "radio.my_last",
	"Tags":                            "radio.tags",
	"Top Click":                       "radio.top_click",
	"Top Vote":                        "radio.top_vote",
	"Next Page":                       "radio.next_page",
	"You do not have last stations.":  "radio.no_last_stations",
	"You do not have recent streams.": "radio.no_recent",
}

// Translate returns the text of the radio tree in the language of m. The part before the first colon is
// translated when it is a known text, the rest, colon included, is kept. An unknown text is returned as it is.
func (m Messages) Translate(text string) string {
	suffix := ""
	if pos := strings.IndexByte(text, ':'); pos >= 0 {
		suffix = text[pos:]
		text = text[:pos]
	}
	if key, ok := radioKeys[text]; ok {
		if msg := m[key]; msg != "" {
			text = msg
		}
	}
	return text + suffix
}

// AcceptLanguage returns "de" if any entry of an Accept-Language header starts with de, as the legacy
// detectLanguage did, else DefaultLang.
func AcceptLanguage(header string) string {
	for _, entry := range strings.Split(header, ",") {
		entry = strings.TrimSpace(entry)
		if len(entry) > 2 {
			entry = entry[:2]
		}
		if strings.ToLower(entry) == "de" {
			return "de"
		}
	}
	return DefaultLang
}
