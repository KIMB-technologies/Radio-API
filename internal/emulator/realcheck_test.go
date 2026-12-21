package emulator

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

// fakeResolve answers from a table: addr "" is the system resolver, googleDNS is 8.8.8.8, any other addr
// is a DNS server of the test. It records the addresses it was asked.
func fakeResolve(answers map[string]string, asked *[]string) resolveFn {
	return func(_ context.Context, addr, name string) (string, error) {
		*asked = append(*asked, addr)
		ip, ok := answers[addr]
		if !ok {
			return "", errors.New("no answer for " + name)
		}
		return ip, nil
	}
}

func TestCheckRealDNSServerSameAsGoogle(t *testing.T) {
	tg, err := ParseTarget("192.168.1.1", "")
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	res, err := checkReal(context.Background(), tg, fakeResolve(map[string]string{
		"192.168.1.1:53": "203.0.113.5",
		googleDNS:        "203.0.113.5",
	}, &asked))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Real || res.IP != "203.0.113.5" || res.Name != XMLHost {
		t.Fatalf("got %+v, want the real server %s at 203.0.113.5", res, XMLHost)
	}
}

func TestCheckRealDNSServerDifferentFromGoogle(t *testing.T) {
	tg, _ := ParseTarget("192.168.1.1", "json")
	var asked []string
	res, err := checkReal(context.Background(), tg, fakeResolve(map[string]string{
		"192.168.1.1:53": "203.0.113.5",
		googleDNS:        "198.51.100.7",
	}, &asked))
	if err != nil {
		t.Fatal(err)
	}
	if res.Real {
		t.Fatalf("a different address from 8.8.8.8 is not the real server: %+v", res)
	}
	if res.Name != JSONHost {
		t.Fatalf("the JSON radio's name is %s, got %s", JSONHost, res.Name)
	}
}

func TestCheckRealPrivateAddressSkipsGoogle(t *testing.T) {
	// a DNS server of the test network answers with a private address: no question to 8.8.8.8
	tg, _ := ParseTarget("127.0.0.1:5353", "")
	var asked []string
	res, err := checkReal(context.Background(), tg, fakeResolve(map[string]string{
		"127.0.0.1:5353": "10.0.0.7",
	}, &asked))
	if err != nil {
		t.Fatal(err)
	}
	if res.Real || res.IP != "10.0.0.7" {
		t.Fatalf("got %+v, want not real at 10.0.0.7", res)
	}
	if len(asked) != 1 {
		t.Fatalf("only the DNS server of the target may be asked, asked %v", asked)
	}
}

func TestCheckRealURLWithPublicIP(t *testing.T) {
	tg, _ := ParseTarget("https://203.0.113.5", "")
	var asked []string
	res, err := checkReal(context.Background(), tg, fakeResolve(map[string]string{
		googleDNS: "203.0.113.5",
	}, &asked))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Real || res.Name != JSONHost {
		t.Fatalf("a public IP that 8.8.8.8 gives for the radio name is the real server: %+v", res)
	}
	if len(asked) != 1 || asked[0] != googleDNS {
		t.Fatalf("the IP mode asks only 8.8.8.8, asked %v", asked)
	}
}

func TestCheckRealURLWithLocalIP(t *testing.T) {
	tg, _ := ParseTarget("http://127.0.0.1:8080", "")
	var asked []string
	res, err := checkReal(context.Background(), tg, fakeResolve(nil, &asked))
	if err != nil {
		t.Fatal(err)
	}
	if res.Real || res.IP != "127.0.0.1" || len(asked) != 0 {
		t.Fatalf("a local server is not the real one, and 8.8.8.8 is not asked: %+v, asked %v", res, asked)
	}
}

func TestCheckRealNameUsesSystemResolver(t *testing.T) {
	tg, _ := ParseTarget("https://airable.wifiradiofrontier.com:8443", "")
	var asked []string
	res, err := checkReal(context.Background(), tg, fakeResolve(map[string]string{
		"":        "203.0.113.9",
		googleDNS: "203.0.113.9",
	}, &asked))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Real || res.Name != JSONHost {
		t.Fatalf("a name that resolves to the real address is the real server: %+v", res)
	}
}

// A server of the user's own domain resolves to a public address, and 8.8.8.8 gives the same address. It is
// not a radio name, so it is not the real service, and nothing is asked for it.
func TestCheckRealOwnNameIsNotTheRealServer(t *testing.T) {
	tg, _ := ParseTarget("https://radio.example.org:8443", "")
	var asked []string
	res, err := checkReal(context.Background(), tg, fakeResolve(map[string]string{
		"":        "203.0.113.5",
		googleDNS: "203.0.113.5",
	}, &asked))
	if err != nil {
		t.Fatal(err)
	}
	if res.Real {
		t.Fatalf("a name that is not a radio name is not the real server: %+v", res)
	}
	if len(asked) != 0 {
		t.Fatalf("no DNS question for a name that is not a radio name, asked %v", asked)
	}
}

func TestCheckRealGoogleUnreachable(t *testing.T) {
	tg, _ := ParseTarget("192.168.1.1", "")
	var asked []string
	_, err := checkReal(context.Background(), tg, fakeResolve(map[string]string{
		"192.168.1.1:53": "203.0.113.5",
	}, &asked))
	if err == nil {
		t.Fatal("without an answer from 8.8.8.8 the check must report that it could not decide")
	}
}

func TestIsPublic(t *testing.T) {
	for _, tc := range []struct {
		ip   string
		want bool
	}{
		{"203.0.113.5", true},
		{"2001:4860:4860::8888", true},
		{"192.168.1.1", false},
		{"10.1.2.3", false},
		{"127.0.0.1", false},
		{"::1", false},
		{"169.254.1.1", false},
		{"0.0.0.0", false},
	} {
		if got := isPublic(netip.MustParseAddr(tc.ip)); got != tc.want {
			t.Errorf("isPublic(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}
