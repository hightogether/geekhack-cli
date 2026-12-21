package forum

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hightogether/geekhack-cli/internal/parse"
)

// fake answers requests from a queue, so tests never use the network.
type fake struct {
	replies []reply
	agents  []string
}

type reply struct {
	status int
	body   string
	header map[string]string
}

func (f *fake) RoundTrip(req *http.Request) (*http.Response, error) {
	f.agents = append(f.agents, req.UserAgent())
	r := f.replies[0]
	f.replies = f.replies[1:]
	h := http.Header{}
	for k, v := range r.header {
		h.Set(k, v)
	}
	return &http.Response{StatusCode: r.status, Header: h, Body: io.NopCloser(strings.NewReader(r.body)), Request: req}, nil
}

func newClient(f *fake, slept *[]time.Duration) *Client {
	return New(Options{UserAgent: "ghk/test", Transport: f, Sleep: func(_ context.Context, d time.Duration) error {
		*slept = append(*slept, d)
		return nil
	}})
}

const page = "https://geekhack.org/index.php?topic=1.0"

func TestRetriesWithGrowingDelay(t *testing.T) {
	f := &fake{replies: []reply{{status: 503}, {status: 429, header: map[string]string{"Retry-After": "30"}}, {status: 200, body: "ok"}}}
	var slept []time.Duration
	body, err := newClient(f, &slept).Page(context.Background(), page)
	if err != nil || string(body) != "ok" {
		t.Fatalf("%q, %v", body, err)
	}
	var backoff []time.Duration
	for _, d := range slept {
		if d >= 2*time.Second {
			backoff = append(backoff, d)
		}
	}
	if len(backoff) != 2 || backoff[0] != 2*time.Second || backoff[1] != 30*time.Second {
		t.Errorf("backoff = %v", backoff)
	}
	// Every request after the first also waits for the rate limit.
	if len(slept) != 4 {
		t.Errorf("waits = %v", slept)
	}
	if f.agents[0] != "ghk/test" {
		t.Errorf("user agent = %q", f.agents[0])
	}
}

func TestGivesUpAndStopsWhenBlocked(t *testing.T) {
	var slept []time.Duration
	f := &fake{replies: []reply{{status: 500}, {status: 500}, {status: 500}, {status: 500}, {status: 500}}}
	if _, err := newClient(f, &slept).Page(context.Background(), page); !errors.Is(err, ErrNetwork) {
		t.Errorf("err = %v", err)
	}
	f = &fake{replies: []reply{{status: 403}}}
	if _, err := newClient(f, &slept).Page(context.Background(), page); !errors.Is(err, parse.ErrBlocked) {
		t.Errorf("err = %v", err)
	}
}

func TestDownload(t *testing.T) {
	var slept []time.Duration
	dest := filepath.Join(t.TempDir(), "a")
	png := "\x89PNG\r\n\x1a\nrest"
	f := &fake{replies: []reply{{status: 200, body: png}}}
	file, err := newClient(f, &slept).Download(context.Background(), "https://images.example.com/pic.png", dest, true)
	if err != nil || file.ContentType != "image/png" || file.Size != int64(len(png)) || file.Name != "pic.png" {
		t.Fatalf("%+v, %v", file, err)
	}

	f = &fake{replies: []reply{{status: 200, body: "<html>gone</html>"}}}
	missing := filepath.Join(t.TempDir(), "b")
	if _, err := newClient(f, &slept).Download(context.Background(), "https://images.example.com/pic.png", missing, true); err == nil {
		t.Fatal("expected an error for a page served as an image")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Error("failed download left a file behind")
	}
}

func TestPrivateAddresses(t *testing.T) {
	for _, a := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.1.1", "::1"} {
		if isPublic(netip.MustParseAddr(a)) {
			t.Errorf("%s treated as public", a)
		}
	}
}
