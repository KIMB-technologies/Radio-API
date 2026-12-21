package emulator

import (
	"context"
	"fmt"
	"net"
	"net/netip"
)

// googleDNS is the public DNS server the real-server check asks. Its answer is the public address of the
// radio name, the one the real service has.
const googleDNS = "8.8.8.8:53"

// RealCheck is the result of CheckReal: the radio name the emulator contacts, the address it connects to,
// and whether that address is the one the real service has.
type RealCheck struct {
	Name string // the host name the emulator contacts, without a port
	IP   string // the address the emulator connects to
	Real bool   // true when IP is public and equal to the address 8.8.8.8 gives for Name
}

// resolveFn returns the IPv4 address of name as the DNS server at addr gives it. An empty addr is the
// system resolver. It is a parameter so that tests need no network.
type resolveFn func(ctx context.Context, addr, name string) (string, error)

// resolveVia is the resolveFn of the emulator.
func resolveVia(ctx context.Context, addr, name string) (string, error) {
	r := net.DefaultResolver
	if addr != "" {
		r = newResolver(addr)
	}
	return resolveIPv4(ctx, r, name)
}

// CheckReal tells whether the emulator, with this target, sends its requests to the real Silicon Frontier
// servers. The address it would connect to is the one the target gives: the DNS server's answer (ModeDNS),
// the system's answer for a radio name (ModeName), or the IP of the URL (ModeIP). If that address is public
// and 8.8.8.8 gives the same address for the radio name, the server is the real one. A private, loopback or
// link-local address is never the real service, so 8.8.8.8 is not asked then. A name in ModeName that is not
// one of the radio's names is never the real service, and nothing is asked for it.
//
// The only requests are DNS queries: the radio name through the target's own resolver and through 8.8.8.8.
func CheckReal(ctx context.Context, t Target) (RealCheck, error) {
	return checkReal(ctx, t, resolveVia)
}

func checkReal(ctx context.Context, t Target, resolve resolveFn) (RealCheck, error) {
	name := hostOnly(t.Host)
	res := RealCheck{Name: name}

	var reached string
	switch t.Mode {
	case ModeIP:
		reached = hostOnly(t.Addr)
	case ModeDNS:
		ip, err := resolve(ctx, t.Addr, name)
		if err != nil {
			return res, err
		}
		reached = ip
	case ModeName:
		// A name that is not one of the radio's own (say, a server of the user's own domain) is not the real
		// service, whatever address it resolves to. Only the radio's names are compared with 8.8.8.8.
		if !IsRadioHost(name) {
			return res, nil
		}
		ip, err := resolve(ctx, "", name)
		if err != nil {
			return res, err
		}
		reached = ip
	}
	res.IP = reached

	addr, err := netip.ParseAddr(reached)
	if err != nil || !addr.IsValid() || !isPublic(addr) {
		return res, nil
	}
	google, err := resolve(ctx, googleDNS, name)
	if err != nil {
		return res, fmt.Errorf("8.8.8.8 could not answer for %s: %w", name, err)
	}
	other, err := netip.ParseAddr(google)
	if err != nil {
		return res, fmt.Errorf("8.8.8.8 gave %q for %s", google, name)
	}
	res.Real = other == addr
	return res, nil
}

// isPublic reports whether a connection to addr can reach the internet: not private, loopback, link-local
// or unspecified.
func isPublic(addr netip.Addr) bool {
	return !(addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsUnspecified())
}

// hostOnly returns the host of host:port, or host itself when it has no port.
func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}
