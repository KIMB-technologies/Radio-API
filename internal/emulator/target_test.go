package emulator

import "testing"

func TestParseTarget(t *testing.T) {
	tests := []struct {
		name, arg, radio string
		mode             Mode
		kind             Radio
		host, base, addr string
		wantErr          bool
	}{
		{name: "IP URL uses the radio name", arg: "http://127.0.0.1:8080", mode: ModeIP, kind: RadioXML,
			host: XMLHost, base: "http://" + XMLHost, addr: "127.0.0.1:8080"},
		{name: "IP URL without port uses 80", arg: "http://10.0.0.2", mode: ModeIP, kind: RadioXML,
			host: XMLHost, base: "http://" + XMLHost, addr: "10.0.0.2:80"},
		{name: "IP URL https is JSON on 443", arg: "https://192.168.1.5", mode: ModeIP, kind: RadioJSON,
			host: JSONHost, base: "https://" + JSONHost, addr: "192.168.1.5:443"},
		{name: "host name is sent as given", arg: "http://my-radio.com:8080", mode: ModeName, kind: RadioXML,
			host: "my-radio.com:8080", base: "http://my-radio.com:8080"},
		{name: "host name https", arg: "https://my-radio.com", mode: ModeName, kind: RadioJSON,
			host: "my-radio.com", base: "https://my-radio.com"},
		{name: "bare IP is a DNS server", arg: "192.168.1.1", mode: ModeDNS, kind: RadioXML,
			host: XMLHost, base: "http://" + XMLHost, addr: "192.168.1.1:53"},
		{name: "DNS server with port", arg: "192.168.1.1:5353", mode: ModeDNS, kind: RadioXML,
			host: XMLHost, base: "http://" + XMLHost, addr: "192.168.1.1:5353"},
		{name: "DNS server for the JSON radio", arg: "192.168.1.1", radio: "json", mode: ModeDNS, kind: RadioJSON,
			host: JSONHost, base: "https://" + JSONHost, addr: "192.168.1.1:53"},
		{name: "radio flag matching the scheme", arg: "http://my-radio.com", radio: "xml", mode: ModeName, kind: RadioXML,
			host: "my-radio.com", base: "http://my-radio.com"},
		{name: "radio flag against the scheme", arg: "http://my-radio.com", radio: "json", wantErr: true},
		{name: "host name is not a DNS server", arg: "my-radio.com", wantErr: true},
		{name: "other scheme", arg: "ftp://10.0.0.1", wantErr: true},
		{name: "no host", arg: "http://", wantErr: true},
		{name: "unknown radio flag", arg: "10.0.0.1", radio: "tv", wantErr: true},
		{name: "empty", arg: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseTarget(tt.arg, tt.radio)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("want an error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Mode != tt.mode || got.Radio != tt.kind || got.Host != tt.host || got.Base != tt.base || got.Addr != tt.addr {
				t.Errorf("got mode %v radio %v host %q base %q addr %q; want mode %v radio %v host %q base %q addr %q",
					got.Mode, got.Radio, got.Host, got.Base, got.Addr, tt.mode, tt.kind, tt.host, tt.base, tt.addr)
			}
		})
	}
}

func TestIsRadioHost(t *testing.T) {
	for host, want := range map[string]bool{
		"hama.wifiradiofrontier.com":      true,
		"airable.WIFIRADIOFRONTIER.com":   true,
		"wifiradiofrontier.com":           true,
		"www.internetradiofrontier.com":   true,
		"notwifiradiofrontier.com":        false,
		"wifiradiofrontier.com.evil.test": false,
		"my-radio.com":                    false,
	} {
		if got := IsRadioHost(host); got != want {
			t.Errorf("IsRadioHost(%q) = %v, want %v", host, got, want)
		}
	}
}
