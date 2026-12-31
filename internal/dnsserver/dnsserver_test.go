//go:build !minimal

package dnsserver

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"

	"kimb-technologies.eu/radio-api/internal/access"
)

// fakeUpstream is a resolver on the loopback address with fixed records. It counts the queries of each name.
type fakeUpstream struct {
	addr string
	down atomic.Bool // answer SERVFAIL

	mu      sync.Mutex
	records map[string][]string // records of "TYPE name."
	asked   map[string]int
}

func newFakeUpstream(t *testing.T) *fakeUpstream {
	t.Helper()
	f := &fakeUpstream{asked: map[string]int{}, records: map[string][]string{
		"A radio.example.org.":               {"radio.example.org. 60 IN CNAME host.example.org.", "host.example.org. 60 IN A 192.0.2.10"},
		"AAAA radio.example.org.":            {"radio.example.org. 60 IN AAAA 2001:db8::10"},
		"A v4only.example.org.":              {"v4only.example.org. 60 IN A 192.0.2.11"},
		"AAAA v4only.example.org.":           {},
		"A ntp.example.org.":                 {"ntp.example.org. 60 IN A 192.0.2.123"},
		"AAAA ntp.example.org.":              {"ntp.example.org. 60 IN AAAA 2001:db8::123"},
		"A update.wifiradiofrontier.com.":    {"update.wifiradiofrontier.com. 60 IN A 203.0.113.5"},
		"AAAA hama.wifiradiofrontier.com.":   {"hama.wifiradiofrontier.com. 60 IN AAAA 2001:db8:bad::1"},
		"A stream.example.com.":              {"stream.example.com. 60 IN A 198.51.100.1"},
		"MX example.com.":                    {"example.com. 60 IN MX 10 mail.example.com."},
		"A notwifiradiofrontier.com.":        {"notwifiradiofrontier.com. 60 IN A 198.51.100.2"},
		"A wifiradiofrontier.com.evil.test.": {"wifiradiofrontier.com.evil.test. 60 IN A 198.51.100.3"},
	}}
	for i := range 100 {
		f.records["A big.example.com."] = append(f.records["A big.example.com."], fmt.Sprintf("big.example.com. 60 IN A 198.18.0.%d", i))
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.addr = ln.Addr().String()
	pc, err := net.ListenPacket("udp", f.addr)
	if err != nil {
		t.Fatal(err)
	}
	for _, srv := range []*dns.Server{{Listener: ln, Handler: f}, {PacketConn: pc, Handler: f}} {
		go srv.ActivateAndServe()
	}
	t.Cleanup(func() {
		ln.Close()
		pc.Close()
	})
	return f
}

func (f *fakeUpstream) ServeDNS(w dns.ResponseWriter, req *dns.Msg) {
	key := dns.TypeToString[req.Question[0].Qtype] + " " + strings.ToLower(req.Question[0].Name)
	f.mu.Lock()
	f.asked[key]++
	first := f.asked[key] == 1
	records, ok := f.records[key]
	f.mu.Unlock()

	resp := new(dns.Msg)
	resp.SetReply(req)
	switch {
	case f.down.Load():
		resp.Rcode = dns.RcodeServerFailure
		records = nil
	case key == "A lost.example.com." && first:
		return // a lost packet
	case key == "A lost.example.com.":
	case key == "A fake.example.com.":
		resp.Question[0].Name = "other.example.com."
	case !ok:
		resp.Rcode = dns.RcodeNameError
	}
	for _, text := range records {
		rr, err := dns.NewRR(text)
		if err != nil {
			panic(err)
		}
		resp.Answer = append(resp.Answer, rr)
	}
	if _, isUDP := w.RemoteAddr().(*net.UDPAddr); isUDP {
		resp.Truncate(dns.MinMsgSize)
	}
	w.WriteMsg(resp)
}

func (f *fakeUpstream) count(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked[key]
}

func newTestServer(t *testing.T, f *fakeUpstream, allowed string, change func(*Options)) *Server {
	t.Helper()
	filter, err := access.NewResolver(time.Minute).Filter(allowed)
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Filter: filter, RadioAddr: "192.0.2.1", Upstream: f.addr, TimeServer: "ntp.example.org"}
	if change != nil {
		change(&o)
	}
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// ask asks s as client, and returns the code and the values of the answer.
func ask(s *Server, client string, qtype uint16, name string) (string, []string) {
	req := new(dns.Msg)
	req.SetQuestion(name, qtype)
	resp := s.answer(context.Background(), netip.MustParseAddr(client), false, req)
	var values []string
	for _, rr := range resp.Answer {
		values = append(values, strings.TrimPrefix(rr.String(), rr.Header().String()))
	}
	return dns.RcodeToString[resp.Rcode], values
}

func expect(t *testing.T, s *Server, client string, qtype uint16, name, wantCode string, want ...string) {
	t.Helper()
	code, got := ask(s, client, qtype, name)
	if code != wantCode || !slices.Equal(got, want) {
		t.Errorf("%s asks %s %s: %s %q, want %s %q", client, dns.TypeToString[qtype], name, code, got, wantCode, want)
	}
}

func TestRadioDomains(t *testing.T) {
	f := newFakeUpstream(t)
	s := newTestServer(t, f, "192.0.2.50", nil)
	const client = "192.0.2.50"
	for _, name := range []string{"hama.wifiradiofrontier.com.", "wifiradiofrontier.com.", "a.b.internetradiofrontier.com.",
		"HAMA.WiFiRadioFrontier.com.", "update.wifiradiofrontier.com."} {
		expect(t, s, client, dns.TypeA, name, "NOERROR", "192.0.2.1")
		// never the records of the real servers
		expect(t, s, client, dns.TypeAAAA, name, "NOERROR")
		expect(t, s, client, dns.TypeHTTPS, name, "NOERROR")
	}
	expect(t, s, client, dns.TypeA, "time.wifiradiofrontier.com.", "NOERROR", "192.0.2.123")
	expect(t, s, client, dns.TypeAAAA, "time.wifiradiofrontier.com.", "NOERROR", "2001:db8::123")
	if n := f.count("AAAA hama.wifiradiofrontier.com."); n != 0 {
		t.Errorf("the upstream was asked %d times for a radio domain", n)
	}
	// only look like a radio domain
	expect(t, s, client, dns.TypeA, "notwifiradiofrontier.com.", "NOERROR", "198.51.100.2")
	expect(t, s, client, dns.TypeA, "wifiradiofrontier.com.evil.test.", "NOERROR", "198.51.100.3")
}

func TestRadioAddrList(t *testing.T) {
	f := newFakeUpstream(t)
	const client, name = "192.0.2.50", "hama.wifiradiofrontier.com."
	tests := []struct {
		addr   string
		v4, v6 []string
	}{
		{"192.0.2.1", []string{"192.0.2.1"}, nil},
		{"2001:db8::1", nil, []string{"2001:db8::1"}},
		{"192.0.2.1, 2001:db8::1,192.0.2.2", []string{"192.0.2.1", "192.0.2.2"}, []string{"2001:db8::1"}},
		{"radio.example.org", []string{"192.0.2.10"}, []string{"2001:db8::10"}},
		{"v4only.example.org", []string{"192.0.2.11"}, nil},
		{"v4only.example.org, 2001:db8::1", []string{"192.0.2.11"}, []string{"2001:db8::1"}},
		{"missing.example.org, 192.0.2.1, 2001:db8::1", []string{"192.0.2.1"}, []string{"2001:db8::1"}},
		{"radio.example.org, 192.0.2.10", []string{"192.0.2.10"}, []string{"2001:db8::10"}},
	}
	for _, tt := range tests {
		s := newTestServer(t, f, client, func(o *Options) { o.RadioAddr = tt.addr })
		expect(t, s, client, dns.TypeA, name, "NOERROR", tt.v4...)
		expect(t, s, client, dns.TypeAAAA, name, "NOERROR", tt.v6...)
	}
	s := newTestServer(t, f, client, func(o *Options) { o.RadioAddr = "missing.example.org" })
	expect(t, s, client, dns.TypeA, name, "SERVFAIL")
}

func TestRadioDomainIsCached(t *testing.T) {
	f := newFakeUpstream(t)
	const client, name = "192.0.2.50", "hama.wifiradiofrontier.com."
	s := newTestServer(t, f, client, func(o *Options) { o.RadioAddr = "radio.example.org" })
	for range 3 {
		expect(t, s, client, dns.TypeA, name, "NOERROR", "192.0.2.10")
	}
	if n := f.count("A radio.example.org."); n != 1 {
		t.Errorf("%d lookups, want 1", n)
	}
	// the last known address stays when the upstream fails
	f.down.Store(true)
	s.radio.domains[0].v4.expires = time.Time{}
	expect(t, s, client, dns.TypeA, name, "NOERROR", "192.0.2.10")
	if n := f.count("A radio.example.org."); n != 2 {
		t.Errorf("%d lookups after it expired, want 2", n)
	}
}

func TestEnableUpdate(t *testing.T) {
	f := newFakeUpstream(t)
	const client = "192.0.2.50"
	s := newTestServer(t, f, client, func(o *Options) { o.EnableUpdate = true })
	expect(t, s, client, dns.TypeA, "update.wifiradiofrontier.com.", "NOERROR", "203.0.113.5")
	expect(t, s, client, dns.TypeA, "hama.wifiradiofrontier.com.", "NOERROR", "192.0.2.1")
}

func TestAllowedClients(t *testing.T) {
	f := newFakeUpstream(t)
	const radio, other = "hama.wifiradiofrontier.com.", "stream.example.com."
	listed := newTestServer(t, f, "203.0.113.7, 2001:db8:1::/48", nil)
	for _, client := range []string{"203.0.113.7", "2001:db8:1::5"} {
		expect(t, listed, client, dns.TypeA, radio, "NOERROR", "192.0.2.1")
		expect(t, listed, client, dns.TypeA, other, "NOERROR", "198.51.100.1")
	}
	for _, client := range []string{"203.0.113.8", "192.168.1.5", "172.17.0.1", "127.0.0.1", "2001:db8:2::5", "::1", "::ffff:203.0.113.8"} {
		expect(t, listed, client, dns.TypeA, radio, "REFUSED")
		expect(t, listed, client, dns.TypeA, other, "REFUSED")
	}

	all := newTestServer(t, f, "all", nil)
	for _, client := range []string{"192.168.1.5", "10.0.0.1", "127.0.0.1", "fd00::5", "fe80::5"} {
		expect(t, all, client, dns.TypeA, radio, "NOERROR", "192.0.2.1")
		expect(t, all, client, dns.TypeA, other, "NOERROR", "198.51.100.1")
	}
	// no open resolver on the internet
	for _, client := range []string{"203.0.113.7", "2001:db8:1::5", "100.64.0.1"} {
		expect(t, all, client, dns.TypeA, radio, "NOERROR", "192.0.2.1")
		expect(t, all, client, dns.TypeA, other, "REFUSED")
	}
}

func TestForward(t *testing.T) {
	f := newFakeUpstream(t)
	const client = "192.0.2.50"
	s := newTestServer(t, f, client, nil)
	expect(t, s, client, dns.TypeMX, "example.com.", "NOERROR", "10 mail.example.com.")
	expect(t, s, client, dns.TypeA, "missing.example.com.", "NXDOMAIN")
	expect(t, s, client, dns.TypeA, "fake.example.com.", "SERVFAIL")
	f.down.Store(true)
	expect(t, s, client, dns.TypeA, "stream.example.com.", "SERVFAIL")
}

func TestForwardAsksAgain(t *testing.T) {
	t.Parallel() // it waits for upstreamTimeout
	f := newFakeUpstream(t)
	const client = "192.0.2.50"
	s := newTestServer(t, f, client, nil)
	expect(t, s, client, dns.TypeA, "lost.example.com.", "NOERROR")
	if n := f.count("A lost.example.com."); n != 2 {
		t.Errorf("the upstream was asked %d times, want 2", n)
	}
}

func TestOtherOpcodes(t *testing.T) {
	s := newTestServer(t, newFakeUpstream(t), "all", nil)
	req := new(dns.Msg)
	req.SetNotify("example.com.")
	if resp := s.answer(context.Background(), netip.MustParseAddr("127.0.0.1"), false, req); resp.Rcode != dns.RcodeNotImplemented {
		t.Errorf("NOTIFY: %s", dns.RcodeToString[resp.Rcode])
	}
}

// start serves s on a free loopback port and returns its address.
func start(t *testing.T, s *Server) string {
	t.Helper()
	if err := s.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.Shutdown(ctx)
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve after Shutdown = %v, want nil", err)
			}
		case <-ctx.Done():
			t.Error("Serve did not end after Shutdown")
		}
	})
	return s.Addr().String()
}

func TestNetwork(t *testing.T) {
	addr := start(t, newTestServer(t, newFakeUpstream(t), "127.0.0.1", nil))
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			network := []string{"udp", "tcp"}[i%2]
			req := new(dns.Msg)
			req.SetQuestion("big.example.com.", dns.TypeA)
			resp, _, err := (&dns.Client{Net: network}).Exchange(req, addr)
			if err != nil {
				t.Errorf("%s: %v", network, err)
				return
			}
			// over UDP without EDNS, only a part fits into 512 bytes
			if isUDP := network == "udp"; resp.Truncated != isUDP || isUDP && len(resp.Answer) < 20 || !isUDP && len(resp.Answer) != 100 {
				t.Errorf("%s: %d records, truncated %v", network, len(resp.Answer), resp.Truncated)
			}
		})
	}
	wg.Wait()

	req := new(dns.Msg)
	req.SetQuestion("big.example.com.", dns.TypeA)
	req.SetEdns0(4096, false)
	resp, err := dns.Exchange(req, addr)
	if err != nil || resp.Truncated || len(resp.Answer) != 100 {
		t.Errorf("with EDNS: %v, %v", err, resp)
	}
}

// TestGarbage sends packets that are no queries; the server must go on.
func TestGarbage(t *testing.T) {
	addr := start(t, newTestServer(t, newFakeUpstream(t), "127.0.0.1", nil))
	conn, err := net.Dial("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	header := []byte{0, 1, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	for _, packet := range [][]byte{{}, {1}, header, append(slices.Clone(header), 0xc0, 0x0c, 0, 1, 0, 1), make([]byte, 1232)} {
		conn.Write(packet)
	}
	req := new(dns.Msg)
	req.SetQuestion("hama.wifiradiofrontier.com.", dns.TypeA)
	resp, err := dns.Exchange(req, addr)
	if err != nil || len(resp.Answer) != 1 {
		t.Errorf("after the garbage: %v, %v", err, resp)
	}
}

func TestShutdownBeforeServe(t *testing.T) {
	s := newTestServer(t, newFakeUpstream(t), "all", nil)
	if err := s.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	s.Shutdown(context.Background())
	if err := s.Serve(); err != nil {
		t.Errorf("Serve = %v, want nil", err)
	}
}

func TestServeEndsWhenAListenerFails(t *testing.T) {
	s := newTestServer(t, newFakeUpstream(t), "all", nil)
	if err := s.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	s.udp.PacketConn.Close()
	done := make(chan error, 1)
	go func() { done <- s.Serve() }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("Serve = nil, want the error of the listener")
		}
	case <-time.After(5 * time.Second):
		t.Error("Serve did not end")
	}
}

func TestListenAddressInUse(t *testing.T) {
	f := newFakeUpstream(t)
	if err := newTestServer(t, f, "all", nil).Listen(f.addr); err == nil {
		t.Error("an address in use was accepted")
	}
}

func TestUpstreamIsThisServer(t *testing.T) {
	own := "127.0.0.1"
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && !p.Addr().IsLoopback() {
				own = p.Addr().String()
			}
		}
	}
	tests := []struct {
		listen, upstream string
		want             bool
	}{
		{"0.0.0.0:53", "127.0.0.1:53", true},
		{"[::]:53", own + ":53", true},
		{"[::]:53", "192.0.2.53:53", false},
		{"[::]:5353", own + ":53", false},
		{"192.0.2.53:53", "192.0.2.53:53", true},
		// systemd-resolved next to this server
		{"192.0.2.53:53", "127.0.0.53:53", false},
	}
	for _, tt := range tests {
		up, err := newUpstream(tt.upstream)
		if err != nil {
			t.Fatal(err)
		}
		if got := up.isListener(net.UDPAddrFromAddrPort(netip.MustParseAddrPort(tt.listen))); got != tt.want {
			t.Errorf("listening on %s with the upstream %s: %v, want %v", tt.listen, tt.upstream, got, tt.want)
		}
	}

	// the whole way: a free port, which is then its own upstream
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := pc.LocalAddr().String()
	pc.Close()
	s := newTestServer(t, &fakeUpstream{addr: addr}, "all", nil)
	if err := s.Listen(addr); err == nil || !strings.Contains(err.Error(), "DNS_UPSTREAM") {
		t.Errorf("Listen = %v, want an error about DNS_UPSTREAM", err)
	}
}

func TestSettings(t *testing.T) {
	filter, err := access.NewResolver(time.Minute).Filter("all")
	if err != nil {
		t.Fatal(err)
	}
	valid := Options{Filter: filter, RadioAddr: "radio.example.org, ::1", Upstream: "8.8.8.8", TimeServer: "ntp0.fau.de"}
	for upstream, want := range map[string]string{"8.8.8.8": "8.8.8.8:53", "2001:db8::1": "[2001:db8::1]:53", " 192.0.2.1:5353": "192.0.2.1:5353", "[2001:db8::1]:54": "[2001:db8::1]:54"} {
		o := valid
		o.Upstream = upstream
		if s, err := New(o); err != nil || s.upstream.addr.String() != want {
			t.Errorf("upstream %q: %v, want %s", upstream, err, want)
		}
	}
	for _, upstream := range []string{"", "dns.google", "8.8.8.8:0", "8.8.8", "8.8.8.8, 1.1.1.1"} {
		o := valid
		o.Upstream = upstream
		if _, err := New(o); err == nil || !strings.HasPrefix(err.Error(), "DNS_UPSTREAM") {
			t.Errorf("upstream %q: error %v", upstream, err)
		}
	}
	for _, addr := range []string{"", ",", "192.0.2", "192.0.2.1:80", "0.0.0.0", "http://radio.example.org", "radio.example.org:80",
		"radio..example.org", "hama.wifiradiofrontier.com", "InternetRadioFrontier.com"} {
		o := valid
		o.RadioAddr = addr
		if _, err := New(o); err == nil || !strings.HasPrefix(err.Error(), "DNS_RADIO_ADDR") {
			t.Errorf("radio address %q: error %v", addr, err)
		}
		o = valid
		o.TimeServer = addr
		if _, err := New(o); err == nil || !strings.HasPrefix(err.Error(), "DNS_TIME_SERVER") {
			t.Errorf("time server %q: error %v", addr, err)
		}
	}
}
