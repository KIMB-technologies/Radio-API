package api

import (
	"net/http"
	"os"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/media/images"
	"kimb-technologies.eu/radio-api/internal/media/ownstreams"
	"kimb-technologies.eu/radio-api/internal/media/podcast"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/update"
	"kimb-technologies.eu/radio-api/internal/utils/auth"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
)

// TestMain lowers the PBKDF2 work factor: the tests log in many times, and the real count takes about 0.3 s per hash.
func TestMain(m *testing.M) {
	auth.SetTestIterations(1000)
	os.Exit(m.Run())
}

// testOptions are the settings of a test server. The shared dependencies are built from them as
// cmd/radio-api builds them in production.
type testOptions struct {
	TokenExpire     time.Duration
	AllowRegister   bool
	ProxyLocalRange bool
	CacheExpire     time.Duration
	RadioSpecs      map[string][]byte
	Texts           *i18n.Bundle
	ImageCache      *images.Cache
	OwnStreams      string // the URL of the own streams list (STREAM_JSON), empty for off
	Updates         *update.Checker
}

// newTestServer returns the JSON API on st with a clock that now reports.
func newTestServer(st *store.Store, o testOptions, now func() time.Time) http.Handler {
	client := outbound.NewClient(o.ProxyLocalRange)
	var streams *ownstreams.Loader
	if o.OwnStreams != "" {
		streams = ownstreams.NewLoader(o.OwnStreams, outbound.NewClient(true), o.CacheExpire)
	}
	svc := service.New(service.Options{
		Store:       st,
		Client:      client,
		Podcasts:    podcast.NewLoader(client, o.CacheExpire),
		Browser:     browser.New(client),
		Tracker:     service.NewTracker(st, now),
		Images:      o.ImageCache,
		Streams:     streams,
		CacheExpire: o.CacheExpire,
		Now:         now,
	})
	return newServer(st, svc, Options{
		TokenExpire:   o.TokenExpire,
		AllowRegister: o.AllowRegister,
		RadioSpecs:    o.RadioSpecs,
		Texts:         o.Texts,
		Updates:       o.Updates,
	}, now)
}
