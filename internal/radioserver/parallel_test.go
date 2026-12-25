package radioserver

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/emulator"
	"kimb-technologies.eu/radio-api/internal/store"
)

// The parallel tests run many emulators at the same time against one Radio-API, as a household (or a server
// for several) does. Run them with -race too, which finds shared state without a lock.

const (
	parallelRounds  = 3                    // radios per script
	parallelStagger = 3 * time.Millisecond // between the starts of two radios
)

// parallelRadio is one emulator of a parallel test: its kind (xml or json), its identity and its script.
type parallelRadio struct {
	name, kind, script string
	id                 emulator.Identity
}

// newParallelRadio returns the radio number n, with an identity of its own.
func newParallelRadio(n int, kind, name, script string) parallelRadio {
	return parallelRadio{
		name:   fmt.Sprintf("radio %d (%s, %s)", n, kind, name),
		kind:   kind,
		script: script,
		id:     emulator.Identity{MAC: fmt.Sprintf("%032x", n), RID: fmt.Sprintf("PARALLEL%08d", n)},
	}
}

// register creates the radio in st before its first request, so that a test can give it content.
func (p parallelRadio) register(t *testing.T, st *store.Store) store.Radio {
	t.Helper()
	mac, rid := &p.id.MAC, (*string)(nil)
	if p.kind == "json" {
		mac, rid = nil, &p.id.RID
	}
	rd, err := st.RegisterRadio(context.Background(), mac, rid)
	if err != nil {
		t.Fatal(err)
	}
	return rd
}

// run runs the script of the radio and reports its failed checks. It may run in a goroutine of its own.
func (p parallelRadio) run(t *testing.T, s *emulator.Session) {
	var out bytes.Buffer
	failed, err := emulator.RunText(context.Background(), s, p.script, &out, false)
	if err != nil {
		t.Errorf("%s: %v", p.name, err)
	} else if failed != 0 {
		t.Errorf("%s: %d failed check(s):\n%s", p.name, failed, out.String())
	}
}

// parallelServers serves h over HTTP and HTTPS and returns the address for each kind of radio.
func parallelServers(t *testing.T, h http.Handler) map[string]string {
	t.Helper()
	xmlSrv := httptest.NewServer(h)
	t.Cleanup(xmlSrv.Close)
	jsonSrv := httptest.NewTLSServer(h)
	t.Cleanup(jsonSrv.Close)
	return map[string]string{"xml": xmlSrv.URL, "json": jsonSrv.URL}
}

// ownStationScript checks that the radio sees its own station and no other one, and plays it.
func ownStationScript(kind, station string) string {
	open, items := "open \"Radio stations\"\n", 2 // the XML radio has the Previous item first
	if kind == "json" {
		open, items = "open \"Radio\"\n"+open, 1
	}
	round := fmt.Sprintf("start\n%sexpect item %q\nexpect items %d\nopen %q\nexpect stream \"audio/mpeg\"\nexpect no errors\n",
		open, station, items, station)
	return strings.Repeat(round, 3)
}

// TestEmulatorsInParallel: many radios of both kinds use one server at the same time, and each sees what it
// would see alone. They run the scripts of testdata/emulator (whose Recent and unread episodes would show the
// state of another radio), the default walk, a script for a station only this radio has, and the walk as a
// new radio, which registers itself with its first request.
func TestEmulatorsInParallel(t *testing.T) {
	host := emulatorHost(t)
	h, st := newEmulatorHandler(t, host)

	var requests, running, most atomic.Int64
	urls := parallelServers(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		n := running.Add(1)
		defer running.Add(-1)
		for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
		}
		h.ServeHTTP(w, r)
	}))

	files, err := filepath.Glob(filepath.Join("testdata", "emulator", "*.emu"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no scripts in testdata/emulator (%v)", err)
	}
	var radios []parallelRadio
	add := func(kind, name, script string) parallelRadio {
		p := newParallelRadio(len(radios)+1, kind, name, script)
		radios = append(radios, p)
		return p
	}
	for range parallelRounds {
		for _, file := range files {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			kind, _, _ := strings.Cut(filepath.Base(file), "-")
			emulatorContent(t, st, add(kind, filepath.Base(file), string(src)).register(t, st), host.URL)
		}
		for _, kind := range []string{"xml", "json"} {
			emulatorContent(t, st, add(kind, "walk", emulator.DefaultScript()).register(t, st), host.URL)

			station := fmt.Sprintf("Only %d", len(radios)+1)
			rd := add(kind, "own station", ownStationScript(kind, station)).register(t, st)
			if _, err := st.CreateItem(context.Background(), rd.ID, store.ItemInput{Kind: store.KindStation,
				Name: station, Type: "radio", URL: host.URL + "/station.mp3", Proxy: true}); err != nil {
				t.Fatal(err)
			}

			add(kind, "new radio", emulator.DefaultScript())
		}
	}

	var wg sync.WaitGroup
	began := time.Now()
	for i, p := range radios {
		s := emulatorSessionAs(t, urls[p.kind], p.id)
		wg.Go(func() {
			time.Sleep(time.Duration(i) * parallelStagger)
			p.run(t, s)
		})
	}
	wg.Wait()
	t.Logf("%d radios, %d requests in %s, at most %d at once", len(radios), requests.Load(),
		time.Since(began).Round(time.Millisecond), most.Load())

	if most.Load() < 2 {
		t.Error("the requests did not overlap, so the test shows nothing")
	}
	all, err := st.ListRadios(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(radios) {
		t.Errorf("%d radios in the store, want %d", len(all), len(radios))
	}
}

// TestNewRadioRegistersOnce: a new radio that sends its first requests at the same time is one radio.
func TestNewRadioRegistersOnce(t *testing.T) {
	h, st := newEmulatorHandler(t, emulatorHost(t))
	urls := parallelServers(t, h)
	var wg sync.WaitGroup
	for n, kind := range []string{"xml", "json"} {
		p := newParallelRadio(n+1, kind, "same radio", "start\nexpect no errors\n")
		for range 10 {
			s := emulatorSessionAs(t, urls[kind], p.id)
			wg.Go(func() { p.run(t, s) })
		}
	}
	wg.Wait()
	all, err := st.ListRadios(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Errorf("%d radios in the store, want 2", len(all))
	}
}

// TestSlowFeedBlocksNoOtherRadio: while one radio waits for a podcast whose server does not answer, another
// radio walks through the whole menu. This holds only if no lock or database query spans the fetch.
func TestSlowFeedBlocksNoOtherRadio(t *testing.T) {
	host := emulatorHost(t)
	h, st := newEmulatorHandler(t, host)
	urls := parallelServers(t, h)

	asked, answer := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(answer) })
	first := sync.OnceFunc(func() { close(asked) })
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		first()
		<-answer
		io.WriteString(w, emulatorFeed(strings.TrimPrefix(host.URL, "http://"), "Slow", "a", "b"))
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(release) // runs before slow.Close, which waits for the handler

	waiting := newParallelRadio(1, "xml", "slow feed", "start\nopen \"Podcast\"\nopen \"Slow\"\nexpect item \"*Episode A\"\nexpect no errors\n")
	if _, err := st.CreateItem(context.Background(), waiting.register(t, st).ID, store.ItemInput{Kind: store.KindPodcast,
		Name: "Slow", Type: "rss", URL: slow.URL + "/feed.xml"}); err != nil {
		t.Fatal(err)
	}
	other := newParallelRadio(2, "json", "walk", emulator.DefaultScript())
	emulatorContent(t, st, other.register(t, st), host.URL)

	var wg sync.WaitGroup
	defer wg.Wait()
	defer release()
	waitingSession, otherSession := emulatorSessionAs(t, urls["xml"], waiting.id), emulatorSessionAs(t, urls["json"], other.id)
	wg.Go(func() { waiting.run(t, waitingSession) })
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("the slow feed was not requested")
	}

	done := make(chan struct{})
	wg.Go(func() {
		defer close(done)
		other.run(t, otherSession)
	})
	select {
	case <-done:
	case <-time.After(10 * time.Second): // below the timeout of a feed, so the slow feed is still open
		t.Error("the other radio waits for the slow feed")
	}
}
