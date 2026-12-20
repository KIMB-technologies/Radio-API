package emulator

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// fakeJSON answers like the JSON part of the Go server, over HTTPS. The URLs it returns are built from the
// request's Host header, as the server does, so the emulator's routing to the server address is tested too.
type fakeJSON struct {
	mu       sync.Mutex
	requests []*http.Request
	faults   jsonFaults
}

// jsonFaults change the answers of the fake for the negative tests.
type jsonFaults struct {
	noIndexFeed bool // the index has no feed service
	badIndexID  bool // the index has the wrong id
	httpNav     bool // the directory URLs are http
	noStream    bool // the station info has no streams
	hls         bool // the play link is an HLS playlist
}

func (f *fakeJSON) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Clone(r.Context()))
}

// seen returns the recorded requests whose request URI (path and query) is exactly uri.
func (f *fakeJSON) seen(uri string) []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*http.Request
	for _, r := range f.requests {
		if r.URL.RequestURI() == uri {
			out = append(out, r)
		}
	}
	return out
}

// all returns every recorded request.
func (f *fakeJSON) all() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*http.Request{}, f.requests...)
}

func (f *fakeJSON) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	base := "https://" + r.Host
	navBase := base
	if f.faults.httpNav {
		navBase = "http://" + r.Host
	}
	q := r.URL.Query()
	switch {
	case r.URL.Path == "/stream/radio.mp3":
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("ID3 test audio"))
	case r.URL.Path == "/stream/playlist.m3u8":
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = w.Write([]byte("#EXTM3U"))
	case r.URL.Path == "/logo.png":
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG test"))
	case r.URL.Path == "/" && r.URL.RawQuery == "":
		f.index(w, base)
	case q.Get("sSearchtype") == "3":
		f.station(w, r, base)
	case q.Get("sSearchtype") == "5":
		f.episode(w, r, base, q.Get("Search"))
	case r.URL.Path == "/list" && q.Get("id") != "":
		writeJSON(w, map[string]any{
			"id": []any{"frontiersmart", "feed", 2000}, "title": "Test Podcast",
			"url": base + "/list?tid=3&id=2000",
			"content": map[string]any{"entries": []any{
				entry([]any{"frontiersmart", "episode", "?sSearchtype=5&Search=2000X1"}, "Episode One", base+"/?sSearchtype=5&Search=2000X1"),
			}},
		})
	case r.URL.Path == "/list" && q.Get("tid") == "1":
		writeJSON(w, map[string]any{
			"id": []any{"frontiersmart", "directory", "list"}, "title": "Stations", "url": base + "/list?tid=1",
			"content": map[string]any{"entries": []any{
				entry([]any{"frontiersmart", "radio", "?sSearchtype=3&Search=1000"}, "Test FM", base+"/?sSearchtype=3&Search=1000"),
			}},
		})
	case r.URL.Path == "/list" && q.Get("tid") == "3":
		writeJSON(w, map[string]any{
			"id": []any{"frontiersmart", "directory", "list"}, "title": "Podcasts", "url": base + "/list?tid=3",
			"content": map[string]any{"entries": []any{
				entry([]any{"frontiersmart", "directory", "2000"}, "Test Podcast", navBase+"/list?tid=3&id=2000"),
			}},
		})
	default:
		// the start page, as the radio gets it from the index (the Radio service) and by its own URL
		writeJSON(w, map[string]any{
			"id": []any{"frontiersmart", "directory", "list"}, "title": "Liste", "url": base + "/index?go=initial",
			"content": map[string]any{"entries": []any{
				entry([]any{"frontiersmart", "directory", "radio"}, "Radiosender", navBase+"/list?tid=1"),
				entry([]any{"frontiersmart", "directory", "podcast"}, "Podcast", navBase+"/list?tid=3"),
			}},
		})
	}
}

// index is the airable index: the two services the radio needs, as the Go server answers GET /.
func (f *fakeJSON) index(w http.ResponseWriter, base string) {
	id := []any{"airable", "directory", "index"}
	if f.faults.badIndexID {
		id = []any{"airable", "index"}
	}
	services := []any{
		entry([]any{"frontiersmart", "service", "radio"}, "Radio", base+"/index"),
	}
	if !f.faults.noIndexFeed {
		services = append([]any{entry([]any{"frontiersmart", "service", "feed"}, "Podcast", base+"/index")}, services...)
	}
	writeJSON(w, map[string]any{"id": id, "title": "Index", "url": base + "/", "content": map[string]any{"entries": services}})
}

// station is a station: its info without a play parameter, or the redirect to the audio with &play.
func (f *fakeJSON) station(w http.ResponseWriter, r *http.Request, base string) {
	const logo = "/logo.png"
	if r.URL.Query().Has("play") {
		stream := "/stream/radio.mp3"
		if f.faults.hls {
			stream = "/stream/playlist.m3u8"
		}
		writeJSON(w, redirect(base+stream, "Test FM"))
		return
	}
	var streams []any
	if !f.faults.noStream {
		streams = []any{map[string]any{"url": base + "/?sSearchtype=3&Search=1000&play", "codec": codec(), "reliability": 1}}
	}
	writeJSON(w, map[string]any{
		"id": []any{"frontiersmart", "radio", 1000}, "title": "Test FM", "url": base + "/?sSearchtype=3&Search=1000",
		"description": "a test station",
		"images":      []any{map[string]any{"url": base + logo, "size": []any{150, 150}, "type": "cover"}},
		"streams":     streams,
	})
}

// episode is an episode: its info, with a stream to play.
func (f *fakeJSON) episode(w http.ResponseWriter, r *http.Request, base, search string) {
	if r.URL.Query().Has("play") {
		writeJSON(w, redirect(base+"/stream/radio.mp3", "Episode One"))
		return
	}
	writeJSON(w, map[string]any{
		"id": []any{"frontiersmart", "episode", "?sSearchtype=5&Search=" + search}, "title": "Episode One",
		"url": base + "/?sSearchtype=5&Search=" + search, "description": "",
		"images":  []any{map[string]any{"url": base + "/logo.png", "size": []any{150, 150}, "type": "cover"}},
		"streams": []any{map[string]any{"url": base + "/?sSearchtype=5&Search=" + search + "&play", "codec": codec(), "reliability": 1}},
	})
}

func entry(id []any, title, url string) map[string]any {
	return map[string]any{"id": id, "title": title, "url": url}
}

func codec() map[string]any {
	return map[string]any{"name": "MP3", "bitrate": 64}
}

func redirect(url, title string) map[string]any {
	return map[string]any{"id": []any{"frontiersmart", "redirect", 1000}, "title": "Play Stream", "url": url, "codec": codec(),
		"content": map[string]any{"title": title}}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(b)
}

// newFakeJSON starts the fake JSON radio over HTTPS and returns it with the server.
func newFakeJSON(t *testing.T, f jsonFaults) (*fakeJSON, *httptest.Server) {
	t.Helper()
	fr := &fakeJSON{faults: f}
	srv := httptest.NewTLSServer(fr)
	t.Cleanup(srv.Close)
	return fr, srv
}
