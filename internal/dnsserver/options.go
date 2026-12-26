// Package dnsserver is the DNS server for the radios (LISTEN_ADDR_DNS). It answers the domains of the radio
// manufacturer with the address of Radio-API, and forwards all other names to an upstream resolver.
package dnsserver

import "kimb-technologies.eu/radio-api/internal/access"

// Options are the settings of the DNS server.
type Options struct {
	Filter       *access.Filter // ALLOWED_DOMAIN
	RadioAddr    string         // DNS_RADIO_ADDR: domains and IP addresses of Radio-API, separated by commas
	Upstream     string         // DNS_UPSTREAM: IP address of the resolver, with an optional port
	TimeServer   string         // DNS_TIME_SERVER: like RadioAddr, for the time servers
	EnableUpdate bool           // DNS_ENABLE_UPDATE: give the real address of the update servers
}
