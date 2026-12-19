package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"kimb-technologies.eu/radio-api/internal/access"
	"kimb-technologies.eu/radio-api/internal/api"
	"kimb-technologies.eu/radio-api/internal/browser"
	"kimb-technologies.eu/radio-api/internal/config"
	"kimb-technologies.eu/radio-api/internal/i18n"
	"kimb-technologies.eu/radio-api/internal/outbound"
	"kimb-technologies.eu/radio-api/internal/playback"
	"kimb-technologies.eu/radio-api/internal/podcast"
	"kimb-technologies.eu/radio-api/internal/radioapi"
	"kimb-technologies.eu/radio-api/internal/radioapi/jsonapi"
	"kimb-technologies.eu/radio-api/internal/radioapi/xmlapi"
	"kimb-technologies.eu/radio-api/internal/radioserver"
	"kimb-technologies.eu/radio-api/internal/server"
	"kimb-technologies.eu/radio-api/internal/service"
	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/web"
)

// shutdownTimeout is how long running requests may take after SIGINT or SIGTERM. Proxied streams
// never end by themselves, so they are cut off after it.
const shutdownTimeout = 10 * time.Second

func main() {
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
	filter, err := access.New(cfg.AllowedDomain, cfg.CacheExpire)
	if err != nil {
		return err
	}

	// log file, can be file or stdout, stderr
	var logFile *os.File
	switch {
		case strings.Contains(cfg.LogFile, "stdout"):
			logFile = os.Stdout
		case strings.Contains(cfg.LogFile, "stderr"):
			logFile = os.Stderr
		default:
			logFile, err := os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
			if err != nil {
				return err
			}
			defer logFile.Close()
	}
		
	// The shared dependencies are created once here, so all adapters share their caches and listening state.
	client := outbound.NewClient(cfg.ProxyLocalRange)
	svc := service.New(service.Options{
		Store:       st,
		Client:      client,
		Podcasts:    podcast.NewLoader(client, cfg.CacheExpire),
		Browser:     browser.New(client),
		Tracker:     playback.NewTracker(st, time.Now),
		CacheExpire: cfg.CacheExpire,
	})
	texts, err := i18n.Load()
	if err != nil {
		return err
	}
	jsonAPI := api.New(st, svc, api.Options{
		TokenExpire:   cfg.TokenExpire,
		AllowRegister: cfg.AllowRegister,
		Client:        client,
		Texts:         texts,
		RadioSpecs: map[string][]byte{
			"radio-xml.yaml":  xmlapi.Spec,
			"radio-json.yaml": jsonapi.Spec,
		},
	})
	webUI, err := web.New(web.Options{AllowRegister: cfg.AllowRegister})
	if err != nil {
		return err
	}
	core := radioapi.New(radioapi.Options{Service: svc, Bundle: texts})
	radio := radioserver.New(radioserver.Options{
		Service: svc,
		XML:     xmlapi.NewHandler(core),
		JSON:    jsonapi.NewHandler(core),
		Client:  client,
	})
	handler := server.New(filter, log.New(logFile, "", 0), cfg.TrustXIPProto, jsonAPI, webUI, radio)
	srv := &http.Server{
		Addr:    cfg.ListenAddr,
		Handler: handler,
		// No WriteTimeout: proxied radio streams run for hours.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		log.Printf("radio-api listening on %s", cfg.ListenAddr)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return err // e.g. the address is in use; ListenAndServe never returns nil
	case <-ctx.Done():
	}
	log.Print("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		// requests still running after the timeout (streams) are cut off
		srv.Close()
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
