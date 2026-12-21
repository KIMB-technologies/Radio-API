package podcast

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// TestNextcloudEpisodeSize checks that the size a share reports is kept with each audio file, so the
// stream of a Nextcloud station can lay out its files.
func TestNextcloudEpisodeSize(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PROPFIND" || r.URL.Path != "/public.php/webdav/" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		io.WriteString(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">`+
			`<d:response><d:href>/public.php/webdav/Song%20one.mp3</d:href><d:propstat><d:prop>`+
			`<d:getcontenttype>audio/mpeg</d:getcontenttype><d:getcontentlength>4242</d:getcontentlength>`+
			`</d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`+
			`<d:response><d:href>/public.php/webdav/logo.png</d:href><d:propstat><d:prop>`+
			`<d:getcontenttype>image/png</d:getcontenttype></d:prop></d:propstat>`+
			`<d:propstat><d:prop><d:getcontentlength></d:getcontentlength></d:prop></d:propstat></d:response>`+
			`</d:multistatus>`)
	}))
	t.Cleanup(srv.Close)

	l := NewLoader(outbound.NewClient(true), time.Minute)
	feed, err := l.Load(context.Background(), srv.URL+"/s/abc", KindNextcloud)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Episodes) != 1 || feed.Episodes[0].Title != "Song one.mp3" || feed.Episodes[0].Size != 4242 {
		t.Fatalf("episodes = %+v, want one file of 4242 bytes", feed.Episodes)
	}
}
