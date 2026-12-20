package emulator

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

// startDNS starts a DNS server on localhost that answers every A query for wifiradiofrontier.com with
// answer, and every other name with NXDOMAIN. It returns its address.
func startDNS(t *testing.T, answer netip.Addr) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var p dnsmessage.Parser
			h, err := p.Start(buf[:n])
			if err != nil {
				continue
			}
			q, err := p.Question()
			if err != nil {
				continue
			}
			resp := dnsmessage.Message{
				Header:    dnsmessage.Header{ID: h.ID, Response: true, Authoritative: true},
				Questions: []dnsmessage.Question{q},
			}
			if q.Type == dnsmessage.TypeA && strings.HasSuffix(q.Name.String(), "wifiradiofrontier.com.") {
				resp.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
					Body:   &dnsmessage.AResource{A: answer.As4()},
				}}
			} else {
				resp.Header.RCode = dnsmessage.RCodeNameError
			}
			out, err := resp.Pack()
			if err == nil {
				conn.WriteTo(out, addr)
			}
		}
	}()
	return conn.LocalAddr().String()
}

// The DNS mode resolves the radio names through the given server only, as the radio's own DNS does.
func TestResolverUsesGivenDNSServer(t *testing.T) {
	addr := startDNS(t, netip.MustParseAddr("10.20.30.40"))
	r := newResolver(addr)

	got, err := resolveIPv4(context.Background(), r, XMLHost)
	if err != nil || got != "10.20.30.40" {
		t.Fatalf("resolve %s: %q, %v", XMLHost, got, err)
	}
	if _, err := resolveIPv4(context.Background(), r, "unknown.example.org"); err == nil {
		t.Fatal("want an error for a name the DNS server does not answer")
	}
	if ip, err := resolveIPv4(context.Background(), r, "192.0.2.7"); err != nil || ip != "192.0.2.7" {
		t.Fatalf("an IP is returned as it is: %q, %v", ip, err)
	}
}
