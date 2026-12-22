package forum

import (
	"context"
	"errors"
	"io"
	"net"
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

// One picture that nobody may see is not a block, but a forum that refuses
// everything is.
func TestForbiddenFiles(t *testing.T) {
	const (
		onForum   = "https://geekhack.org/old/pic.png"
		elsewhere = "https://images.example.com/pic.png"
		png       = "\x89PNG\r\n\x1a\nrest"
	)
	forbidden, picture := reply{status: 403}, reply{status: 200, body: png}
	challenge := reply{status: 403, body: "<html><head><title>Just a moment...</title></head></html>"}
	mitigated := reply{status: 403, header: map[string]string{"Cf-Mitigated": "challenge"}}
	for name, c := range map[string]struct {
		urls    []string
		replies []reply
		blocked bool // whether the last file means a block
	}{
		"one":              {[]string{onForum}, []reply{forbidden}, false},
		"two in a row":     {[]string{onForum, onForum}, []reply{forbidden, forbidden}, true},
		"one in between":   {[]string{onForum, onForum, onForum}, []reply{forbidden, picture, forbidden}, false},
		"missing between":  {[]string{onForum, onForum, onForum}, []reply{forbidden, {status: 404}, forbidden}, false},
		"another server":   {[]string{onForum, elsewhere, onForum}, []reply{forbidden, picture, forbidden}, true},
		"not on the forum": {[]string{elsewhere, elsewhere, elsewhere}, []reply{forbidden, forbidden, forbidden}, false},
		"challenge page":   {[]string{onForum}, []reply{challenge}, true},
		"challenge header": {[]string{onForum}, []reply{mitigated}, true},
	} {
		var slept []time.Duration
		client := newClient(&fake{replies: c.replies}, &slept)
		for i, u := range c.urls {
			_, err := client.Download(context.Background(), u, filepath.Join(t.TempDir(), "f"), true)
			last := i == len(c.urls)-1
			if errors.Is(err, parse.ErrBlocked) != (last && c.blocked) {
				t.Errorf("%s: file %d: %v", name, i+1, err)
			}
		}
	}
}

// answers builds a client whose servers behave as given, by host name.
func answers(attempts *int, behaviour map[string]func(*http.Request) (*http.Response, error)) *Client {
	return New(Options{
		Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			*attempts++
			return behaviour[r.URL.Hostname()](r)
		}),
		Sleep: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	})
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func respond(status int, body string) func(*http.Request) (*http.Response, error) {
	return func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
}

func TestServersThatDoNotAnswerAreSkipped(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\nrest"
	attempts := 0
	behaviour := map[string]func(*http.Request) (*http.Response, error){
		"gone.test": func(*http.Request) (*http.Response, error) {
			return nil, &net.DNSError{Err: "no such host", Name: "gone.test", IsNotFound: true}
		},
		"slow.test":   func(*http.Request) (*http.Response, error) { return nil, errors.New("timeout") },
		"broken.test": respond(522, ""),
		"empty.test":  respond(404, ""),
		"fine.test":   respond(200, png),
	}
	c := answers(&attempts, behaviour)
	download := func(host string) error {
		_, err := c.Download(context.Background(), "https://"+host+"/a.png", filepath.Join(t.TempDir(), "f"), true)
		return err
	}
	for host, want := range map[string]int{
		"gone.test":   maxFailures,                     // no such name: trying again is pointless
		"slow.test":   maxFailures * (fileRetries + 1), // every file is tried again
		"broken.test": maxFailures * (fileRetries + 1),
		"empty.test":  20, // it answers, only the files are missing
		"fine.test":   20,
	} {
		attempts = 0
		for range 20 {
			if err := download(host); (err == nil) != (host == "fine.test") {
				t.Errorf("%s: %v", host, err)
			}
		}
		if attempts != want {
			t.Errorf("%s: %d attempts, want %d", host, attempts, want)
		}
	}
	if err := download("slow.test"); err == nil || !strings.Contains(err.Error(), "skipped") {
		t.Errorf("err = %v", err)
	}

	// Only failures in a row count.
	c = answers(&attempts, behaviour)
	for range 5 {
		for range maxFailures - 1 {
			behaviour["slow.test"] = respond(503, "")
			download("slow.test")
		}
		behaviour["slow.test"] = respond(200, png)
		if err := download("slow.test"); err != nil {
			t.Fatal(err)
		}
	}
}

// An interruption says nothing about the server.
func TestInterruptionIsNotAServerFailure(t *testing.T) {
	attempts := 0
	c := answers(&attempts, map[string]func(*http.Request) (*http.Response, error){
		"a.test": func(*http.Request) (*http.Response, error) { return nil, errors.New("closed") }})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range maxFailures + 1 {
		if _, err := c.Download(ctx, "https://a.test/a.png", filepath.Join(t.TempDir(), "f"), true); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
	}
}
