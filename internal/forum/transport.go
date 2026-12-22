package forum

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

// throttle spaces the requests to each server and identifies the program. It
// sits below the HTTP client so that redirects are limited too.
type throttle struct {
	next      http.RoundTripper
	userAgent string
	sleep     func(context.Context, time.Duration) error
	last      map[string]time.Time // requests are sequential, so no lock
}

func (t *throttle) RoundTrip(req *http.Request) (*http.Response, error) {
	server := serverOf(req.URL)
	if last, ok := t.last[server]; ok {
		if wait := defaultInterval - time.Since(last); wait > 0 {
			if err := t.sleep(req.Context(), wait); err != nil {
				return nil, err
			}
		}
	}
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", t.userAgent)
	res, err := t.next.RoundTrip(req)
	t.last[server] = time.Now()
	return res, err
}

var errPrivateAddress = errors.New("refusing to connect to a private network address")

// guard sends requests directly or through the proxy the user has set up, and
// refuses private addresses: image links come from forum members and must not
// reach into the user's own network.
type guard struct {
	proxy   func(*http.Request) (*url.URL, error)
	direct  *http.Transport // only connects to public addresses
	proxied *http.Transport // connects to the proxy, which is often local
}

func publicTransport(proxy func(*http.Request) (*url.URL, error)) http.RoundTripper {
	direct := http.DefaultTransport.(*http.Transport).Clone()
	direct.ResponseHeaderTimeout = 30 * time.Second
	proxied := direct.Clone()
	proxied.Proxy = proxy

	direct.Proxy = nil
	dialer := &net.Dialer{
		Timeout: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			addr, err := netip.ParseAddrPort(address)
			if err != nil || !isPublic(addr.Addr()) {
				return errPrivateAddress
			}
			return nil
		},
	}
	direct.DialContext = dialer.DialContext
	return &guard{proxy: proxy, direct: direct, proxied: proxied}
}

func (g *guard) RoundTrip(req *http.Request) (*http.Response, error) {
	proxy, err := g.proxy(req)
	if err != nil {
		return nil, err
	}
	if proxy == nil {
		return g.direct.RoundTrip(req)
	}
	// The proxy looks up names, so only plain addresses can be checked here.
	if addr, err := netip.ParseAddr(req.URL.Hostname()); err == nil && !isPublic(addr) {
		return nil, errPrivateAddress
	}
	return g.proxied.RoundTrip(req)
}

// notPublic lists what netip does not consider private: "this network",
// addresses of carriers and VPNs such as Tailscale, reserved ones, and local
// IPv6 ones. 198.18.0.0/15 is left out because some VPN programs answer with it
// for every server.
var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("fec0::/10"),
}

// IPv6 addresses that stand for the IPv4 one they contain.
var (
	nat64 = netip.MustParsePrefix("64:ff9b::/96")
	sixTo = netip.MustParsePrefix("2002::/16")
)

func isPublic(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	switch bytes := a.As16(); {
	case nat64.Contains(a):
		a = netip.AddrFrom4([4]byte(bytes[12:16]))
	case sixTo.Contains(a):
		a = netip.AddrFrom4([4]byte(bytes[2:6]))
	}
	for _, prefix := range notPublic {
		if prefix.Contains(a) {
			return false
		}
	}
	return a.IsGlobalUnicast() && !a.IsPrivate()
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
