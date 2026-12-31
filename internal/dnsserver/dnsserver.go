//go:build !minimal

package dnsserver

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"

	"kimb-technologies.eu/radio-api/internal/access"
	"kimb-technologies.eu/radio-api/internal/utils/limit"
)

// radioDomains are the domains a radio uses to reach its manufacturer. They include all their subdomains.
var radioDomains = []string{"wifiradiofrontier.com.", "internetradiofrontier.com."}

const (
	// answerTTL is how long (in seconds) a client may keep the answer for a radio domain.
	answerTTL = 300
	// queryTimeout limits all the work for one query, including the lookups in the upstream.
	queryTimeout = 7 * time.Second
	// udpSize is the largest UDP query that is read, and the size the own answers announce (EDNS).
	udpSize = 1232
)

// maxQueries is how many queries are worked on at once. More are dropped, and the clients ask again.
var maxQueries = limit.Server(200)

// Server answers DNS queries over UDP and TCP.
type Server struct {
	filter       *access.Filter
	upstream     *upstream
	radio        *hosts
	time         *hosts
	enableUpdate bool
	slots        chan struct{} // one for each query that is worked on
	refused      refusedLog

	udp, tcp *dns.Server
	closing  atomic.Bool
}

// New checks the settings. It sends no query: the domains are looked up when a radio asks.
func New(o Options) (*Server, error) {
	up, err := newUpstream(o.Upstream)
	if err != nil {
		return nil, fmt.Errorf("DNS_UPSTREAM: %w", err)
	}
	radio, err := parseHosts(o.RadioAddr, up)
	if err != nil {
		return nil, fmt.Errorf("DNS_RADIO_ADDR: %w", err)
	}
	timeServer, err := parseHosts(o.TimeServer, up)
	if err != nil {
		return nil, fmt.Errorf("DNS_TIME_SERVER: %w", err)
	}
	return &Server{
		filter:       o.Filter,
		upstream:     up,
		radio:        radio,
		time:         timeServer,
		enableUpdate: o.EnableUpdate,
		slots:        make(chan struct{}, maxQueries),
	}, nil
}

// Listen binds addr for UDP and TCP. Serve then answers the queries. It is an error if DNS_UPSTREAM is this server.
func (s *Server) Listen(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	// the port of the TCP listener, so that port 0 gives the same port for both
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		ln.Close()
		return err
	}
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		ln.Close()
		return err
	}
	pc, err := net.ListenPacket("udp", net.JoinHostPort(host, port))
	if err != nil {
		ln.Close()
		return err
	}
	if s.upstream.isListener(pc.LocalAddr()) {
		ln.Close()
		pc.Close()
		return fmt.Errorf("DNS_UPSTREAM: %s is this DNS server itself, give another one", s.upstream.addr)
	}
	s.udp = &dns.Server{PacketConn: pc, Handler: s, UDPSize: udpSize}
	s.tcp = &dns.Server{Listener: ln, Handler: s}
	return nil
}

// Addr is the address Listen has bound.
func (s *Server) Addr() net.Addr {
	return s.tcp.Listener.Addr()
}

// Serve answers queries until Shutdown, then it returns nil, or until a listener fails.
func (s *Server) Serve() error {
	failed := make(chan error, 2)
	for _, srv := range []*dns.Server{s.udp, s.tcp} {
		go func() { failed <- srv.ActivateAndServe() }()
	}
	err := <-failed
	if s.closing.Load() {
		<-failed
		return nil
	}
	s.close()
	<-failed
	if err == nil {
		err = errors.New("DNS listener ended")
	}
	return err
}

// Shutdown stops both listeners. It waits for the running queries until ctx ends.
func (s *Server) Shutdown(ctx context.Context) error {
	s.closing.Store(true)
	err := errors.Join(s.udp.ShutdownContext(ctx), s.tcp.ShutdownContext(ctx))
	if err != nil {
		// also when Serve has not started them yet
		s.close()
	}
	return err
}

// close closes the listeners, which ends their servers.
func (s *Server) close() {
	s.udp.PacketConn.Close()
	s.tcp.Listener.Close()
}

// ServeDNS answers one query. The library calls it in a goroutine of its own for each query.
func (s *Server) ServeDNS(w dns.ResponseWriter, req *dns.Msg) {
	// The library does not recover, and a panic here would also end all streams that are playing.
	defer func() {
		if p := recover(); p != nil {
			log.Printf("dns: panic: %v\n%s", p, debug.Stack())
		}
	}()
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return
	}

	client, isTCP := clientOf(w.RemoteAddr())
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	resp := s.answer(ctx, client, isTCP, req)
	if !isTCP {
		size := dns.MinMsgSize
		if opt := req.IsEdns0(); opt != nil {
			size = int(opt.UDPSize())
		}
		resp.Truncate(size)
	}
	// an error means that the client is gone
	_ = w.WriteMsg(resp)
}

// clientOf returns the IP address of a client, and whether it asks over TCP.
func clientOf(addr net.Addr) (netip.Addr, bool) {
	switch a := addr.(type) {
	case *net.UDPAddr:
		return a.AddrPort().Addr().Unmap().WithZone(""), false
	case *net.TCPAddr:
		return a.AddrPort().Addr().Unmap().WithZone(""), true
	}
	return netip.Addr{}, false
}

// answer returns the answer to req.
func (s *Server) answer(ctx context.Context, client netip.Addr, isTCP bool, req *dns.Msg) *dns.Msg {
	if req.Opcode != dns.OpcodeQuery {
		return reply(req, dns.RcodeNotImplemented)
	}
	if len(req.Question) != 1 {
		return reply(req, dns.RcodeFormatError)
	}
	if !s.filter.Allowed(client.AsSlice()) {
		s.refused.add(client, "it is not in ALLOWED_DOMAIN")
		return reply(req, dns.RcodeRefused)
	}
	q := req.Question[0]
	if label, ok := radioDomain(q.Name); ok {
		return s.answerRadioDomain(ctx, label, req)
	}
	// With ALLOWED_DOMAIN = all, a server on the internet would resolve every name for everyone. Such an open
	// resolver is misused for attacks on others, so only the clients of a local network get other names.
	if s.filter.AllowsAll() && !isLocal(client) {
		s.refused.add(client, "ALLOWED_DOMAIN is all, which allows other names for local networks only")
		return reply(req, dns.RcodeRefused)
	}
	return s.forward(ctx, isTCP, req)
}

// answerRadioDomain answers a radio domain. label is the first part of the name. Only addresses are given, other
// types get an empty answer: the records of the real servers would lead the radio there.
func (s *Server) answerRadioDomain(ctx context.Context, label string, req *dns.Msg) *dns.Msg {
	q := req.Question[0]
	if q.Qclass != dns.ClassINET {
		return reply(req, dns.RcodeRefused)
	}
	if q.Qtype != dns.TypeA && q.Qtype != dns.TypeAAAA {
		return reply(req, dns.RcodeSuccess)
	}
	var addrs []netip.Addr
	var err error
	switch {
	case label == "time":
		// the radio reads its clock from there, with NTP
		addrs, err = s.time.lookup(ctx, q.Qtype)
	case label == "update" && s.enableUpdate:
		addrs, err = s.upstream.lookup(ctx, q.Name, q.Qtype)
	default:
		addrs, err = s.radio.lookup(ctx, q.Qtype)
	}
	if err != nil {
		log.Printf("dns: %s %s: %v", dns.TypeToString[q.Qtype], q.Name, err)
		return reply(req, dns.RcodeServerFailure)
	}
	resp := reply(req, dns.RcodeSuccess)
	for _, addr := range addrs {
		header := dns.RR_Header{Name: q.Name, Rrtype: q.Qtype, Class: dns.ClassINET, Ttl: answerTTL}
		if q.Qtype == dns.TypeA {
			resp.Answer = append(resp.Answer, &dns.A{Hdr: header, A: addr.AsSlice()})
		} else {
			resp.Answer = append(resp.Answer, &dns.AAAA{Hdr: header, AAAA: addr.AsSlice()})
		}
	}
	return resp
}

// forward asks the upstream and returns its answer as it is.
func (s *Server) forward(ctx context.Context, isTCP bool, req *dns.Msg) *dns.Msg {
	resp, err := s.upstream.exchange(ctx, req, isTCP)
	if err != nil {
		log.Printf("dns: upstream: %v", err)
		return reply(req, dns.RcodeServerFailure)
	}
	resp.Id = req.Id
	return resp
}

// reply returns an answer to req without records.
func reply(req *dns.Msg, rcode int) *dns.Msg {
	resp := new(dns.Msg)
	resp.SetRcode(req, rcode)
	resp.RecursionAvailable = true
	if req.IsEdns0() != nil {
		resp.SetEdns0(udpSize, false)
	}
	return resp
}

// radioDomain reports whether name is a radio domain or below one, and returns its first part in lower case.
func radioDomain(name string) (string, bool) {
	for _, domain := range radioDomains {
		if dns.IsSubDomain(domain, name) {
			label, _, _ := strings.Cut(strings.ToLower(name), ".")
			return label, true
		}
	}
	return "", false
}

// isLocal reports whether a client is on this machine or in a local network.
func isLocal(addr netip.Addr) bool {
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast()
}
