package emulator

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"time"
)

const (
	// maxBody is how much of a response body is kept for display and parsing.
	maxBody = 2 << 20
	// maxRedirects is how many redirects are followed, as the radios do.
	maxRedirects = 10
	// userAgent identifies the emulator. The radios' own User-Agent is not known for the XML radio.
	userAgent = "KIMB-technologies/Radio-API/emulator"
)

// Exchange is one request the emulator sent and the answer it got.
type Exchange struct {
	Method      string
	URL         string      // the URL as the radio asks for it
	Host        string      // the Host header sent
	Dialed      string      // the address the connection went to
	Sent        http.Header // the headers the emulator sent
	Status      int         // 0 if there was no answer
	StatusText  string
	FinalURL    string   // the URL after redirects
	Redirects   []string // the URLs followed, in order
	Received    http.Header
	Body        string // the body, cut at maxBody
	BodyCut     bool
	BodySkipped bool // true when the body was not read (media checks)
	Took        time.Duration
	Err         error
	Note        string // e.g. "HEAD refused, GET used"
}

// Client sends requests the way a radio does: no compression, no cookies, no cache, and every name
// connected as the target says.
type Client struct {
	target Target
	http   *http.Client
}

// NewClient returns a client for target.
func NewClient(target Target) *Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	resolver := newResolver(target.Addr)
	tr := &http.Transport{
		DisableCompression:  true,
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: 15 * time.Second,
		// the radios do not check certificates, so neither does the emulator
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			switch target.Mode {
			case ModeIP:
				if IsRadioHost(host) {
					return dialer.DialContext(ctx, network, target.Addr)
				}
			case ModeDNS:
				ip, err := resolveIPv4(ctx, resolver, host)
				if err != nil {
					return nil, err
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip, port))
			}
			return dialer.DialContext(ctx, network, addr)
		},
	}
	return &Client{target: target, http: &http.Client{Transport: tr, Timeout: 60 * time.Second}}
}

// newResolver returns a resolver that asks only the DNS server at addr (ip:port), as the radio's DNS does.
// It is the Go resolver, which uses the dialer on every platform, Windows included.
func newResolver(addr string) *net.Resolver {
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		},
	}
}

// resolveIPv4 looks up the IPv4 address of host through the emulator's resolver.
func resolveIPv4(ctx context.Context, r *net.Resolver, host string) (string, error) {
	if ip := net.ParseIP(host); ip != nil {
		return host, nil
	}
	addrs, err := r.LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return "", fmt.Errorf("DNS lookup of %s failed: %w", host, err)
	}
	if len(addrs) == 0 {
		return "", fmt.Errorf("DNS lookup of %s returned no IPv4 address", host)
	}
	return addrs[0].String(), nil
}

// Do sends one request and returns the exchange. With readBody false the body is not read (media checks).
// The headers are added to the emulator's defaults.
func (c *Client) Do(ctx context.Context, method, rawURL string, header http.Header, readBody bool) Exchange {
	ex := Exchange{Method: method, URL: rawURL, Sent: http.Header{}, BodySkipped: !readBody}
	ex.Sent.Set("User-Agent", userAgent)
	for k, v := range header {
		ex.Sent[k] = v
	}

	var dialed string
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			dialed = info.Conn.RemoteAddr().String()
		},
	})
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		ex.Err = err
		return ex
	}
	req.Header = ex.Sent.Clone()
	ex.Host = req.Host

	// a copy of the client, so the redirect record belongs to this request only
	hc := *c.http
	var hops []string
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		hops = append(hops, req.URL.String())
		if len(via) >= maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		return nil
	}

	start := time.Now()
	resp, err := hc.Do(req)
	ex.Took = time.Since(start)
	ex.Dialed = dialed
	ex.Redirects = hops
	if err != nil {
		ex.Err = err
		return ex
	}
	defer resp.Body.Close()

	ex.Status = resp.StatusCode
	ex.StatusText = resp.Status
	ex.Received = resp.Header.Clone()
	ex.FinalURL = resp.Request.URL.String()
	if readBody {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
		if err != nil {
			ex.Err = err
		}
		if len(raw) > maxBody {
			raw = raw[:maxBody]
			ex.BodyCut = true
		}
		ex.Body = string(raw)
	}
	return ex
}
