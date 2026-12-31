package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	buildinfo "kimb-technologies.eu/radio-api"
	"kimb-technologies.eu/radio-api/internal/access"
	"kimb-technologies.eu/radio-api/internal/api"
	"kimb-technologies.eu/radio-api/internal/config"
	"kimb-technologies.eu/radio-api/internal/dnsserver"
	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/media/browser"
	"kimb-technologies.eu/radio-api/internal/media/images"
	"kimb-technologies.eu/radio-api/internal/media/ownstreams"
	"kimb-technologies.eu/radio-api/internal/media/podcast"
	"kimb-technologies.eu/radio-api/internal/radioapi"
	"kimb-technologies.eu/radio-api/internal/radioapi/jsonapi"
	"kimb-technologies.eu/radio-api/internal/radioapi/xmlapi"
	"kimb-technologies.eu/radio-api/internal/radioserver"
	"kimb-technologies.eu/radio-api/internal/server"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/update"
	"kimb-technologies.eu/radio-api/internal/utils/limit"
	"kimb-technologies.eu/radio-api/internal/utils/outbound"
	"kimb-technologies.eu/radio-api/internal/web"
)

// shutdownTimeout is how long running requests may take after SIGINT or SIGTERM. Proxied streams
// never end by themselves, so they are cut off after it.
const shutdownTimeout = 10 * time.Second

// The fetches of feeds, logos, Radio-Browser and final URLs that run at once: of one user (or of one radio without
// user) and in all. More of them wait up to fetchWait for a free slot, then they fail.
var (
	maxFetchesPerOwner = limit.User(5)
	maxFetches         = limit.Server(30)
)

const fetchWait = 5 * time.Second

// unusedRadioAge is how long an unclaimed radio without content is kept after its last call; cleanupInterval
// is how often such radios are looked for.
const (
	unusedRadioAge  = 10 * 24 * time.Hour
	cleanupInterval = time.Hour
)

func main() {
	// The subcommand is checked before the flags: "radio-api healthz" has its own flags.
	if len(os.Args) > 1 && os.Args[1] == "healthz" {
		os.Exit(runHealthz(os.Args[2:], os.Stderr))
	}
	cfgPath := flag.String("config", "radio-api.ini", "path to the INI config file")
	flag.Parse()

	// log.Fatal only here: it skips deferred calls, so run closes the database and the log file before.
	if err := run(*cfgPath); err != nil {
		log.Fatal(err)
	}
}

// run starts the app and blocks until SIGINT or SIGTERM or a server error. The database is always
// closed before it returns.
func run(cfgPath string) error {
	created, err := config.WriteDefault(cfgPath)
	if err != nil {
		return err
	}
	if created {
		log.Printf("no config file found, wrote %s with default values and admin user %q", cfgPath, config.DefaultAdminUser)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DBFile)
	if err != nil {
		return err
	}
	defer func() {
		if err := st.Close(); err != nil {
			log.Printf("close database: %v", err)
		}
	}()
	if err := api.EnsureInitialAdmin(context.Background(), st, cfg.AdminUser, cfg.AdminPW); err != nil {
		return err
	}
	// ALLOWED_DOMAIN and the allowed networks of the radios share the resolved domains
	resolver := access.NewResolver(cfg.CacheExpire)
	filter, err := resolver.Filter(cfg.AllowedDomain)
	if err != nil {
		return fmt.Errorf("ALLOWED_DOMAIN: %w", err)
	}

	// LOG_FILE is a file path, or "stdout" / "stderr"
	var logFile *os.File
	switch cfg.LogFile {
	case "stdout":
		logFile = os.Stdout
	case "stderr":
		logFile = os.Stderr
	default:
		// only for the user of the app: the lines have addresses of clients
		logFile, err = os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer logFile.Close()
	}

	if server, user := limit.Factors(); server != 1 || user != 1 {
		log.Printf("this build has higher limits: server factor %d, user factor %d", server, user)
	}

	// The shared dependencies are created once here, so all adapters share their caches and listening state.
	client := outbound.NewClient(cfg.ProxyLocalRange)
	// feeds, logos, Radio-Browser and final URLs; the played streams use client, see service.StartStream
	fetch := limit.NewFetches(maxFetchesPerOwner, maxFetches, fetchWait).Client(client)

	var imageCache *images.Cache
	if cfg.ImageCache != config.ImageCacheOff && cfg.ImageCache != "" {
		imageCache, err = images.New(cfg.ImageCache, fetch, cfg.CacheExpire)
		if err != nil {
			return err
		}
		if imageCache.Enabled() {
			log.Printf("logo cache in %s", cfg.ImageCache)
		} else {
			log.Printf("IMAGE_CACHE %q is ignored: this is the minimal build, which has no image processing", cfg.ImageCache)
		}
	}

	// The own streams list is set by the admin (STREAM_JSON), so it may be on a local address; the streams in it
	// still follow PROXY_LOCAL_RANGE when they are played.
	var streams *ownstreams.Loader
	if cfg.StreamJSON != config.StreamJSONOff {
		streams = ownstreams.NewLoader(cfg.StreamJSON, outbound.NewClient(true), cfg.CacheExpire)
		log.Print("own streams are on (STREAM_JSON)")
	}
	texts, err := i18n.Load()
	if err != nil {
		return err
	}
	svc := service.New(service.Options{
		Store:       st,
		Client:      client,
		Fetch:       fetch,
		Podcasts:    podcast.NewLoader(fetch, cfg.CacheExpire),
		Browser:     browser.New(fetch),
		Tracker:     service.NewTracker(st, time.Now),
		Images:      imageCache,
		Streams:     streams,
		Access:      resolver,
		CacheExpire: cfg.CacheExpire,
	})
	var updates *update.Checker
	if cfg.UpdateCheck {
		updates = update.New(client, update.ReleasesURL, buildinfo.Current().Version)
	}
	jsonAPI := api.New(st, svc, api.Options{
		TokenExpire:   cfg.TokenExpire,
		AllowRegister: cfg.AllowRegister,
		Texts:         texts,
		Updates:       updates,
		RadioSpecs: map[string][]byte{
			"radio-xml.yaml":  xmlapi.Spec,
			"radio-json.yaml": jsonapi.Spec,
		},
	})
	webUI, err := web.New(web.Options{AllowRegister: cfg.AllowRegister, ImageCache: imageCache.Enabled(), FooterHTML: cfg.FooterHTML, Texts: texts})
	if err != nil {
		return err
	}
	core := radioapi.New(radioapi.Options{Service: svc, Bundle: texts})
	radio := radioserver.New(radioserver.Options{
		Service: svc,
		XML:     xmlapi.NewHandler(core),
		JSON:    jsonapi.NewHandler(core),
	})
	handler := server.New(filter, log.New(logFile, "", 0), cfg.TrustXIPProto, jsonAPI, webUI, radio)
	// Everything that can fail is done before the first listener serves: the certificate files and
	// the addresses. Each listener is bound here, so "address in use" is returned and nothing is started.
	var tlsConfig *tls.Config
	if cfg.TLSEnabled() {
		tlsConfig, err = server.TLSConfig(cfg.CertFile, cfg.KeyFile)
		if err != nil {
			return err
		}
		if cfg.CertFile == config.SelfSigned {
			log.Print("HTTPS: generated a self-signed certificate in memory; it changes on each start")
		}
	}
	var dnsServer *dnsserver.Server
	if cfg.DNSEnabled() {
		dnsServer, err = dnsserver.New(dnsserver.Options{
			Filter:       filter,
			RadioAddr:    cfg.DNSRadioAddr,
			Upstream:     cfg.DNSUpstream,
			TimeServer:   cfg.DNSTimeServer,
			EnableUpdate: cfg.DNSEnableUpdate,
		})
		if err != nil {
			return err
		}
		if filter.AllowsAll() {
			log.Print("DNS: ALLOWED_DOMAIN is all, so clients that are not in a local network get only the radio domains")
		}
	}
	endpoints, err := listen(handler, cfg, tlsConfig, dnsServer)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go removeUnusedRadios(ctx, st)
	if updates != nil {
		go updates.Run(ctx)
	}

	// One result per server; each server returns exactly once, after its Serve call ends.
	serveErr := make(chan error, len(endpoints))
	for _, ep := range endpoints {
		go func(ep endpoint) {
			log.Printf("radio-api listening on %s (%s)", ep.addr, ep.scheme)
			serveErr <- ep.serve()
		}(ep)
	}

	var runErr error
	pending := len(endpoints)
	select {
	case err := <-serveErr:
		// A server failed (before the shutdown, serve never returns nil); the others are stopped below.
		pending--
		runErr = err
	case <-ctx.Done():
	}
	log.Print("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	for _, ep := range endpoints {
		ep.shutdown(shutdownCtx)
	}
	for ; pending > 0; pending-- {
		if err := <-serveErr; runErr == nil && !errors.Is(err, http.ErrServerClosed) {
			runErr = err
		}
	}
	return runErr
}

// endpoint is one listening server: plain HTTP, HTTPS or DNS, with its address already bound.
type endpoint struct {
	scheme   string
	addr     net.Addr
	serve    func() error              // blocks until shutdown, or until the server fails
	shutdown func(ctx context.Context) // waits for running requests until ctx ends, then cuts them off
}

// listen binds LISTEN_ADDR for HTTP and, when tlsConfig is set, LISTEN_ADDR_TLS for HTTPS. Both serve the same
// handler. When dnsServer is set, it binds LISTEN_ADDR_DNS. If an address cannot be bound, the listeners already
// bound are closed and the error is returned.
func listen(handler http.Handler, cfg config.Config, tlsConfig *tls.Config, dnsServer *dnsserver.Server) ([]endpoint, error) {
	plain, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return nil, err
	}
	endpoints := []endpoint{httpEndpoint(handler, nil, plain)}
	closeAll := func() {
		plain.Close()
	}
	if tlsConfig != nil {
		secure, err := net.Listen("tcp", cfg.ListenAddrTLS)
		if err != nil {
			closeAll()
			return nil, err
		}
		endpoints = append(endpoints, httpEndpoint(handler, tlsConfig, secure))
		closeAll = func() {
			plain.Close()
			secure.Close()
		}
	}
	if dnsServer != nil {
		if err := dnsServer.Listen(cfg.ListenAddrDNS); err != nil {
			closeAll()
			return nil, fmt.Errorf("LISTEN_ADDR_DNS: %w", err)
		}
		endpoints = append(endpoints, endpoint{
			scheme: "dns",
			addr:   dnsServer.Addr(),
			serve:  dnsServer.Serve,
			// an error only says that running queries were cut off
			shutdown: func(ctx context.Context) { _ = dnsServer.Shutdown(ctx) },
		})
	}
	return endpoints, nil
}

// httpEndpoint serves handler on ln. tlsConfig is nil for plain HTTP.
func httpEndpoint(handler http.Handler, tlsConfig *tls.Config, ln net.Listener) endpoint {
	srv := newServer(handler, tlsConfig)
	ep := endpoint{scheme: "http", addr: ln.Addr(), serve: func() error { return srv.Serve(ln) }}
	if tlsConfig != nil {
		ep.scheme = "https"
		ep.serve = func() error { return srv.ServeTLS(ln, "", "") }
	}
	ep.shutdown = func(ctx context.Context) {
		if err := srv.Shutdown(ctx); err != nil {
			// requests still running after the timeout (streams) are cut off
			srv.Close()
		}
	}
	return ep
}

// newServer returns an HTTP server for handler. tlsConfig is nil for plain HTTP.
func newServer(handler http.Handler, tlsConfig *tls.Config) *http.Server {
	return &http.Server{
		Handler:   handler,
		TLSConfig: tlsConfig,
		// No WriteTimeout: proxied radio streams run for hours.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
}

// removeUnusedRadios deletes the unclaimed radios without content that have not called for unusedRadioAge, at
// start and then every cleanupInterval, until ctx ends. They hold no data, so a radio that calls again is only
// registered again with a new code.
func removeUnusedRadios(ctx context.Context, st *store.Store) {
	tick := time.NewTicker(cleanupInterval)
	defer tick.Stop()
	for {
		n, err := st.DeleteUnusedRadios(ctx, time.Now().Add(-unusedRadioAge))
		switch {
		case err != nil && ctx.Err() == nil:
			log.Printf("remove unused radios: %v", err)
		case n > 0:
			log.Printf("removed %d unclaimed radios without content, not seen for %s", n, unusedRadioAge)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
