package main

import (
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"kimb-technologies.eu/radio-api/internal/config"
)

// healthzTimeout is how long the healthcheck waits for the running app.
const healthzTimeout = 5 * time.Second

// runHealthz is the subcommand "radio-api healthz [-config file]". It asks the running app on LISTEN_ADDR for
// /api/healthz and returns the exit code: 0 if the app is healthy, 1 if not, 2 for a wrong command line.
// It is the Docker HEALTHCHECK. It only reads the config: it creates no file and opens no database.
func runHealthz(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("healthz", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "radio-api.ini", "path to the INI config file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintln(stderr, "healthz:", err)
		return 1
	}
	url, err := healthzURL(cfg.ListenAddr)
	if err != nil {
		fmt.Fprintln(stderr, "healthz:", err)
		return 1
	}
	if err := checkHealth(url, healthzTimeout); err != nil {
		fmt.Fprintln(stderr, "healthz:", err)
		return 1
	}
	return 0
}

// healthzURL returns the health route of the app listening on listenAddr. A listener on all addresses (":8080",
// "0.0.0.0:8080", "[::]:8080") is reached on the loopback address.
func healthzURL(listenAddr string) (string, error) {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return "", fmt.Errorf("LISTEN_ADDR %q is not host:port: %w", listenAddr, err)
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/api/healthz", nil
}

// checkHealth requests url and returns an error unless it answers 200 OK.
func checkHealth(url string, timeout time.Duration) error {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", url, resp.Status)
	}
	return nil
}
