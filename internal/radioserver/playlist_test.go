package radioserver

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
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
