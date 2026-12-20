package emulator

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeRadio answers like the XML part of the Go server: the URLs it returns are built from the request's
// Host header, and every answer has a Content-Length unless faults say otherwise.
type fakeRadio struct {
	mu       sync.Mutex
	requests []*http.Request
	faults   faults
}

// faults change the answers of the fake for the negative tests.
type faults struct {
	noLength    bool // answers are chunked, so there is no Content-Length
	httpsURL    bool // the directory URL is https
	appRedirect bool // the start page redirects to the web interface, as for an unknown radio
}

func (f *fakeRadio) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Clone(r.Context()))
}

// seen returns the recorded requests whose path and query start with prefix.
func (f *fakeRadio) seen(prefix string) []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*http.Request
	for _, r := range f.requests {
		if strings.Contains(r.URL.RequestURI(), prefix) {
			out = append(out, r)
		}
	}
	return out
}

func (f *fakeRadio) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	base := "http://" + r.Host
	if f.faults.httpsURL {
		base = "https://" + r.Host
	}
	path := r.URL.Path
	q := r.URL.Query()

	switch {
	case strings.HasSuffix(path, "/loginXML.asp") && q.Has("token"):
		send(w, "<EncryptedToken>3a3f5ac48a1dab4e</EncryptedToken>", f.faults.noLength)
	case path == "/podcast":
		// a podcast: its episodes, with Previous to the podcast directory
		send(w, listing(`<Item><ItemType>Previous</ItemType><UrlPrevious>`+base+`/list?tid=2</UrlPrevious></Item>`+
			`<Item><ItemType>ShowEpisode</ItemType><ShowEpisodeID>5X1</ShowEpisodeID><ShowName>Show</ShowName>`+
			`<Logo>`+base+`/logo.png</Logo><ShowEpisodeName>Episode 1</ShowEpisodeName>`+
			`<ShowEpisodeURL>`+base+`/stream/5X1</ShowEpisodeURL><BookmarkShow></BookmarkShow>`+
			`<ShowDesc>first</ShowDesc><ShowFormat>Podcast</ShowFormat><Lang>KIMBisch</Lang>`+
			`<Country>KIMB</Country><ShowMime>MP3</ShowMime></Item>`), f.faults.noLength)
	case strings.HasSuffix(path, "/loginXML.asp"):
		if f.faults.appRedirect {
			http.Redirect(w, r, "/app/", http.StatusSeeOther)
			return
		}
		send(w, listing(`<Item><ItemType>Dir</ItemType><Title>Radio</Title><UrlDir>`+base+`/list?tid=1</UrlDir></Item>`+
			`<Item><ItemType>Dir</ItemType><Title>Podcasts</Title><UrlDir>`+base+`/list?tid=2</UrlDir></Item>`), f.faults.noLength)
	case path == "/list" && q.Get("tid") == "2":
		send(w, listing(`<Item><ItemType>Previous</ItemType><UrlPrevious>`+base+`/?go=initial</UrlPrevious></Item>`+
			`<Item><ItemType>ShowOnDemand</ItemType><ShowOnDemandID>P5</ShowOnDemandID><ShowOnDemandName>Show</ShowOnDemandName>`+
			`<ShowOnDemandURL>`+base+`/podcast?id=5</ShowOnDemandURL><ShowOnDemandURLBackUp>`+base+`/podcast?id=5</ShowOnDemandURLBackUp>`+
			`<BookmarkShow></BookmarkShow></Item>`), f.faults.noLength)
	case path == "/list":
		send(w, listing(
			`<Item><ItemType>Previous</ItemType><UrlPrevious>`+base+`/?go=initial</UrlPrevious></Item>`+
				`<Item><ItemType>Station</ItemType><StationId>1000</StationId><StationName>Test FM</StationName></Item>`+
				`<Item><ItemType>Station</ItemType><StationId>1001</StationId><StationName>No head</StationName></Item>`+
				`<Item><ItemType>Station</ItemType><StationId>1002</StationId><StationName>Broken</StationName></Item>`), f.faults.noLength)
	case path == "/" || (strings.HasSuffix(path, "/loginXML.asp") && q.Has("gofile")):
		send(w, listing(`<Item><ItemType>Dir</ItemType><Title>Radio</Title><UrlDir>`+base+`/list?tid=1</UrlDir></Item>`+
			`<Item><ItemType>Dir</ItemType><Title>Podcasts</Title><UrlDir>`+base+`/list?tid=2</UrlDir></Item>`), f.faults.noLength)
	case strings.HasSuffix(path, "/Search.asp") && q.Get("sSearchtype") == "5":
		id := q.Get("Search")
		send(w, listing(`<Item><ItemType>ShowEpisode</ItemType><ShowEpisodeID>`+id+`</ShowEpisodeID>`+
			`<ShowName>Show</ShowName><Logo>`+base+`/logo.png</Logo><ShowEpisodeName>Episode 1</ShowEpisodeName>`+
			`<ShowEpisodeURL>`+base+`/stream/`+id+`</ShowEpisodeURL><BookmarkShow></BookmarkShow>`+
			`<ShowDesc>first</ShowDesc><ShowFormat>Podcast</ShowFormat><Lang>KIMBisch</Lang>`+
			`<Country>KIMB</Country><ShowMime>MP3</ShowMime></Item>`), f.faults.noLength)
	case strings.HasSuffix(path, "/Search.asp") && q.Get("sSearchtype") == "3":
		id := q.Get("Search")
		stream := base + "/stream/" + id
		switch id {
		case "1001":
			stream = base + "/nohead/" + id
		case "1002":
			stream = base + "/broken/" + id
		}
		send(w, listing(`<Item><ItemType>Station</ItemType>`+
			`<StationId>`+id+`</StationId><StationName>Test FM</StationName>`+
			`<StationUrl>`+stream+`</StationUrl><StationDesc>test</StationDesc>`+
			`<Logo>`+base+`/logo.png</Logo><StationFormat>Radio</StationFormat>`+
			`<StationLocation>Earth</StationLocation><StationBandWidth>32</StationBandWidth>`+
			`<StationMime>MP3</StationMime><Relia>5</Relia></Item>`), f.faults.noLength)
	case strings.HasPrefix(path, "/broken/"):
		http.Error(w, "stream could not be loaded", http.StatusBadGateway)
	case strings.HasPrefix(path, "/stream/"):
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusOK)
	case strings.HasPrefix(path, "/nohead/"):
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusOK)
	case path == "/logo.png":
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

// listing wraps items into a ListOfItems answer.
func listing(items string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><ListOfItems><ItemCount>%d</ItemCount>%s</ListOfItems>`,
		strings.Count(items, "<Item>")-strings.Count(items, "<ItemType>Previous"), items)
}

// send writes an XML answer with a Content-Length, or chunked (no length) when noLength is set.
func send(w http.ResponseWriter, body string, noLength bool) {
	w.Header().Set("Content-Type", "text/plain;charset=UTF-8")
	if noLength {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, body)
		w.(http.Flusher).Flush()
		return
	}
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	fmt.Fprint(w, body)
}

// newFakeServer starts the fake radio and returns it with its server.
func newFakeServer(t *testing.T, f faults) (*fakeRadio, *httptest.Server) {
	t.Helper()
	fr := &fakeRadio{faults: f}
	srv := httptest.NewServer(fr)
	t.Cleanup(srv.Close)
	return fr, srv
}
