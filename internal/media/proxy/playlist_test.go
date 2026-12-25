package proxy

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// playlistHost serves files by path: a type and a text in which HOST is the address of the server. It notes the
// paths in the order they were asked for. /audio.mp3 is the audio, which honors a range.
func playlistHost(t *testing.T, files map[string][2]string) (host string, asked *[]string) {
	t.Helper()
	asked = new([]string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.Path)
		if r.URL.Path == "/audio.mp3" {
			w.Header().Set("Content-Type", "audio/mpeg")
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader("0123456789"))
			return
		}
		f, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header()["Content-Type"] = nil
		if f[0] != "" {
			w.Header().Set("Content-Type", f[0])
		}
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(strings.ReplaceAll(f[1], "HOST", "http://"+r.Host)))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, asked
}

// play streams the address with the Range header rng (none when empty).
func play(rawURL, rng string) (*httptest.ResponseRecorder, error) {
	req := httptest.NewRequest(http.MethodGet, "/stream", nil)
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	rec := httptest.NewRecorder()
	return rec, Stream(rec, req, outbound.NewClient(true), rawURL)
}

func TestStreamOpensPlaylists(t *testing.T) {
	const m3u = "audio/x-mpegurl"
	for _, c := range []struct{ name, path, typ, text string }{
		{"one address", "/a.m3u", m3u, "HOST/audio.mp3"},
		{"extended", "/a.m3u", m3u, "\xef\xbb\xbf#EXTM3U\r\n#EXTINF:-1,Radio\r\n\r\nHOST/audio.mp3\r\n"},
		{"relative", "/dir/a.m3u", m3u, "../audio.mp3\n"},
		{"by type", "/live", m3u + "; charset=utf-8", "HOST/audio.mp3"},
		{"type of HLS, but none", "/live", "application/vnd.apple.mpegurl", "#EXTM3U\nHOST/audio.mp3"},
		{"by name, text", "/a.m3u", "text/plain", "HOST/audio.mp3"},
		{"by name, no type", "/a.M3U", "", "HOST/audio.mp3"},
		{"pls", "/a.pls", "audio/x-scpls", "[playlist]\nNumberOfEntries=1\nTitle1=http://not.this/\nFile1=HOST/audio.mp3\n"},
		{"first address is gone", "/a.m3u", m3u, "HOST/gone.mp3\nHOST/audio.mp3"},
		{"first address is a page", "/a.m3u", m3u, "HOST/page\nHOST/audio.mp3"},
		{"address that is not http", "/a.m3u", m3u, "file:///etc/passwd\nicy://x/y\nHOST/audio.mp3"},
		{"playlist in a playlist", "/a.m3u", m3u, "HOST/b.pls"},
	} {
		t.Run(c.name, func(t *testing.T) {
			host, asked := playlistHost(t, map[string][2]string{
				c.path:   {c.typ, c.text},
				"/page":  {"text/html", "<p>"},
				"/b.pls": {"audio/x-scpls", "[Playlist]\r\nfile1 = HOST/audio.mp3\r\n"},
			})
			rec, err := play(host+c.path, "")
			if err != nil {
				t.Fatalf("%v (asked %v)", err, *asked)
			}
			if rec.Code != http.StatusOK || rec.Body.String() != "0123456789" || rec.Header().Get("Content-Type") != "audio/mpeg" {
				t.Errorf("code %d, type %q, body %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
			}
			// the range is one of the audio
			rec, err = play(host+c.path, "bytes=4-")
			if err != nil || rec.Code != http.StatusPartialContent || rec.Body.String() != "456789" {
				t.Errorf("range: code %d, body %q, err %v", rec.Code, rec.Body.String(), err)
			}
		})
	}
}

// TestStreamPassesHLS: a playlist of HLS reaches the radio unchanged, also a long one.
func TestStreamPassesHLS(t *testing.T) {
	text := "#EXTM3U\n#EXT-X-TARGETDURATION:6\n" + strings.Repeat("#EXTINF:6,\nHOST/audio.mp3\n", 5000)
	host, asked := playlistHost(t, map[string][2]string{"/a.m3u8": {"application/vnd.apple.mpegurl", text}})
	rec, err := play(host+"/a.m3u8", "")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.ReplaceAll(text, "HOST", host); len(want) <= maxPlaylist || rec.Body.String() != want {
		t.Errorf("%d bytes, want the %d of the playlist", rec.Body.Len(), len(want))
	}
	if len(*asked) != 1 {
		t.Errorf("asked for %v, want the playlist only", *asked)
	}
}

func TestStreamPlaylistFailures(t *testing.T) {
	var many strings.Builder
	for i := range 50 {
		fmt.Fprintf(&many, "HOST/gone%d.mp3\n", i)
	}
	for name, text := range map[string]string{
		"empty":             "#EXTM3U\n",
		"names itself":      "HOST/a.m3u\nHOST/a.m3u\nHOST/a.m3u",
		"all are gone":      many.String(),
		"a page with login": "HOST/page",
	} {
		host, asked := playlistHost(t, map[string][2]string{"/a.m3u": {"audio/x-mpegurl", text}, "/page": {"text/html", "<p>"}})
		rec, err := play(host+"/a.m3u", "")
		if err == nil || rec.Body.Len() != 0 {
			t.Errorf("%s: err %v, body %q; want an error and nothing written", name, err, rec.Body.String())
		}
		if len(*asked) > maxPlaylistFetches {
			t.Errorf("%s: %d requests, want at most %d", name, len(*asked), maxPlaylistFetches)
		}
	}
}

// TestStreamPlaylistToLocalAddress: an address in a playlist follows the rules of the outbound client.
func TestStreamPlaylistToLocalAddress(t *testing.T) {
	host, asked := playlistHost(t, map[string][2]string{"/a.m3u": {"audio/x-mpegurl", "http://127.0.0.1:1/x"}})
	client := outbound.NewClient(false)
	strict := client.Transport
	client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/a.m3u" { // stands for a host outside
			return http.DefaultTransport.RoundTrip(r)
		}
		return strict.RoundTrip(r)
	})
	rec := httptest.NewRecorder()
	err := Stream(rec, httptest.NewRequest(http.MethodGet, "/stream", nil), client, host+"/a.m3u")
	if !errors.Is(err, outbound.ErrLocalAddress) || len(*asked) != 1 {
		t.Errorf("err = %v, want ErrLocalAddress", err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPlaylistURLs(t *testing.T) {
	base, _ := url.Parse("https://e.org/dir/a.m3u")
	got := playlistURLs([]byte("#x\n/b.mp3\n c.mp3 \n//f.org/d\nftp://e.org/e\nhttp://\n"), base)
	want := []string{"https://e.org/b.mp3", "https://e.org/dir/c.mp3", "https://f.org/d"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
