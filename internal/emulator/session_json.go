package emulator

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// The JSON radio (the Majority style of the airable API) identifies itself with its R-ID and a token in the
// Authorization header, sent on its API calls only. Its answers are JSON. The items are mapped to the same
// types as the XML radio's (Dir, Station, ShowEpisode), so the views, the walk and the terminal view do not
// depend on the protocol. What differs is in this file: the headers, the request for a station or an
// station (built from its id chain, not from its url), the back history, and the two requests of a play.

// jsonIndexPath is the path of the airable index, the first request of the radio.
const jsonIndexPath = "/"

// jsonHeader returns the headers of an API call: the Authorization header (base64 of "R-ID:token", the token
// is new for each call, as the radio's is), the language and the Accept header of the radio.
func (s *Session) jsonHeader() http.Header {
	tok := make([]byte, 16)
	_, _ = rand.Read(tok) // crypto/rand does not fail since Go 1.24
	h := http.Header{}
	h.Set("Authorization", base64.StdEncoding.EncodeToString([]byte(s.id.RID+":"+hex.EncodeToString(tok))))
	h.Set("Accept-Language", s.acceptLang)
	h.Set("Accept", "audio/aac;mp3;dash")
	return h
}

// jsonGet sends an API call of the JSON radio.
func (s *Session) jsonGet(ctx context.Context, rawURL string) Exchange {
	return s.client.Do(ctx, "GET", rawURL, s.jsonHeader(), true)
}

// jsonStart does what the radio does on power up: it asks for the airable index.
func (s *Session) jsonStart(ctx context.Context) View {
	return s.jsonListing(ctx, s.target.Base+jsonIndexPath, "Index", true, nil, nil)
}

// jsonListing fetches a listing (the index, a directory, a podcast or a list of stations) and checks it.
// fallback is the title when the answer has none. history are the URLs of the listings above this one, the
// nearest last; Back goes to the last. prior are exchanges that came before it in the same view.
func (s *Session) jsonListing(ctx context.Context, rawURL, fallback string, root bool, history []string, prior []Exchange) View {
	ex := s.jsonGet(ctx, rawURL)
	v := View{Kind: KindListing, Root: root, Title: fallback, URL: rawURL, History: history,
		Exchanges: append(append([]Exchange{}, prior...), ex)}
	if n := len(history); n > 0 {
		v.Previous = history[n-1]
	}
	if ex.Err != nil {
		v.Findings = []Finding{errf("request failed: %v", ex.Err)}
		return v
	}
	a, perr := ParseJSON([]byte(ex.Body))
	if perr == nil && a.Title != "" {
		v.Title = a.Title
	}
	if root {
		v.Findings = checkJSONIndex(s.target, ex, a, perr)
	} else {
		v.Findings = checkJSONList(s.target, ex, a, perr)
	}
	if perr == nil {
		v.Items = jsonItems(s.target.Base, a)
		v.Findings = append(v.Findings, hostWarnings(s.target, v.Items)...)
	}
	return v
}

// jsonItems maps the entries of a list to items. A directory, a service and an episode are followed by their
// url. A station is not: the radio requests the path built from its id chain (see jsonPath).
func jsonItems(base string, a jsonAnswer) []Item {
	var items []Item
	for _, e := range a.Entries {
		if len(e.ID) < 3 {
			continue // reported by the checks
		}
		switch e.ID[1] {
		case "directory", "service":
			items = append(items, Item{Type: "Dir", Fields: fields("Title", e.Title, "UrlDir", e.URL)})
		case "radio":
			items = append(items, Item{Type: "Station", Fields: fields(
				"Title", e.Title, "StationId", searchValue(e.ID[2]), "Path", jsonPath(base, e.ID))})
		case "episode":
			// the docs say the radio follows the url of an episode (not verified with a radio), unlike a station
			items = append(items, Item{Type: "ShowEpisode", Fields: fields(
				"Title", e.Title, "ShowEpisodeID", searchValue(e.ID[2]), "Path", e.URL)})
		}
	}
	return items
}

// jsonPath is the URL the radio requests for a station: its id chain joined with "/", as the docs describe
// (frontiersmart/radio/?sSearchtype=3&Search=1000). The query stays as it is in the id, so the string is
// built by concatenation, not with url.JoinPath, which would escape the "?". An episode is not requested
// this way: the docs say the radio follows its url.
func jsonPath(base string, id []string) string {
	return base + "/" + strings.Join(id, "/")
}

// searchValue returns the Search parameter of a query part of an id ("?sSearchtype=3&Search=1000").
func searchValue(part string) string {
	q, _ := url.ParseQuery(strings.TrimPrefix(part, "?"))
	return q.Get("Search")
}

// fields makes fields from name, value pairs.
func fields(kv ...string) []Field {
	out := make([]Field, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, Field{Name: kv[i], Value: kv[i+1]})
	}
	return out
}

// jsonOpen does what the radio does when a user selects an item: a directory is fetched by its url, a
// station is requested by its path, an episode by its url, and each is played.
func (s *Session) jsonOpen(ctx context.Context, v View, i int) (View, error) {
	if v.Kind != KindListing || i < 0 || i >= len(v.Items) {
		return v, fmt.Errorf("no item %d in this view", i)
	}
	it := v.Items[i]
	hist := append(append([]string{}, v.History...), v.URL)
	switch it.Type {
	case "Dir":
		u, _ := it.Get("UrlDir")
		return s.jsonListing(ctx, u, it.Title(), false, hist, nil), nil
	case "Station", "ShowEpisode":
		p, _ := it.Get("Path")
		return s.jsonDetail(ctx, it, p, hist), nil
	}
	return v, fmt.Errorf("the emulator cannot open an item of type %q", it.Type)
}

// jsonBack goes to the listing the view was opened from: the last URL of its history.
func (s *Session) jsonBack(ctx context.Context, v View) (View, error) {
	n := len(v.History)
	if n == 0 {
		return v, errorNoPrevious
	}
	prev := v.History[n-1]
	root := prev == s.target.Base+jsonIndexPath
	return s.jsonListing(ctx, prev, "Previous page", root, append([]string{}, v.History[:n-1]...), nil), nil
}

// jsonRefresh fetches a listing again with the same history.
func (s *Session) jsonRefresh(ctx context.Context, v View) (View, error) {
	if v.Kind != KindListing {
		return v, errorNotListing
	}
	return s.jsonListing(ctx, v.URL, v.Title, v.Root, v.History, nil), nil
}

// jsonDetail plays a station or an episode. The first request is the info at path, which must name a
// stream. The second is the play link of that stream: a redirect whose url is the audio. The stream and
// the logo are checked like the XML radio's, without the radio's headers.
func (s *Session) jsonDetail(ctx context.Context, listed Item, path string, history []string) View {
	ex := s.jsonGet(ctx, path)
	v := View{Kind: KindDetail, Title: listed.Title(), URL: path, Exchanges: []Exchange{ex}, Detail: &Detail{}, History: history}
	if n := len(history); n > 0 {
		v.Previous = history[n-1]
	}
	if ex.Err != nil {
		v.Findings = []Finding{errf("request failed: %v", ex.Err)}
		return v
	}
	a, perr := ParseJSON([]byte(ex.Body))
	v.Findings = checkJSONInfo(ex, a, perr)
	if perr != nil || len(a.Streams) == 0 || a.Streams[0].URL == "" {
		return v
	}
	if a.Title != "" {
		v.Title = a.Title
	}
	v.Detail.Item = infoItem(a, listed.Type)

	play := s.jsonGet(ctx, a.Streams[0].URL)
	v.Exchanges = append(v.Exchanges, play)
	if play.Err != nil {
		v.Findings = append(v.Findings, errf("play request failed: %v", play.Err))
		return v
	}
	pa, perr := ParseJSON([]byte(play.Body))
	v.Findings = append(v.Findings, checkJSONPlay(play, pa, perr)...)
	if perr != nil || pa.URL == "" {
		return v
	}
	stream := s.media(ctx, pa.URL, mediaStream, pa.Codec)
	v.Detail.Stream = &stream
	v.Exchanges = append(v.Exchanges, stream.Exchanges...)

	if len(a.Images) > 0 && a.Images[0].URL != "" {
		logo := s.media(ctx, a.Images[0].URL, mediaLogo, "")
		v.Detail.Logo = &logo
		v.Exchanges = append(v.Exchanges, logo.Exchanges...)
	}
	return v
}

// infoItem is the station or episode the radio shows: its fields as the answer gives them.
func infoItem(a jsonAnswer, typ string) Item {
	it := Item{Type: typ, Fields: fields("Title", a.Title, "Description", a.Description, "Codec", a.Codec, "Stream", a.Streams[0].URL)}
	if len(a.Images) > 0 {
		it.Fields = append(it.Fields, Field{Name: "Logo", Value: a.Images[0].URL})
	}
	return it
}
