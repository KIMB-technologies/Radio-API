package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/media/podcast"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// ncShare serves a Nextcloud share of two MP3 files of 2000 and 3000 bytes.
func ncShare(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "PROPFIND" && r.URL.Path == "/public.php/webdav/":
			w.WriteHeader(http.StatusMultiStatus)
			io.WriteString(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">`+
				`<d:response><d:href>/public.php/webdav/one.mp3</d:href><d:propstat><d:prop>`+
				`<d:getcontenttype>audio/mpeg</d:getcontenttype><d:getcontentlength>2000</d:getcontentlength>`+
				`</d:prop></d:propstat></d:response>`+
				`<d:response><d:href>/public.php/webdav/two.mp3</d:href><d:propstat><d:prop>`+
				`<d:getcontenttype>audio/mpeg</d:getcontenttype><d:getcontentlength>3000</d:getcontentlength>`+
				`</d:prop></d:propstat></d:response></d:multistatus>`)
		case r.URL.Path == "/public.php/dav/files/abc/one.mp3":
			http.ServeContent(w, r, "one.mp3", time.Time{}, bytes.NewReader(mp3Like(2000)))
		case r.URL.Path == "/public.php/dav/files/abc/two.mp3":
			http.ServeContent(w, r, "two.mp3", time.Time{}, bytes.NewReader(mp3Like(3000)))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// mp3Like returns n bytes that start with an MP3 frame header.
func mp3Like(n int) []byte {
	b := bytes.Repeat([]byte{0xaa}, n)
	copy(b, []byte{0xff, 0xfb, 0x90, 0x00})
	return b
}

// testClock is a clock that the test sets.
type testClock struct{ now time.Time }

func (c *testClock) Now() time.Time { return c.now }

// ncFixture is a service on the fixture store with a clock that the test moves, a Nextcloud station of
// a radio, and the share it lists.
type ncFixture struct {
	*fixture
	clock *testClock
	rd    store.Radio
	id    int
}

func newNCFixture(t *testing.T) *ncFixture {
	t.Helper()
	f := newFixture(t)
	share := ncShare(t)
	clock := &testClock{now: time.Unix(1_700_000_000, 0)}
	client := outbound.NewClient(true)
	f.svc = New(Options{
		Store:       f.st,
		Client:      client,
		Podcasts:    podcast.NewLoader(client, time.Minute),
		Browser:     browser.New(client),
		Tracker:     NewTracker(f.st, clock.Now),
		CacheExpire: time.Minute,
		Now:         clock.Now,
	})
	rd := f.claimed(f.owner, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	it, err := f.svc.CreateItem(f.ctx, rd, store.ItemInput{
		Kind: store.KindStation, Type: NextcloudType, Name: "Cloud", URL: share.URL + "/s/abc",
	})
	if err != nil {
		t.Fatal(err)
	}
	return &ncFixture{fixture: f, clock: clock, rd: rd, id: it.ID}
}

// first asks for the first bytes of the station.
func (f *ncFixture) first() (NextcloudPlan, error) {
	return f.svc.NextcloudStream(f.ctx, f.rd, f.id, NextcloudRequest{From: 0, Last: -1}, "")
}

func TestNextcloudFirstBytesKeepAndReshuffle(t *testing.T) {
	f := newNCFixture(t)
	p1, err := f.first()
	if err != nil || p1.Session == nil || p1.From != 0 || p1.To != p1.Session.Total() || p1.Restart != "" {
		t.Fatalf("first request: %+v, %v", p1, err)
	}
	if p1.Session.Total() <= 0 || p1.Session.Total() > 1<<31-2 {
		t.Fatalf("total = %d", p1.Session.Total())
	}

	// younger than 3 hours: the same order again
	f.clock.now = f.clock.now.Add(2 * time.Hour)
	p2, err := f.first()
	if err != nil || p2.Session.ID != p1.Session.ID {
		t.Fatalf("after 2 hours: session %v, %v; want the same session", p2.Session, err)
	}

	// 3 hours after the session was made (not after the last request): shuffled again
	f.clock.now = f.clock.now.Add(time.Hour)
	p3, err := f.first()
	if err != nil || p3.Session.ID == p1.Session.ID {
		t.Fatalf("after 3 hours: same session, %v; want a new one", err)
	}
}

func TestNextcloudLifetimeFromCreation(t *testing.T) {
	f := newNCFixture(t)
	p1, _ := f.first()
	// a later request for bytes continues the session as long as it lives
	f.clock.now = f.clock.now.Add(5*time.Hour + 59*time.Minute)
	p2, err := f.svc.NextcloudStream(f.ctx, f.rd, f.id, NextcloudRequest{From: 1000, Last: -1}, "")
	if err != nil || p2.Session.ID != p1.Session.ID || p2.From != 1000 {
		t.Fatalf("at 5h59: %+v, %v; want the session from byte 1000", p2, err)
	}
	// at 6 hours it is gone: a reconnect in the middle of the stream asks the radio to start again
	f.clock.now = f.clock.now.Add(time.Minute)
	p3, err := f.svc.NextcloudStream(f.ctx, f.rd, f.id, NextcloudRequest{From: 1000, Last: -1}, "")
	if err != nil || p3.Restart == "" || p3.Session.ID == p1.Session.ID {
		t.Fatalf("at 6h: %+v, %v; want a restart on a new session", p3, err)
	}
}

func TestNextcloudRestartMarker(t *testing.T) {
	f := newNCFixture(t)
	p1, err := f.svc.NextcloudStream(f.ctx, f.rd, f.id, NextcloudRequest{From: 700, Last: -1}, "")
	if err != nil || p1.Restart == "" {
		t.Fatalf("mid-stream without session: %+v, %v; want a restart", p1, err)
	}
	// with the marker the session starts at byte 0, whatever the range says
	p2, err := f.svc.NextcloudStream(f.ctx, f.rd, f.id, NextcloudRequest{From: 700, Last: -1}, p1.Restart)
	if err != nil || p2.Restart != "" || p2.From != 0 || p2.Session.ID != p1.Session.ID {
		t.Fatalf("with the marker: %+v, %v; want byte 0 of the session the marker names", p2, err)
	}
	// an unknown marker starts a new session at byte 0 and does not redirect again
	p3, err := f.svc.NextcloudStream(f.ctx, f.rd, f.id, NextcloudRequest{From: 700, Last: -1}, "no-such-session")
	if err != nil || p3.Restart != "" || p3.From != 0 {
		t.Fatalf("unknown marker: %+v, %v; want a new session at byte 0", p3, err)
	}
}

func TestNextcloudRangeEndAndPastEnd(t *testing.T) {
	f := newNCFixture(t)
	p1, _ := f.first()
	total := p1.Session.Total()

	p, err := f.svc.NextcloudStream(f.ctx, f.rd, f.id, NextcloudRequest{From: 10, Last: 19}, "")
	if err != nil || p.From != 10 || p.To != 20 {
		t.Errorf("bytes 10-19: %+v, %v; want [10, 20)", p, err)
	}
	p, err = f.svc.NextcloudStream(f.ctx, f.rd, f.id, NextcloudRequest{From: total - 1, Last: -1}, "")
	if err != nil || p.To != total {
		t.Errorf("last byte: %+v, %v", p, err)
	}
	p, err = f.svc.NextcloudStream(f.ctx, f.rd, f.id, NextcloudRequest{From: total, Last: -1}, "")
	if !errors.Is(err, ErrRange) || p.Session == nil {
		t.Errorf("past the end: %+v, %v; want ErrRange with the session", p, err)
	}
}

func TestNextcloudStationChecks(t *testing.T) {
	f := newNCFixture(t)
	radio, err := f.svc.CreateItem(f.ctx, f.rd, store.ItemInput{
		Kind: store.KindStation, Type: "radio", Name: "Radio", URL: "http://stream.test/r.mp3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.NextcloudStream(f.ctx, f.rd, radio.ID, NextcloudRequest{Last: -1}, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("a normal station: err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.StreamOf(f.ctx, f.rd, StreamID{Kind: StreamStation, ID: f.id}); !errors.Is(err, ErrOtherRoute) {
		t.Errorf("stream route of a Nextcloud station: err = %v, want ErrOtherRoute", err)
	}
}

func TestNextcloudBodyIsTheStream(t *testing.T) {
	f := newNCFixture(t)
	p, err := f.first()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	// the stream is much longer than the files, so only the start is read
	p.To = 6000
	body := f.svc.NextcloudBody(ctx, p)
	defer body.Close()
	got, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 6000 {
		t.Fatalf("read %d bytes, want 6000", len(got))
	}
	// the stream starts with the first file of the order, which starts with its frame header
	if got[0] != 0xff {
		t.Errorf("first byte %#x, want the frame header of the first file", got[0])
	}
}

// A station with a new link plays the new share at once, not the session of the old one.
func TestNextcloudNewLinkStartsANewSession(t *testing.T) {
	f := newNCFixture(t)
	old, err := f.first()
	if err != nil {
		t.Fatal(err)
	}
	share := ncShare(t)
	if _, err := f.svc.UpdateItem(f.ctx, f.rd, f.id, store.ItemInput{
		Kind: store.KindStation, Type: NextcloudType, Name: "Cloud", URL: share.URL + "/s/abc",
	}); err != nil {
		t.Fatal(err)
	}
	plan, err := f.first()
	if err != nil {
		t.Fatal(err)
	}
	if plan.Session == old.Session || !strings.HasPrefix(plan.Session.Files()[0].URL, share.URL) {
		t.Errorf("the session still plays %s", plan.Session.Files()[0].URL)
	}
	// the restart marker of the old share does not bring it back
	plan, err = f.svc.NextcloudStream(f.ctx, f.rd, f.id, NextcloudRequest{Last: -1}, old.Session.ID)
	if err != nil || !strings.HasPrefix(plan.Session.Files()[0].URL, share.URL) {
		t.Errorf("restart with the old marker: %v, %v", plan.Session, err)
	}
}
