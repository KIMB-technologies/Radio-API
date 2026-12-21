package emulator

import (
	"net/url"
	"strings"
)

// jsonEntryTypes are the types of a list entry the radio knows, the second part of the id chain.
var jsonEntryTypes = []string{"directory", "service", "radio", "episode"}

// checkJSONAnswer holds the checks every JSON answer gets: the redirect to the web interface, the status,
// and the content type. stop is true when the answer cannot be read at all.
func checkJSONAnswer(ex Exchange) (fs []Finding, stop bool) {
	if ex.FinalURL != "" && strings.HasPrefix(pathOf(ex.FinalURL), "/app/") {
		return []Finding{errf("the server redirected the radio to its web interface (%s): the radio is not known to the server, and new radios may not register (ALLOW_REGISTER)", ex.FinalURL)}, true
	}
	if ex.Status < 200 || ex.Status > 299 {
		return []Finding{errf("the answer has status %s", ex.StatusText)}, true
	}
	if ct := ex.Received.Get("Content-Type"); !strings.Contains(strings.ToLower(ct), "json") {
		fs = append(fs, warnf("the answer has the Content-Type %q, the radio expects JSON", ct))
	}
	if ex.BodyCut {
		fs = append(fs, warnf("the answer is longer than %d bytes, the rest was not checked", maxBody))
	}
	return fs, false
}

// checkJSONIndex checks the answer to GET / (the airable index): the id the radio checks for, and the two
// services it needs, the feeds (podcasts) and the radios (stations).
func checkJSONIndex(t Target, ex Exchange, a jsonAnswer, perr error) []Finding {
	fs, stop := checkJSONAnswer(ex)
	if stop {
		return fs
	}
	if perr != nil {
		return append(fs, errf("the answer is not JSON: %v", perr))
	}
	if !sameIDs(a.ID, "airable", "directory", "index") {
		fs = append(fs, errf("the index has the id %s, the radio expects airable/directory/index", joinID(a.ID)))
	}
	services := map[string]bool{}
	for _, e := range a.Entries {
		if len(e.ID) > 2 && e.ID[1] == "service" {
			services[e.ID[2]] = true
		}
	}
	for _, need := range []string{"feed", "radio"} {
		if !services[need] {
			fs = append(fs, errf("the index has no %s service (frontiersmart/service/%s), the radio needs both", need, need))
		}
	}
	return append(fs, checkJSONEntries(t, a)...)
}

// checkJSONList checks a listing answer (a directory, a podcast or a list of stations).
func checkJSONList(t Target, ex Exchange, a jsonAnswer, perr error) []Finding {
	fs, stop := checkJSONAnswer(ex)
	if stop {
		return fs
	}
	if perr != nil {
		return append(fs, errf("the answer is not JSON: %v", perr))
	}
	if len(a.Entries) == 0 {
		fs = append(fs, warnf("the list is empty"))
	}
	return append(fs, checkJSONEntries(t, a)...)
}

// checkJSONEntries checks the entries of a list: the id chain (type and id), the title, the URL of the
// entries the radio follows, and whether the URL uses HTTPS.
func checkJSONEntries(t Target, a jsonAnswer) []Finding {
	var fs []Finding
	for _, e := range a.Entries {
		if len(e.ID) < 3 {
			fs = append(fs, errf("entry %q has the id %s; the radio reads the type and the id after it", e.Title, joinID(e.ID)))
			continue
		}
		if !contains(jsonEntryTypes, e.ID[1]) {
			fs = append(fs, warnf("entry %q has the unknown type %q", e.Title, e.ID[1]))
			continue
		}
		if e.Title == "" {
			fs = append(fs, errf("entry of type %s has no title", e.ID[1]))
		}
		if e.ID[1] == "radio" || e.ID[1] == "episode" {
			// the radio requests a station and an episode by the path of their id (and by their url, which is the
			// same path): a url that is not that path would send the radio elsewhere
			if e.URL != "" && urlPath(e.URL) != "/"+joinID(e.ID) {
				fs = append(fs, errf("%q has the url %s, but the radio requests the path of its id, /%s", e.Title, e.URL, joinID(e.ID)))
			}
			continue
		}
		if e.ID[1] != "directory" && e.ID[1] != "service" {
			continue
		}
		if e.URL == "" {
			fs = append(fs, errf("%q has no url, the radio follows it", e.Title))
			continue
		}
		if strings.HasPrefix(strings.ToLower(e.URL), "http://") {
			fs = append(fs, warnf("%q points to an http URL (%s); the radio's API uses HTTPS", e.Title, e.URL))
		}
	}
	return fs
}

// checkJSONInfo checks the answer to a station or an episode request: it must have a stream to play.
func checkJSONInfo(ex Exchange, a jsonAnswer, perr error) []Finding {
	fs, stop := checkJSONAnswer(ex)
	if stop {
		return fs
	}
	if perr != nil {
		return append(fs, errf("the answer is not JSON: %v", perr))
	}
	if a.Title == "" {
		fs = append(fs, warnf("the answer has no title"))
	}
	if len(a.Streams) == 0 || a.Streams[0].URL == "" {
		return append(fs, errf("the answer has no streams[0].url: there is nothing to play"))
	}
	return fs
}

// checkJSONPlay checks the answer to the play link of a stream: a redirect whose url is the audio. The
// docs show the type redirect; another type is reported, not refused.
func checkJSONPlay(ex Exchange, a jsonAnswer, perr error) []Finding {
	fs, stop := checkJSONAnswer(ex)
	if stop {
		return fs
	}
	if perr != nil {
		return append(fs, errf("the play answer is not JSON: %v", perr))
	}
	if a.URL == "" {
		return append(fs, errf("the play answer has no url: there is no audio to play"))
	}
	if a.Type() != "redirect" {
		fs = append(fs, infof("the play answer has the type %q (the docs show redirect)", a.Type()))
	}
	return fs
}

// sameIDs reports whether the id chain is exactly the parts given.
func sameIDs(id []string, parts ...string) bool {
	if len(id) != len(parts) {
		return false
	}
	for i := range parts {
		if id[i] != parts[i] {
			return false
		}
	}
	return true
}

// urlPath returns the path of a URL, or the text itself if it does not parse.
func urlPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Path
}

// joinID shows an id chain the way the radio joins it, with "/".
func joinID(id []string) string {
	return strings.Join(id, "/")
}
