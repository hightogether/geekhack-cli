package forum

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
)

func TestPrivateAddresses(t *testing.T) {
	for address, public := range map[string]bool{
		"127.0.0.1": false, "10.0.0.1": false, "192.168.1.1": false, "169.254.1.1": false, "0.0.0.0": false, "0.1.2.3": false,
		"::1": false, "fd00::1": false, "fe80::1": false, "fec0::1": false,
		"100.64.0.1": false, "100.127.255.254": false, // carriers and VPNs such as Tailscale
		"64:ff9b::c0a8:101": false, "64:ff9b::7f00:1": false, "2002:c0a8:101::1": false, "64:ff9b:1::1": false, // private IPv4 inside
		"1.1.1.1": true, "100.63.0.1": true, "100.128.0.1": true, "2606:4700::1": true,
		"64:ff9b::101:101": true, "2002:101:101::1": true, // how IPv6-only networks reach IPv4 servers
		"198.18.0.5": true, // stands for any server behind some VPN programs
	} {
		if isPublic(netip.MustParseAddr(address)) != public {
			t.Errorf("%s: public = %v", address, !public)
		}
	}
}

// server is a local server, which stands for one in the user's network or for
// a proxy. It counts the requests it gets.
func server(t *testing.T) (address *url.URL, hits *int) {
	t.Helper()
	hits = new(int)
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { *hits++ }))
	t.Cleanup(s.Close)
	address, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	return address, hits
}

func TestProxies(t *testing.T) {
	proxy, throughProxy := server(t)
	private, direct := server(t)
	// As when only HTTP_PROXY or only HTTPS_PROXY is set, and never for this
	// computer, like http.ProxyFromEnvironment.
	only := func(scheme string) func(*http.Request) (*url.URL, error) {
		return func(r *http.Request) (*url.URL, error) {
			if r.URL.Scheme != scheme || r.URL.Hostname() == "127.0.0.1" {
				return nil, nil
			}
			return proxy, nil
		}
	}
	for name, c := range map[string]struct {
		scheme, address string
		refused         bool
	}{
		"local HTTP proxy":                 {"http", "http://img.test/a.png", false},
		"private address, HTTP proxy":      {"http", "http://192.168.1.1/a.png", true},
		"this computer, HTTP proxy":        {"http", private.String(), true},
		"this computer, only HTTPS proxy":  {"https", private.String(), true},
		"port of the proxy, without proxy": {"https", proxy.String(), true},
	} {
		*throughProxy = 0
		req, err := http.NewRequest(http.MethodGet, c.address, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := publicTransport(only(c.scheme)).RoundTrip(req)
		if err == nil {
			res.Body.Close()
		}
		if errors.Is(err, errPrivateAddress) != c.refused || (*throughProxy == 0) != c.refused {
			t.Errorf("%s: %d requests through the proxy, err = %v", name, *throughProxy, err)
		}
	}
	if *direct != 0 {
		t.Error("a private server was reached")
	}
}
