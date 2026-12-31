package outbound

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestRefuseLocalAddresses(t *testing.T) {
	blocked := []string{"127.0.0.1:80", "10.1.2.3:443", "192.168.1.1:80", "172.16.0.9:80", "169.254.1.1:80",
		"0.0.0.0:80", "224.0.0.1:80", "[::1]:80", "[fe80::1%en0]:80", "[::ffff:127.0.0.1]:80", "[fc00::1]:80"}
	for _, addr := range blocked {
		if err := refuseLocal("tcp", addr, nil); !errors.Is(err, ErrLocalAddress) {
			t.Errorf("%s: err = %v, want ErrLocalAddress", addr, err)
		}
	}
	for _, addr := range []string{"93.184.216.34:443", "[2606:2800:220:1::1]:443"} {
		if err := refuseLocal("tcp", addr, nil); err != nil {
			t.Errorf("%s: err = %v, want nil", addr, err)
		}
	}
}

func TestIsLocalMatchesPublicOnly(t *testing.T) {
	if isLocal(netip.MustParseAddr("8.8.8.8")) {
		t.Error("8.8.8.8 is not local")
	}
	if !isLocal(netip.MustParseAddr("127.0.0.1")) {
		t.Error("127.0.0.1 is local")
	}
	for _, a := range []string{"0.1.2.3", "100.64.0.1", "100.127.255.254", "192.0.0.8", "198.18.0.1", "198.19.255.1",
		"240.0.0.1", "255.255.255.255", "64:ff9b::a00:1", "64:ff9b:1::1", "2002:a00:1::1", "2001:0:1::1", "::a00:1", "fec0::1", "fc00::1", "fe80::1"} {
		if !isLocal(netip.MustParseAddr(a)) {
			t.Errorf("%s is local", a)
		}
	}
	for _, a := range []string{"100.63.255.255", "100.128.0.1", "192.0.1.1", "198.20.0.1", "223.255.255.1", "2001:4860::8888"} {
		if isLocal(netip.MustParseAddr(a)) {
			t.Errorf("%s is public", a)
		}
	}
}

func TestClientBlocksLocalhostByDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	_, err := Fetch(context.Background(), NewClient(false), http.MethodGet, srv.URL, nil)
	if !errors.Is(err, ErrLocalAddress) {
		t.Fatalf("err = %v, want ErrLocalAddress", err)
	}
}

func TestClientAllowsLocalhostWhenEnabled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	resp, err := Fetch(context.Background(), NewClient(true), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	resp.Body.Close()
}

func TestRedirectToLocalIsBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/x", http.StatusFound)
	}))
	defer srv.Close()

	_, err := Fetch(context.Background(), NewClient(false), http.MethodGet, srv.URL, nil)
	if err == nil {
		t.Fatal("redirect to a local address was followed")
	}
}

func TestFetchRejectsOtherSchemes(t *testing.T) {
	for _, u := range []string{"file:///etc/passwd", "ftp://example.com/x", "gopher://example.com", "not a url ::"} {
		if _, err := Fetch(context.Background(), NewClient(true), http.MethodGet, u, nil); err == nil {
			t.Errorf("%s: no error", u)
		}
	}
}

// TestFetchSendsUserAgent checks that a request names the app, also after a redirect: some hosts refuse the default
// User-Agent of Go.
func TestFetchSendsUserAgent(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("User-Agent"))
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/logo.png", http.StatusFound)
		}
	}))
	defer srv.Close()
	for _, header := range []http.Header{nil, {"Accept": {"image/*"}}} {
		got = nil
		resp, err := Fetch(context.Background(), NewClient(true), http.MethodGet, srv.URL+"/", header)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if len(got) != 2 || got[0] != UserAgent || got[1] != UserAgent {
			t.Errorf("header %v: User-Agents = %q, want %q twice", header, got, UserAgent)
		}
	}
}
