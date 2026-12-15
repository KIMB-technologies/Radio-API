package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/KIMB-technologies/Radio-API/internal/access"
	"github.com/KIMB-technologies/Radio-API/internal/api"
	"github.com/KIMB-technologies/Radio-API/internal/config"
	"github.com/KIMB-technologies/Radio-API/internal/server"
	"github.com/KIMB-technologies/Radio-API/internal/store"
	"github.com/KIMB-technologies/Radio-API/internal/web"
)

func main() {
	cfgPath := flag.String("config", "radio-api.ini", "path to the INI config file")
	flag.Parse()

	created, err := config.WriteDefault(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	if created {
		log.Printf("no config file found, wrote %s with default values and admin user %q", *cfgPath, config.DefaultAdminUser)
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(cfg.DBFile)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	if err := api.EnsureInitialAdmin(context.Background(), st, cfg.AdminUser, cfg.AdminPW); err != nil {
		log.Fatal(err)
	}
	filter, err := access.New(cfg.AllowedDomain, cfg.CacheExpire)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(cfg.LogDir, 0o755); err != nil {
		log.Fatal(err)
	}
	logFile, err := os.OpenFile(filepath.Join(cfg.LogDir, "requests.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Fatal(err)
	}
	defer logFile.Close()

	log.Printf("radio-api listening on %s", cfg.ListenAddr)
	jsonAPI := api.New(st, api.Options{
		TokenExpire:     cfg.TokenExpire,
		AllowRegister:   cfg.AllowRegister,
		ProxyLocalRange: cfg.ProxyLocalRange,
		CacheExpire:     cfg.CacheExpire,
	})
	webUI, err := web.New(web.Options{AllowRegister: cfg.AllowRegister})
	if err != nil {
		log.Fatal(err)
	}
	handler := server.New(filter, log.New(logFile, "", 0), cfg.TrustXRealIP, jsonAPI, webUI)
	log.Fatal(http.ListenAndServe(cfg.ListenAddr, handler))
}
