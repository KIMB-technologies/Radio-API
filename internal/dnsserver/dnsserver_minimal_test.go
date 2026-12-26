//go:build minimal

package dnsserver

import "testing"

func TestMinimalBuildHasNoDNSServer(t *testing.T) {
	if _, err := New(Options{RadioAddr: "192.0.2.1", Upstream: "8.8.8.8", TimeServer: "ntp0.fau.de"}); err == nil {
		t.Error("the minimal build accepted LISTEN_ADDR_DNS")
	}
}
