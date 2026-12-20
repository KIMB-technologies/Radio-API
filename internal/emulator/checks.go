package emulator

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Level is how serious a finding is. An error means the radio would not work with the answer.
type Level int

const (
	LevelInfo Level = iota
	LevelWarn
	LevelError
)

func (l Level) String() string {
	switch l {
	case LevelWarn:
		return "warn"
	case LevelError:
		return "error"
	}
	return "info"
}

// Finding is one check result for a view.
type Finding struct {
	Level Level
	Text  string
}

func errf(format string, a ...any) Finding {
	return Finding{Level: LevelError, Text: fmt.Sprintf(format, a...)}
}

func warnf(format string, a ...any) Finding {
	return Finding{Level: LevelWarn, Text: fmt.Sprintf(format, a...)}
}

func infof(format string, a ...any) Finding {
	return Finding{Level: LevelInfo, Text: fmt.Sprintf(format, a...)}
}

// navigationFields are the URLs the radio opens when the user goes to a directory or back.
var navigationFields = []string{"UrlDir", "UrlDirBackUp", "UrlPrevious", "UrlPreviousBackUp", "ShowOnDemandURL", "ShowOnDemandURLBackUp"}

// urlFields are all URLs in an item. The XML radio does not support HTTPS in any of them.
var urlFields = append([]string{"Logo", "StationUrl", "ShowEpisodeURL"}, navigationFields...)

// listRequired are the fields the radio needs in a listed item of each type.
var listRequired = map[string][]string{
	"Dir":          {"Title", "UrlDir"},
	"ShowOnDemand": {"ShowOnDemandID", "ShowOnDemandName", "ShowOnDemandURL"},
	"Station":      {"StationId", "StationName"},
	"ShowEpisode":  {"ShowEpisodeID", "ShowName", "ShowEpisodeName"},
	"Previous":     {"UrlPrevious"},
}

// searchRequired are the fields of the answer to a Search request (the radio reads all of them).
var searchRequired = map[string][]string{
	"Station": {"StationId", "StationName", "StationUrl", "StationDesc", "Logo", "StationFormat",
		"StationLocation", "StationBandWidth", "StationMime", "Relia"},
	"ShowEpisode": {"ShowEpisodeID", "ShowName", "Logo", "ShowEpisodeName", "ShowEpisodeURL",
		"BookmarkShow", "ShowDesc", "ShowFormat", "Lang", "Country", "ShowMime"},
}

// checkAnswer holds the checks every XML answer gets: the redirect to the web interface, the status, and
// the Content-Length header, without which the radio does not read the answer. stop is true when the
// answer cannot be a list at all, so the body is not parsed.
func checkAnswer(ex Exchange) (fs []Finding, stop bool) {
	if ex.FinalURL != "" && strings.HasPrefix(pathOf(ex.FinalURL), "/app/") {
		return []Finding{errf("the server redirected the radio to its web interface (%s): the radio is not known to the server, and new radios may not register (ALLOW_REGISTER)", ex.FinalURL)}, true
	}
	if ex.Status < 200 || ex.Status > 299 {
		return []Finding{errf("the answer has status %s", ex.StatusText)}, true
	}
	if ex.Received.Get("Content-Length") == "" {
		fs = append(fs, errf("no Content-Length header: the radio does not read an answer without one"))
	}
	if ex.BodyCut {
		fs = append(fs, warnf("the answer is longer than %d bytes, the rest was not checked", maxBody))
	}
	return fs, false
}

// checkListing checks a listing answer: the items, their fields and their URLs.
func checkListing(t Target, ex Exchange, l Listing, perr error) []Finding {
	fs, stop := checkAnswer(ex)
	if stop {
		return fs
	}
	if perr != nil {
		return append(fs, errf("the answer is not a valid XML list: %v", perr))
	}

	shown := 0
	for _, it := range l.Items {
		if it.Type != "Previous" {
			shown++
		}
	}
	if n, err := strconv.Atoi(l.Count); err != nil {
		fs = append(fs, warnf("ItemCount %q is not a number", l.Count))
	} else if n != -1 && n != shown {
		fs = append(fs, warnf("ItemCount is %d, the answer has %d items (Previous is not counted)", n, shown))
	}
	if len(l.Items) == 0 {
		fs = append(fs, warnf("the list is empty"))
	}

	for i, it := range l.Items {
		if it.Type == "Previous" && i != 0 {
			fs = append(fs, warnf("Previous is item %d; the radio expects it first", i+1))
		}
		fs = append(fs, checkItem(t, it, listRequired)...)
	}
	return append(fs, hostWarnings(t, l.Items)...)
}

// checkSearch checks the answer to a Search request for an item of type want (Station or ShowEpisode).
func checkSearch(t Target, ex Exchange, l Listing, perr error, want string) []Finding {
	fs, stop := checkAnswer(ex)
	if stop {
		return fs
	}
	if perr != nil {
		return append(fs, errf("the search answer is not a valid XML list: %v", perr))
	}
	var found []Item
	for _, it := range l.Items {
		if it.Type != "Previous" {
			found = append(found, it)
		}
	}
	if len(found) != 1 {
		return append(fs, errf("the search answer has %d items, the radio expects exactly one %s", len(found), want))
	}
	it := found[0]
	if it.Type != want {
		return append(fs, errf("the search answer is of type %q, the radio expects %s", it.Type, want))
	}
	fs = append(fs, checkItem(t, it, nil)...)
	fs = append(fs, hostWarnings(t, []Item{it})...)
	var missing []string
	for _, name := range searchRequired[want] {
		if !it.Has(name) {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		fs = append(fs, errf("the %s answer lacks %s; the radio reads all fields of it", want, strings.Join(missing, ", ")))
	}
	return fs
}

// checkItem checks one item: its required fields (from required, when not nil) and that its URLs are
// http. The hosts of its navigation URLs are checked by hostWarnings, once for all items.
func checkItem(t Target, it Item, required map[string][]string) []Finding {
	var fs []Finding
	title := it.Title()
	for _, name := range required[it.Type] {
		if v, ok := it.Get(name); !ok || (v == "" && name != "BookmarkShow") {
			fs = append(fs, errf("%s %q has no %s", it.Type, title, name))
		}
	}
	if it.Type != "Previous" && !knownType(it.Type) {
		fs = append(fs, warnf("item %q has an unknown ItemType %q", title, it.Type))
	}
	for _, name := range urlFields {
		v, ok := it.Get(name)
		if !ok || v == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(v), "https://") {
			fs = append(fs, errf("%s of %q is https (%s); the XML radio does not support HTTPS", name, title, v))
		}
	}
	return fs
}

// hostWarnings warns once for each host that navigation URLs of the items point to, when it is not the
// host the radio asked. It counts the items, so a list of many items gives one line per host, not one per item.
func hostWarnings(t Target, items []Item) []Finding {
	type foreign struct {
		items   int
		example string
	}
	found := map[string]*foreign{}
	var order []string
	for _, it := range items {
		seen := map[string]bool{}
		for _, name := range navigationFields {
			v, ok := it.Get(name)
			if !ok || v == "" {
				continue
			}
			u, err := url.Parse(v)
			if err != nil || u.Host == "" || strings.EqualFold(u.Host, t.Host) || seen[u.Host] {
				continue
			}
			seen[u.Host] = true
			f := found[u.Host]
			if f == nil {
				f = &foreign{example: fmt.Sprintf("%s of %q", name, it.Title())}
				found[u.Host] = f
				order = append(order, u.Host)
			}
			f.items++
		}
	}
	var fs []Finding
	for _, host := range order {
		f := found[host]
		fs = append(fs, warnf("%d item(s) point to %s, but the radio asked %s; the radio will request %s (e.g. %s)",
			f.items, host, t.Host, host, f.example))
	}
	return fs
}

func knownType(t string) bool {
	switch t {
	case "Dir", "Previous", "Station", "ShowOnDemand", "ShowEpisode":
		return true
	}
	return false
}

// pathOf returns the path of a URL, or "" if it does not parse.
func pathOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Path
}
