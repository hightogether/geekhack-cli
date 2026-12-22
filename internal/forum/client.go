// Package forum makes the HTTP requests: rate limited, sequential, with retries.
package forum

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/hightogether/geekhack-cli/internal/parse"
)

// ErrNetwork means a request kept failing after every retry.
var ErrNetwork = errors.New("request failed")

const (
	defaultInterval = 1100 * time.Millisecond // at most one request per second per server
	pageRetries     = 4
	fileRetries     = 2
	maxFailures     = 3 // files in a row that a server may fail to deliver
	maxRetryAfter   = 5 * time.Minute
	maxPageSize     = 20 << 20
	maxFileSize     = 100 << 20
)

// Options configures a Client. The zero value of every optional field is safe.
type Options struct {
	UserAgent string
	Log       func(format string, args ...any)
	// Transport and Sleep are replaced by tests.
	Transport http.RoundTripper
	Sleep     func(context.Context, time.Duration) error
}

// Client talks to the forum and to the servers that host post images.
type Client struct {
	http  *http.Client
	log   func(string, ...any)
	sleep func(context.Context, time.Duration) error

	forbidden bool           // the last answer of the forum was a file it refused
	failures  map[string]int // files in a row each server failed to deliver
}

// File describes a finished download.
type File struct {
	ContentType string
	Size        int64
	SHA256      string
	Name        string // as suggested by the server or the address
}

// New builds a Client.
func New(o Options) *Client {
	if o.Log == nil {
		o.Log = func(string, ...any) {}
	}
	if o.Sleep == nil {
		o.Sleep = sleep
	}
	if o.Transport == nil {
		o.Transport = publicTransport(http.ProxyFromEnvironment)
	}
	jar, _ := cookiejar.New(nil) // never fails without options
	return &Client{
		log:      o.Log,
		sleep:    o.Sleep,
		failures: map[string]int{},
		http: &http.Client{
			Jar:       jar,
			Timeout:   5 * time.Minute,
			Transport: &throttle{next: o.Transport, userAgent: o.UserAgent, sleep: o.Sleep, last: map[string]time.Time{}},
		},
	}
}

// Page fetches a forum page.
func (c *Client) Page(ctx context.Context, rawURL string) ([]byte, error) {
	var body []byte
	err := c.get(ctx, rawURL, pageRetries, false, func(res *http.Response) error {
		var err error
		body, err = io.ReadAll(io.LimitReader(res.Body, maxPageSize))
		return err
	})
	return body, err
}

// Download saves the content of rawURL to dest. dest only appears when the
// download is complete. wantImage rejects responses that are not pictures.
//
// Old threads can hold hundreds of pictures of a server that no longer exists,
// so after a few files in a row without an answer the rest are not tried.
func (c *Client) Download(ctx context.Context, rawURL, dest string, wantImage bool) (File, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return File{}, err
	}
	server := serverOf(u)
	if c.failures[server] >= maxFailures {
		return File{}, fmt.Errorf("skipped: %s failed to deliver %d files in a row", server, maxFailures)
	}
	file, err := c.download(ctx, rawURL, dest, wantImage)
	switch {
	case ctx.Err() != nil: // says nothing about the server
	case errors.Is(err, ErrNetwork):
		c.failures[server]++
	default:
		c.failures[server] = 0
	}
	return file, err
}

func (c *Client) download(ctx context.Context, rawURL, dest string, wantImage bool) (File, error) {
	var file File
	part := dest + ".part"
	defer os.Remove(part)
	err := c.get(ctx, rawURL, fileRetries, true, func(res *http.Response) error {
		out, err := os.Create(part)
		if err != nil {
			return &permanentError{err}
		}
		defer out.Close()

		head := make([]byte, 512)
		n, err := io.ReadFull(res.Body, head)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return err
		}
		head = head[:n]
		if err := checkContent(res, head, wantImage); err != nil {
			return &permanentError{err}
		}
		hash := sha256.New()
		size, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(io.MultiReader(bytes.NewReader(head), res.Body), maxFileSize+1))
		if err != nil {
			return err
		}
		if size > maxFileSize {
			return &permanentError{fmt.Errorf("larger than %d MB", maxFileSize>>20)}
		}
		file = File{
			ContentType: contentType(res, head),
			Size:        size,
			SHA256:      hex.EncodeToString(hash.Sum(nil)),
			Name:        fileName(res),
		}
		return out.Close()
	})
	if err != nil {
		return File{}, err
	}
	return file, os.Rename(part, dest)
}

func contentType(res *http.Response, head []byte) string {
	sniffed := http.DetectContentType(head)
	declared, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if strings.HasPrefix(sniffed, "image/") || declared == "" {
		return sniffed
	}
	return declared
}

func checkContent(res *http.Response, head []byte, wantImage bool) error {
	if len(head) == 0 {
		return errors.New("empty response")
	}
	// Imgur redirects deleted pictures to a placeholder.
	if strings.HasSuffix(res.Request.URL.Host, "imgur.com") && res.Request.URL.Path == "/removed.png" {
		return errors.New("image was removed from imgur")
	}
	kind := contentType(res, head)
	if wantImage && !strings.HasPrefix(kind, "image/") {
		return fmt.Errorf("not an image (%s)", kind)
	}
	if isForum(res.Request.URL.Hostname()) && bytes.Contains(head, []byte("<!DOCTYPE")) {
		return errors.New("the forum returned a page instead of the file; it may require logging in")
	}
	return nil
}

func fileName(res *http.Response) string {
	if _, params, err := mime.ParseMediaType(res.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
		return params["filename"]
	}
	name := path.Base(res.Request.URL.Path)
	if name == "/" || name == "." || name == "index.php" {
		return ""
	}
	return name
}

// permanentError marks a failure that another attempt would not fix.
type permanentError struct{ err error }

func (e *permanentError) Error() string { return e.err.Error() }
func (e *permanentError) Unwrap() error { return e.err }

// get runs a GET request and hands successful responses to read, retrying
// network failures, 429 and 5xx with a growing delay.
func (c *Client) get(ctx context.Context, rawURL string, retries int, isFile bool, read func(*http.Response) error) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported address %q", rawURL)
	}
	delay := 2 * time.Second
	for attempt := 0; ; attempt++ {
		wait, err := c.try(ctx, rawURL, isFile, read)
		if err == nil {
			return nil
		}
		var permanent *permanentError
		if errors.As(err, &permanent) {
			return permanent.err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var dns *net.DNSError
		noServer := isFile && errors.As(err, &dns) && dns.IsNotFound
		if attempt >= retries || wait > maxRetryAfter || noServer {
			return fmt.Errorf("%w: %s: %v", ErrNetwork, rawURL, err)
		}
		wait = max(wait, delay)
		delay *= 2
		c.log("%v; retrying %s in %s", err, rawURL, wait)
		if err := c.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// try makes one attempt. It returns the delay the server asked for, if any.
func (c *Client) try(ctx context.Context, rawURL string, isFile bool, read func(*http.Response) error) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, &permanentError{err}
	}
	res, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, errPrivateAddress) {
			return 0, &permanentError{errPrivateAddress}
		}
		return 0, err
	}
	defer res.Body.Close()

	if isForum(res.Request.URL.Hostname()) {
		if c.blocked(res, isFile) {
			return 0, &permanentError{fmt.Errorf("%w (HTTP %d)", parse.ErrBlocked, res.StatusCode)}
		}
		c.forbidden = res.StatusCode == http.StatusForbidden
	}
	switch {
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
		seconds, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		return time.Duration(seconds) * time.Second, fmt.Errorf("HTTP %d", res.StatusCode)
	case res.StatusCode != http.StatusOK:
		return 0, &permanentError{fmt.Errorf("HTTP %d", res.StatusCode)}
	}
	return 0, read(res)
}

// blocked reports whether an answer of the forum means that it is refusing ghk.
// A single forbidden file does not: members link to pictures nobody may see.
func (c *Client) blocked(res *http.Response, isFile bool) bool {
	if res.Header.Get("Cf-Mitigated") == "challenge" {
		return true
	}
	if res.StatusCode != http.StatusForbidden {
		return false
	}
	return !isFile || c.forbidden || parse.IsChallenge(io.LimitReader(res.Body, maxPageSize))
}

// serverOf names the server of an address. All of the forum counts as one.
func serverOf(u *url.URL) string {
	if isForum(u.Hostname()) {
		return "geekhack.org"
	}
	return u.Hostname()
}

func isForum(host string) bool {
	return host == "geekhack.org" || strings.HasSuffix(host, ".geekhack.org")
}
