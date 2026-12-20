package emulator

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Radio is the kind of radio the emulator acts as: XML (old radios, http) or JSON (new radios, https).
type Radio string

const (
	RadioXML  Radio = "xml"
	RadioJSON Radio = "json"
)

// The host names a radio uses for its API. A radio sends them as Host header and resolves them by DNS.
const (
	XMLHost  = "hama.wifiradiofrontier.com"
	JSONHost = "airable.wifiradiofrontier.com"
)

// Mode says how the emulator reaches the server.
type Mode int

const (
	// ModeDNS: the argument is a DNS server. The radio names are resolved through it, as a radio does.
	ModeDNS Mode = iota
	// ModeName: the argument is a URL with a host name. The emulator sends that name as Host and connects
	// to it with the normal resolver.
	ModeName
	// ModeIP: the argument is a URL with an IP address. The emulator sends the radio's own names as Host
	// and connects every radio name to that address. Other names are resolved normally.
	ModeIP
)

func (m Mode) String() string {
	switch m {
	case ModeDNS:
		return "DNS server"
	case ModeName:
		return "server name"
	case ModeIP:
		return "server address"
	}
	return "unknown"
}

// Target is where the emulator sends the radio's requests.
type Target struct {
	Input  string // the argument as given
	Mode   Mode
	Radio  Radio
	Scheme string // http for XML, https for JSON
	Host   string // the Host the radio sends (with the port, if the URL gave one)
	Base   string // scheme://Host, the start of the radio's requests
	Addr   string // ModeIP: the server's ip:port; ModeDNS: the DNS server's ip:port
}

// ParseTarget reads the one argument of the emulator.
//
// A URL (http:// or https://) names the server: http is an XML radio, https a JSON radio. If its host is an IP
// address, the radio's own names are used as Host (ModeIP); otherwise the given name is used (ModeName).
//
// Anything else is a DNS server, given as an IP address with an optional port (ModeDNS). Then radio names
// are resolved through it. radio selects the radio in this mode: "xml" (default) or "json". In URL mode
// radio may be empty or must match the scheme.
func ParseTarget(arg, radio string) (Target, error) {
	if arg == "" {
		return Target{}, errors.New("missing argument: an API URL (http://… or https://…) or a DNS server IP")
	}
	if strings.Contains(arg, "://") {
		return parseURL(arg, radio)
	}
	return parseDNS(arg, radio)
}

func parseURL(arg, radio string) (Target, error) {
	u, err := url.Parse(arg)
	if err != nil {
		return Target{}, fmt.Errorf("invalid URL %q: %w", arg, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return Target{}, fmt.Errorf("URL %q must start with http:// (XML radio) or https:// (JSON radio)", arg)
	}
	if u.Hostname() == "" {
		return Target{}, fmt.Errorf("URL %q has no host", arg)
	}
	kind := RadioXML
	if u.Scheme == "https" {
		kind = RadioJSON
	}
	if radio != "" && Radio(radio) != kind {
		return Target{}, fmt.Errorf("-radio %s does not match %s (http is XML, https is JSON)", radio, u.Scheme)
	}

	t := Target{Input: arg, Radio: kind, Scheme: u.Scheme}
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		t.Mode = ModeIP
		t.Host = radioHost(kind)
		t.Base = u.Scheme + "://" + t.Host
		t.Addr = net.JoinHostPort(u.Hostname(), portOf(u))
		return t, nil
	}
	t.Mode = ModeName
	t.Host = u.Host
	t.Base = u.Scheme + "://" + u.Host
	return t, nil
}

func parseDNS(arg, radio string) (Target, error) {
	host, port, err := net.SplitHostPort(arg)
	if err != nil {
		host, port = arg, "53"
	}
	if net.ParseIP(host) == nil {
		return Target{}, fmt.Errorf("%q is neither an API URL (http://… or https://…) nor a DNS server IP address", arg)
	}
	kind := RadioXML
	switch Radio(radio) {
	case "", RadioXML:
	case RadioJSON:
		kind = RadioJSON
	default:
		return Target{}, fmt.Errorf("-radio must be xml or json, not %q", radio)
	}
	t := Target{
		Input:  arg,
		Mode:   ModeDNS,
		Radio:  kind,
		Scheme: "http",
		Host:   radioHost(kind),
		Addr:   net.JoinHostPort(host, port),
	}
	if kind == RadioJSON {
		t.Scheme = "https"
	}
	t.Base = t.Scheme + "://" + t.Host
	return t, nil
}

// radioHost is the default name of the radio's API for its kind.
func radioHost(r Radio) string {
	if r == RadioJSON {
		return JSONHost
	}
	return XMLHost
}

// portOf returns the port of u, or the default port of its scheme.
func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

// IsRadioHost reports whether host is one of the names a radio uses, i.e. the default name of
// either radio or a subdomain of the radio domains. Only these are sent to the server in ModeIP.
func IsRadioHost(host string) bool {
	host = strings.ToLower(host)
	for _, d := range []string{"wifiradiofrontier.com", "internetradiofrontier.com"} {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}
