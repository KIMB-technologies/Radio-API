package api

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
)

// mp3Data returns n bytes of an MP3 file: a frame header, then audio bytes that are not sync words.
func mp3Data(n int, fill byte) []byte {
	b := bytes.Repeat([]byte{fill}, n)
	copy(b, []byte{0xff, 0xfb, 0x90, 0x00})
	return b
}

// shareHost serves a Nextcloud share: its WebDAV listing and its files, with range requests. The files
// are two MP3 files, an AAC file and an Ogg file, which is left out of the stream.
func shareHost(t *testing.T) *httptest.Server {
	t.Helper()
	files := map[string][]byte{
		"a.mp3": mp3Data(3000, 'a'),
		"b.mp3": mp3Data(2000, 'b'),
		"c.aac": bytes.Repeat([]byte{'c'}, 1000),
		"x.ogg": bytes.Repeat([]byte{'x'}, 500),
	}
	types := map[string]string{".mp3": "audio/mpeg", ".aac": "audio/aac", ".ogg": "audio/ogg"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "PROPFIND" && r.URL.Path == "/public.php/webdav/":
			var b strings.Builder
			b.WriteString(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">`)
			for name, data := range files {
				fmt.Fprintf(&b, `<d:response><d:href>/public.php/webdav/%s</d:href><d:propstat><d:prop>`+
					`<d:getcontenttype>%s</d:getcontenttype><d:getcontentlength>%d</d:getcontentlength>`+
					`</d:prop></d:propstat></d:response>`, name, types[path.Ext(name)], len(data))
			}
			b.WriteString(`</d:multistatus>`)
			w.WriteHeader(http.StatusMultiStatus)
			io.WriteString(w, b.String())
		case strings.HasPrefix(r.URL.Path, "/public.php/dav/files/"):
			name := path.Base(r.URL.Path)
			data, ok := files[name]
			if !ok {
				http.NotFound(w, r)
				return
			}
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// radioGet sends a GET (or HEAD) to a utility path of the radio, with its radio_token and a Range header
// when rng is set. The client follows redirects and keeps the Range header, as a radio's client does.
func radioGet(t *testing.T, client *http.Client, method, url, rng string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// TestNextcloudRadioFlow plays a Nextcloud station the way a radio does: the first request, a
// reconnect with a Range, a range past the end, a restart after a redirect, and a HEAD.
func TestNextcloudRadioFlow(t *testing.T) {
	f := newStreamFixture(t)
	share := shareHost(t)
	ctx := context.Background()
	newStation := func(name string) store.Item {
		t.Helper()
		it, err := f.st.CreateItem(ctx, f.radio.ID, store.ItemInput{
			Kind: store.KindStation, Type: service.NextcloudType, Name: name, URL: share.URL + "/s/abc",
		})
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	station := newStation("Cloud")
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	url := func(id int) string {
		return fmt.Sprintf("%s/api/radios/%d/utils/nextcloud/%d?radio_token=%s", srv.URL, f.radio.ID, id, f.radio.RadioToken)
	}
	client := &http.Client{}

	// the first request: the stream from byte 0 with its exact length
	resp := radioGet(t, client, http.MethodGet, url(station.ID), "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first request: status %d, want 200", resp.StatusCode)
	}
	total := resp.ContentLength
	if total <= 0 || total > 1<<31-2 || resp.Header.Get("Content-Type") != "audio/mpeg" || resp.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("first request: length %d, type %q, ranges %q", total, resp.Header.Get("Content-Type"), resp.Header.Get("Accept-Ranges"))
	}
	first := make([]byte, 1200)
	if _, err := io.ReadFull(resp.Body, first); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// a reconnect at byte 1000 continues the same stream
	resp = radioGet(t, client, http.MethodGet, url(station.ID), "bytes=1000-")
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("reconnect: status %d, want 206", resp.StatusCode)
	}
	wantRange := fmt.Sprintf("bytes 1000-%d/%d", total-1, total)
	if got := resp.Header.Get("Content-Range"); got != wantRange {
		t.Fatalf("reconnect: Content-Range %q, want %q", got, wantRange)
	}
	if got := resp.ContentLength; got != total-1000 {
		t.Fatalf("reconnect: Content-Length %d, want %d", got, total-1000)
	}
	part := make([]byte, 200)
	if _, err := io.ReadFull(resp.Body, part); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !bytes.Equal(part, first[1000:1200]) {
		t.Fatal("reconnect does not continue the stream at byte 1000")
	}

	// a range past the end
	resp = radioGet(t, client, http.MethodGet, url(station.ID), fmt.Sprintf("bytes=%d-", total))
	if resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("past the end: status %d, want 416", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Range"); got != fmt.Sprintf("bytes */%d", total) {
		t.Errorf("past the end: Content-Range %q", got)
	}
	resp.Body.Close()

	// a second station with no stream yet: a reconnect at byte 500 is redirected to start the stream,
	// and the Range header that the redirect keeps does not loop
	second := newStation("Cloud again")
	resp = radioGet(t, client, http.MethodGet, url(second.ID), "bytes=500-")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("restart: status %d, want 200 after the redirect", resp.StatusCode)
	}
	if resp.Request.URL.Query().Get("restart") == "" {
		t.Fatalf("restart: the final URL has no restart marker: %s", resp.Request.URL)
	}
	if resp.ContentLength != total {
		t.Errorf("restart: length %d, want the whole stream %d", resp.ContentLength, total)
	}
	head := make([]byte, 1)
	if _, err := io.ReadFull(resp.Body, head); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// HEAD: the headers of the stream, no body
	resp = radioGet(t, client, http.MethodHead, url(station.ID), "")
	if resp.StatusCode != http.StatusOK || resp.ContentLength != total {
		t.Errorf("HEAD: status %d, length %d; want 200 and %d", resp.StatusCode, resp.ContentLength, total)
	}
	if body, _ := io.ReadAll(resp.Body); len(body) != 0 {
		t.Errorf("HEAD: %d bytes of body", len(body))
	}
}

// TestNextcloudRouteOnlyForNextcloudStations checks the answers for other items, and that the stream route
// sends a Nextcloud station to its own route.
func TestNextcloudRouteOnlyForNextcloudStations(t *testing.T) {
	f := newStreamFixture(t)
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(route string) *http.Response {
		return radioGet(t, client, http.MethodGet, fmt.Sprintf("%s/api/radios/%d/utils/%s?radio_token=%s", srv.URL, f.radio.ID, route, f.radio.RadioToken), "")
	}

	if resp := get("nextcloud/" + fmt.Sprint(f.proxy.ID)); resp.StatusCode != http.StatusNotFound {
		t.Errorf("proxied station on the Nextcloud route: status %d, want 404", resp.StatusCode)
	}
	if resp := get(fmt.Sprintf("nextcloud/%dX1", f.show.ID)); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("episode on the Nextcloud route: status %d, want 400", resp.StatusCode)
	}

	resp := get(fmt.Sprintf("stream/%d", f.nc.ID))
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("Nextcloud station on the stream route: status %d, want 302", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if !strings.Contains(loc, fmt.Sprintf("/utils/nextcloud/%d?", f.nc.ID)) || !strings.Contains(loc, "radio_token="+f.radio.RadioToken) {
		t.Errorf("Location %q, want the Nextcloud route with the radio token", loc)
	}
}
