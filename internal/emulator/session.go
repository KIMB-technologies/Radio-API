package emulator

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// The paths and fixed parameters of the XML radio (the legacy radio's own values).
const (
	xmlLoginPath = "/setupapp/hama/asp/BrowseXML/loginXML.asp"
	xmlSearch    = "/setupapp/hama/asp/BrowseXML/Search.asp"
	xmlFver      = "8"
	xmlVen       = "hama7"
)

// ParseLang maps the -lang value to the language the server should answer in. The XML radio sends it as
// dlang (eng or ger), the JSON radio as Accept-Language.
func ParseLang(s string) (string, error) {
	switch strings.ToLower(s) {
	case "", "en":
		return "en", nil
	case "de":
		return "de", nil
	}
	return "", fmt.Errorf("-lang must be en or de, not %q", s)
}

// Kind tells a listing (a directory or a start page) from a detail view (a station or an episode).
type Kind int

const (
	KindListing Kind = iota
	KindDetail
)

// View is what the radio shows on its display: a listing with its items, or the details of one item,
// with the requests and checks behind it.
type View struct {
	Kind      Kind
	Root      bool // the start page
	Title     string
	URL       string     // the URL the radio asked for (with its parameters)
	Exchanges []Exchange // the requests made for this view, in order
	Items     []Item     // KindListing
	Previous  string     // the URL Back goes to (from the Previous item), "" if none
	History   []string   // JSON radio: the URLs of the listings above this view, the nearest last
	Detail    *Detail    // KindDetail
	Findings  []Finding
}

// Detail is a station or an episode the radio plays: the answer of the Search request and the checks of
// its stream and logo.
type Detail struct {
	Item   Item
	Stream *Media
	Logo   *Media
}

// Session is one run of the emulator against a server. It keeps the identity, the language and the
// client, and does what the radio does for each user action.
type Session struct {
	target     Target
	id         Identity
	dlang      string // XML radio: the dlang parameter (eng or ger)
	acceptLang string // JSON radio: the Accept-Language header (en-US or de-DE)
	client     *Client
}

// errors of the views, shared by the XML and the JSON radio
var (
	errorNoPrevious = errors.New("this view has no previous page")
	errorNotListing = errors.New("only a listing is refreshed")
)

// NewSession returns a session for target. lang is "en" or "de".
func NewSession(target Target, id Identity, lang string) (*Session, error) {
	dlang, acceptLang := "eng", "en-US"
	if lang == "de" {
		dlang, acceptLang = "ger", "de-DE"
	}
	return &Session{target: target, id: id, dlang: dlang, acceptLang: acceptLang, client: NewClient(target)}, nil
}

// Target returns the target of the session.
func (s *Session) Target() Target { return s.target }

// Identity returns the identity the session presents.
func (s *Session) Identity() Identity { return s.id }

// withParams adds the parameters the XML radio appends to every call of its API: mac, dlang, fver and
// ven. Stream and logo URLs never get them, so the radio does not leak its MAC to other servers.
func (s *Session) withParams(raw string) string {
	sep := "?"
	switch {
	case strings.HasSuffix(raw, "?") || strings.HasSuffix(raw, "&"):
		sep = ""
	case strings.Contains(raw, "?"):
		sep = "&"
	}
	return raw + sep + "mac=" + url.QueryEscape(s.id.MAC) + "&dlang=" + s.dlang + "&fver=" + xmlFver + "&ven=" + xmlVen
}

// Start does what the radio does on power up: the login check, then the start page. The login check is
// a GET of loginXML.asp?token=0 without parameters, which must answer with EncryptedToken.
func (s *Session) Start(ctx context.Context) View {
	if s.target.Radio == RadioJSON {
		return s.jsonStart(ctx)
	}
	login := s.client.Do(ctx, "GET", s.target.Base+xmlLoginPath+"?token=0", nil, true)
	var fs []Finding
	switch {
	case login.Err != nil:
		fs = append(fs, errf("login check failed: %v", login.Err))
	case !strings.Contains(login.Body, "<EncryptedToken>"):
		fs = append(fs, errf("login check: the answer has no <EncryptedToken>, the radio stops here"))
	default:
		fs = append(fs, infof("login check answered with EncryptedToken"))
	}
	return s.listing(ctx, s.withParams(s.target.Base+xmlLoginPath+"?gofile="), "Start", true, []Exchange{login}, fs)
}

// Open does what the radio does when a user selects an item: a directory or a podcast is fetched, a
// station or an episode is looked up with a Search request and its stream and logo are checked.
func (s *Session) Open(ctx context.Context, v View, i int) (View, error) {
	if s.target.Radio == RadioJSON {
		return s.jsonOpen(ctx, v, i)
	}
	if v.Kind != KindListing || i < 0 || i >= len(v.Items) {
		return v, fmt.Errorf("no item %d in this view", i)
	}
	it := v.Items[i]
	switch it.Type {
	case "Previous":
		return s.Back(ctx, v)
	case "Dir":
		u, _ := it.Get("UrlDir")
		return s.listing(ctx, s.withParams(u), it.Title(), false, nil, nil), nil
	case "ShowOnDemand":
		u, _ := it.Get("ShowOnDemandURL")
		return s.listing(ctx, s.withParams(u), it.Title(), false, nil, nil), nil
	case "Station":
		id, _ := it.Get("StationId")
		return s.detail(ctx, it, fmt.Sprintf("%s?sSearchtype=3&Search=%s", xmlSearch, url.QueryEscape(id)), "Station", "StationUrl", "Logo", "StationMime"), nil
	case "ShowEpisode":
		id, _ := it.Get("ShowEpisodeID")
		return s.detail(ctx, it, fmt.Sprintf("%s?sSearchtype=5&Search=%s", xmlSearch, url.QueryEscape(id)), "ShowEpisode", "ShowEpisodeURL", "Logo", "ShowMime"), nil
	}
	return v, fmt.Errorf("the emulator cannot open an item of type %q", it.Type)
}

// Back does what the radio does with the back button: it fetches the URL of the Previous item of the view.
func (s *Session) Back(ctx context.Context, v View) (View, error) {
	if s.target.Radio == RadioJSON {
		return s.jsonBack(ctx, v)
	}
	if v.Previous == "" {
		return v, errorNoPrevious
	}
	return s.listing(ctx, s.withParams(v.Previous), "Previous page", false, nil, nil), nil
}

// Refresh fetches a listing again. A detail view is only played again by opening its item again.
func (s *Session) Refresh(ctx context.Context, v View) (View, error) {
	if s.target.Radio == RadioJSON {
		return s.jsonRefresh(ctx, v)
	}
	if v.Kind != KindListing {
		return v, errorNotListing
	}
	return s.listing(ctx, v.URL, v.Title, v.Root, nil, nil), nil
}

// listing fetches a listing and checks its answer. root is true for the start page, which has no Previous
// item. prior are exchanges that came before it in the same view.
func (s *Session) listing(ctx context.Context, rawURL, title string, root bool, prior []Exchange, fs []Finding) View {
	ex := s.client.Do(ctx, "GET", rawURL, nil, true)
	// the start page is also reached through its GUI-Code entry (?go=initial), which has no Previous item
	root = root || strings.Contains(rawURL, "go=initial")
	v := View{Kind: KindListing, Root: root, Title: title, URL: rawURL, Exchanges: append(prior, ex), Findings: fs}
	if ex.Err != nil {
		v.Findings = append(v.Findings, errf("request failed: %v", ex.Err))
		return v
	}
	l, err := ParseListing([]byte(ex.Body))
	v.Items = l.Items
	v.Findings = append(v.Findings, checkListing(s.target, ex, l, err)...)
	hasPrevious := false
	for _, it := range l.Items {
		if it.Type == "Previous" {
			hasPrevious = true
			v.Previous, _ = it.Get("UrlPrevious")
			break
		}
	}
	if !hasPrevious && !root && err == nil {
		v.Findings = append(v.Findings, warnf("no Previous item: the radio has no back button on this list"))
	}
	return v
}

// detail plays one station or episode: the Search request the radio sends, then the checks of the stream
// and the logo from the answer. The stream and logo are not requested with the radio parameters.
func (s *Session) detail(ctx context.Context, listed Item, searchPath, want, streamField, logoField, mimeField string) View {
	searchURL := s.withParams(s.target.Base + searchPath)
	ex := s.client.Do(ctx, "GET", searchURL, nil, true)
	v := View{Kind: KindDetail, Title: listed.Title(), URL: searchURL, Exchanges: []Exchange{ex}, Detail: &Detail{}}
	if ex.Err != nil {
		v.Findings = append(v.Findings, errf("search request failed: %v", ex.Err))
		return v
	}
	l, err := ParseListing([]byte(ex.Body))
	v.Findings = append(v.Findings, checkSearch(s.target, ex, l, err, want)...)
	if err != nil || len(l.Items) == 0 {
		return v
	}
	it := l.Items[0]
	for _, cand := range l.Items {
		if cand.Type == want {
			it = cand
			break
		}
	}
	v.Detail.Item = it
	v.Title = it.Title()

	if stream, ok := it.Get(streamField); ok {
		mime, _ := it.Get(mimeField)
		m := s.media(ctx, stream, mediaStream, mime)
		v.Detail.Stream = &m
		v.Exchanges = append(v.Exchanges, m.Exchanges...)
	} else {
		v.Findings = append(v.Findings, errf("the answer has no %s field: there is nothing to play", streamField))
	}
	if logo, ok := it.Get(logoField); ok && logo != "" {
		m := s.media(ctx, logo, mediaLogo, "")
		v.Detail.Logo = &m
		v.Exchanges = append(v.Exchanges, m.Exchanges...)
	}
	return v
}
