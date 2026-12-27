package radioserver

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kimb-technologies.eu/radio-api/internal/store"
)

// TestEmulatorPlaysPlaylists: both radios play a proxied station whose address is an M3U playlist as audio. The
// emulator reports a playlist as an error for the JSON radio.
func TestEmulatorPlaysPlaylists(t *testing.T) {
	host := emulatorHost(t)
	lists := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		io.WriteString(w, host.URL+"/station.mp3\n")
	}))
	defer lists.Close()
	h, st := newEmulatorHandler(t, host)
	urls := parallelServers(t, h)
	for n, kind := range []string{"xml", "json"} {
		p := newParallelRadio(n+1, kind, "playlist", ownStationScript(kind, "Playlist FM"))
		if _, err := st.CreateItem(context.Background(), p.register(t, st).ID, store.ItemInput{Kind: store.KindStation,
			Name: "Playlist FM", Type: "radio", URL: lists.URL + "/radio.m3u", Proxy: true}); err != nil {
			t.Fatal(err)
		}
		p.run(t, emulatorSessionAs(t, urls[kind], p.id))
	}
}

// TestEmulatorPlaysHLS: both radios play a proxied HLS station as audio.
func TestEmulatorPlaysHLS(t *testing.T) {
	frame := make([]byte, 100) // of AAC (ADTS)
	copy(frame, []byte{0xff, 0xf1, 0x5c, 0x40, 0x0c, 0x9f, 0xfc})
	hls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.aac" {
			w.Write(bytes.Repeat(frame, 10))
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\na.aac\n")
	}))
	defer hls.Close()
	h, st := newEmulatorHandler(t, emulatorHost(t))
	urls := parallelServers(t, h)
	for n, kind := range []string{"xml", "json"} {
		p := newParallelRadio(n+1, kind, "hls", strings.ReplaceAll(ownStationScript(kind, "HLS FM"), "audio/mpeg", "audio/aac"))
		if _, err := st.CreateItem(context.Background(), p.register(t, st).ID, store.ItemInput{Kind: store.KindStation,
			Name: "HLS FM", Type: "radio", URL: hls.URL + "/radio.m3u8", Proxy: true}); err != nil {
			t.Fatal(err)
		}
		p.run(t, emulatorSessionAs(t, urls[kind], p.id))
	}
}
