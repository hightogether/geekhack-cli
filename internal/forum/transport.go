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
	server := req.URL.Hostname()
	if isForum(server) {
		server = "geekhack.org"
	}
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

// publicTransport refuses local addresses: image links come from forum members
// and must not reach into the user's own network.
func publicTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	probe := &http.Request{URL: &url.URL{Scheme: "https", Host: "geekhack.org"}}
	if proxy, _ := http.ProxyFromEnvironment(probe); proxy != nil {
		return transport // the proxy, often local, does the connecting
	}
	dialer := &net.Dialer{
		Timeout: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			addr, err := netip.ParseAddrPort(address)
			if err != nil || !isPublic(addr.Addr().Unmap()) {
				return errPrivateAddress
			}
			return nil
		},
	}
	transport.DialContext = dialer.DialContext
	return transport
}

func isPublic(a netip.Addr) bool {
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
