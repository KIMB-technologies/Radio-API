package podcast

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

const rssSample = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
<channel>
  <title> My Show </title>
  <image><url>https://example.com/logo.png</url></image>
  <item>
    <title>Episode A</title>
    <description>First</description>
    <enclosure url="https://example.com/a.mp3" type="audio/mpeg"/>
  </item>
  <item>
    <title>No audio</title>
  </item>
  <item>
    <description>Untitled</description>
    <enclosure url="https://example.com/c.pdf" type="application/pdf"/>
    <enclosure url="https://example.com/c.mp3" type="audio/mpeg"/>
  </item>
</channel>
</rss>`

const atomSample = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Atom Show</title>
  <entry>
    <title>Ep 1</title>
    <summary>Sum</summary>
    <link rel="alternate" href="https://example.com/page"/>
    <link rel="enclosure" href="https://example.com/1.mp3" type="audio/mpeg"/>
  </entry>
</feed>`

func TestParseRSS(t *testing.T) {
	feed, err := parseFeed([]byte(rssSample))
	if err != nil {
		t.Fatalf("parseFeed: %v", err)
	}
	if feed.Title != "My Show" || feed.Logo != "https://example.com/logo.png" {
		t.Fatalf("feed head = %+v", feed)
	}
	if len(feed.Episodes) != 2 {
		t.Fatalf("episodes = %+v", feed.Episodes)
	}
	if e := feed.Episodes[0]; e.Title != "Episode A" || e.Description != "First" || e.URL != "https://example.com/a.mp3" {
		t.Errorf("episode 1 = %+v", e)
	}
	if e := feed.Episodes[1]; e.Title != "Unnamed" || e.URL != "https://example.com/c.mp3" {
		t.Errorf("episode 2 = %+v", e)
	}
}

func TestParseAtom(t *testing.T) {
	feed, err := parseFeed([]byte(atomSample))
	if err != nil {
		t.Fatalf("parseFeed: %v", err)
	}
	if feed.Title != "Atom Show" || len(feed.Episodes) != 1 || feed.Episodes[0].URL != "https://example.com/1.mp3" {
		t.Fatalf("feed = %+v", feed)
	}
}

func TestParseRejectsUnknownAndBrokenDocuments(t *testing.T) {
	for _, doc := range []string{"<html><body/></html>", "not xml at all", ""} {
		if _, err := parseFeed([]byte(doc)); err == nil {
			t.Errorf("%q: no error", doc)
		}
	}
}

func TestNextcloudShareLinks(t *testing.T) {
	ok := []string{"https://cloud.example/s/Abc123", "https://cloud.example/index.php/s/Abc123", "https://cloud.example/nc/s/Abc123/"}
	for _, u := range ok {
		if ncShare.FindStringSubmatch(u) == nil {
			t.Errorf("%s: not matched", u)
		}
	}
	bad := []string{"ftp://cloud.example/s/Abc", "https://cloud.example/files/Abc", "https://cloud.example/s/Abc/extra"}
	for _, u := range bad {
		if ncShare.FindStringSubmatch(u) != nil {
			t.Errorf("%s: matched", u)
		}
	}
}

func TestLoadNextcloudAndCache(t *testing.T) {
	const listing = `<?xml version="1.0"?>
<d:multistatus xmlns:d="DAV:">
 <d:response><d:href>/public.php/webdav/</d:href><d:propstat><d:prop><d:getcontenttype></d:getcontenttype></d:prop></d:propstat></d:response>
 <d:response><d:href>/public.php/webdav/Episode%2010.mp3</d:href><d:propstat><d:prop><d:getcontenttype>audio/mpeg</d:getcontenttype></d:prop></d:propstat></d:response>
 <d:response><d:href>/public.php/webdav/Episode%202.mp3</d:href><d:propstat><d:prop><d:getcontenttype>audio/mpeg</d:getcontenttype></d:prop></d:propstat></d:response>
 <d:response><d:href>/public.php/webdav/logo.png</d:href><d:propstat><d:prop><d:getcontenttype>image/png</d:getcontenttype></d:prop></d:propstat></d:response>
 <d:response><d:href>/public.php/webdav/notes.txt</d:href><d:propstat><d:prop><d:getcontenttype>text/plain</d:getcontenttype></d:prop></d:propstat></d:response>
</d:multistatus>`

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != "PROPFIND" || r.URL.Path != "/public.php/webdav/" {
			http.NotFound(w, r)
			return
		}
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("Tok3n:"))
		if r.Header.Get("Authorization") != want {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		// without it, WebDAV asks for the files in all subfolders too
		if got := r.Header.Get("Depth"); got != "1" {
			t.Errorf("Depth = %q, want 1", got)
		}
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(listing))
	}))
	defer srv.Close()

	loader := NewLoader(outbound.NewClient(true), time.Minute)
	link := srv.URL + "/s/Tok3n"
	feed, err := loader.Load(context.Background(), link, KindNextcloud)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(feed.Episodes) != 2 || feed.Episodes[0].Title != "Episode 2.mp3" || feed.Episodes[1].Title != "Episode 10.mp3" {
		t.Fatalf("episodes = %+v", feed.Episodes)
	}
	if !strings.HasSuffix(feed.Episodes[0].URL, "/public.php/dav/files/Tok3n/Episode%202.mp3") {
		t.Errorf("stream url = %s", feed.Episodes[0].URL)
	}
	if !strings.HasSuffix(feed.Logo, "/public.php/dav/files/Tok3n/logo.png") {
		t.Errorf("logo = %s", feed.Logo)
	}

	if _, err := loader.Load(context.Background(), link, KindNextcloud); err != nil {
		t.Fatalf("second Load: %v", err)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("source requested %d times, want 1 (cache)", n)
	}
}

func TestLoadRejectsUnknownKind(t *testing.T) {
	loader := NewLoader(outbound.NewClient(true), time.Minute)
	if _, err := loader.Load(context.Background(), "https://example.com/feed", "video"); err == nil {
		t.Fatal("unknown kind accepted")
	}
}

func TestConcurrentLoadsShareOneRequest(t *testing.T) {
	var hits atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-release
		w.Write([]byte(rssSample))
	}))
	defer srv.Close()

	l := NewLoader(outbound.NewClient(true), time.Minute)
	const callers = 10
	errs := make(chan error, callers)
	for range callers {
		go func() {
			_, err := l.Load(context.Background(), srv.URL, KindFeed)
			errs <- err
		}()
	}
	// wait until the first request reached the server, give the others time to queue, then answer it
	for hits.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	for range callers {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("feed requested %d times, want 1", n)
	}
}

func TestLoadWaiterGivesUpWithItsContext(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Write([]byte(rssSample))
	}))
	defer srv.Close()
	defer close(release)

	l := NewLoader(outbound.NewClient(true), time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := l.Load(ctx, srv.URL, KindFeed); err != context.DeadlineExceeded {
		t.Errorf("err = %v, want context.DeadlineExceeded", err)
	}
}

// The limit of the cache is in bytes, so the size of a feed follows its texts.
func TestFeedSize(t *testing.T) {
	small := Feed{Title: "T", Episodes: make([]Episode, 1)}
	large := small
	large.Episodes = []Episode{{Title: "E", Description: strings.Repeat("d", 5000), URL: "http://x"}}
	if d := feedSize("k", large) - feedSize("k", small); d < 5000 {
		t.Errorf("a description of 5000 bytes adds %d to the size", d)
	}
}

func TestFeedCharsets(t *testing.T) {
	for charset, title := range map[string]string{
		"UTF-8":        "M\u00fcnchen",
		"ISO-8859-1":   "M\xfcnchen",
		"windows-1252": "M\xfcnchen",
		"iso-8859-15":  "M\xfcnchen",
	} {
		feed, err := parseFeed([]byte(`<?xml version="1.0" encoding="` + charset + `"?><rss><channel><title>` + title + `</title>` +
			`<item><title>` + title + `</title><enclosure url="http://x/a.mp3" type="audio/mpeg"/></item></channel></rss>`))
		if err != nil || feed.Title != "München" || len(feed.Episodes) != 1 || feed.Episodes[0].Title != "München" {
			t.Errorf("%s: %+v, %v", charset, feed, err)
		}
	}
	if _, err := parseFeed([]byte(`<?xml version="1.0" encoding="no-such-charset"?><rss/>`)); err == nil {
		t.Error("an unknown charset is accepted")
	}
}
