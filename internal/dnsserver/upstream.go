//go:build !minimal

package dnsserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/miekg/dns"
)

const (
	// upstreamTimeout limits one try to ask the upstream.
	upstreamTimeout = 3 * time.Second
	// upstreamTries is how often a query is sent: UDP packets get lost.
	upstreamTries = 2
)

// upstream is the resolver that answers all names except the radio domains.
type upstream struct {
	addr netip.AddrPort
}

// newUpstream reads an IP address with an optional port (default 53).
func newUpstream(value string) (*upstream, error) {
	value = strings.TrimSpace(value)
	if ip, err := netip.ParseAddr(value); err == nil {
		return &upstream{addr: netip.AddrPortFrom(ip, 53)}, nil
	}
	addr, err := netip.ParseAddrPort(value)
	if err != nil || addr.Port() == 0 {
		return nil, fmt.Errorf("%q is not an IP address like 8.8.8.8 or 192.168.1.1:5353", value)
	}
	return &upstream{addr: addr}, nil
}

// isListener reports whether the upstream is the server listening on addr, which would ask itself in a loop. A server
// on all addresses has every address of this machine. In a container, only the addresses of the container are known.
func (u *upstream) isListener(addr net.Addr) bool {
	listen, err := netip.ParseAddrPort(addr.String())
	if err != nil || listen.Port() != u.addr.Port() {
		return false
	}
	ip, listenIP := u.addr.Addr().Unmap().WithZone(""), listen.Addr().Unmap().WithZone("")
	if !listenIP.IsUnspecified() {
		return ip == listenIP
	}
	if ip.IsLoopback() || ip.IsUnspecified() {
		return true
	}
	own, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range own {
		if prefix, err := netip.ParsePrefix(a.String()); err == nil && prefix.Addr().Unmap().WithZone("") == ip {
			return true
		}
	}
	return false
}

// exchange sends req to the upstream and returns its answer. An answer that is too long for UDP is asked again over
// TCP, so that a radio without TCP gets as much of it as fits.
func (u *upstream) exchange(ctx context.Context, req *dns.Msg, tcp bool) (*dns.Msg, error) {
	if tcp {
		return u.send(ctx, req, "tcp")
	}
	var err error
	for range upstreamTries {
		var resp *dns.Msg
		if resp, err = u.send(ctx, req, "udp"); err != nil {
			continue
		}
		if resp.Truncated {
			if full, err := u.send(ctx, req, "tcp"); err == nil {
				return full, nil
			}
		}
		return resp, nil
	}
	return nil, err
}

// send asks the upstream once. Each query has its own random ID and port, which makes it hard to fake an answer.
func (u *upstream) send(ctx context.Context, req *dns.Msg, network string) (*dns.Msg, error) {
	ctx, cancel := context.WithTimeout(ctx, upstreamTimeout)
	defer cancel()
	query := req.Copy()
	query.Id = dns.Id()
	client := &dns.Client{Net: network, Timeout: upstreamTimeout}
	resp, _, err := client.ExchangeContext(ctx, query, u.addr.String())
	if err != nil {
		return nil, err
	}
	if !resp.Response || !sameQuestion(query, resp) {
		return nil, errors.New("the answer does not match the question")
	}
	return resp, nil
}

// sameQuestion reports whether resp answers the question of query. An error may come without the question.
func sameQuestion(query, resp *dns.Msg) bool {
	if len(resp.Question) == 0 {
		return resp.Rcode != dns.RcodeSuccess
	}
	q, r := query.Question[0], resp.Question[0]
	return len(resp.Question) == 1 && q.Qtype == r.Qtype && q.Qclass == r.Qclass && strings.EqualFold(q.Name, r.Name)
}

// lookup returns the addresses of name: IPv4 for the type A, IPv6 for AAAA. A name without addresses of this type
// gives none and no error.
func (u *upstream) lookup(ctx context.Context, name string, qtype uint16) ([]netip.Addr, error) {
	query := new(dns.Msg)
	query.SetQuestion(dns.Fqdn(name), qtype)
	resp, err := u.exchange(ctx, query, false)
	if err != nil {
		return nil, fmt.Errorf("lookup of %s: %w", name, err)
	}
	if resp.Rcode != dns.RcodeSuccess {
		return nil, fmt.Errorf("lookup of %s: %s", name, dns.RcodeToString[resp.Rcode])
	}
	var addrs []netip.Addr
	// the upstream has followed the aliases (CNAME), so the addresses may have another name
	for _, rr := range resp.Answer {
		var raw []byte
		switch rr := rr.(type) {
		case *dns.A:
			if qtype == dns.TypeA {
				raw = rr.A.To4()
			}
		case *dns.AAAA:
			if qtype == dns.TypeAAAA {
				raw = rr.AAAA.To16()
			}
		}
		if addr, ok := netip.AddrFromSlice(raw); ok {
			addrs = append(addrs, addr)
		}
	}
	return addrs, nil
}
