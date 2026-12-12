// Package collectors fetches raw jobs from each source. Every source has its
// own file and implements Collector. Sources prefer official public APIs and
// respect rate limits (see section 6 of the plan).
package collectors

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// Collector fetches raw jobs from one source.
type Collector interface {
	Name() string
	Fetch(ctx context.Context) ([]model.RawJob, error)
}

// Discoverer finds companies (e.g. the YC directory) instead of jobs.
type Discoverer interface {
	Name() string
	Discover(ctx context.Context) ([]model.Company, error)
}

// Client is the HTTP client shared by collectors: it sends an identifiable
// User-Agent, spaces requests per host and retries 429/5xx with backoff.
type Client struct {
	HTTP       *http.Client
	UserAgent  string
	MinGap     time.Duration            // default gap between requests to the same host
	HostGap    map[string]time.Duration // per-host override, e.g. api.lever.co: 1s
	MaxRetries int
	Backoff    time.Duration // first retry wait; doubles each retry

	mu   sync.Mutex
	last map[string]time.Time
}

// NewClient returns a Client with sane defaults.
func NewClient(userAgent string) *Client {
	return &Client{
		HTTP:       &http.Client{Timeout: 30 * time.Second},
		UserAgent:  userAgent,
		MinGap:     250 * time.Millisecond,
		HostGap:    map[string]time.Duration{"api.lever.co": time.Second, "api.eu.lever.co": time.Second},
		MaxRetries: 3,
		Backoff:    time.Second,
		last:       map[string]time.Time{},
	}
}

// HTTPError is returned for non-2xx responses.
type HTTPError struct {
	Method string // "" means GET
	URL    string
	Status int
}

func (e *HTTPError) Error() string {
	m := e.Method
	if m == "" {
		m = http.MethodGet
	}
	return fmt.Sprintf("%s %s: status %d", m, e.URL, e.Status)
}

// IsNotFound reports whether err is an HTTP 404.
func IsNotFound(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && he.Status == http.StatusNotFound
}

func (c *Client) wait(ctx context.Context, host string) error {
	gap := c.MinGap
	if g, ok := c.HostGap[host]; ok {
		gap = g
	}
	c.mu.Lock()
	if c.last == nil {
		c.last = map[string]time.Time{}
	}
	next := c.last[host].Add(gap)
	now := time.Now()
	if next.Before(now) {
		next = now
	}
	c.last[host] = next
	c.mu.Unlock()
	d := time.Until(next)
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Get fetches url and returns the body. Non-2xx responses return *HTTPError.
func (c *Client) Get(ctx context.Context, url string, header ...string) ([]byte, error) {
	return c.do(ctx, http.MethodGet, url, nil, header)
}

// Post sends body to url and returns the response body, with the same
// pacing, retries and errors as Get.
func (c *Client) Post(ctx context.Context, url string, body []byte, header ...string) ([]byte, error) {
	return c.do(ctx, http.MethodPost, url, body, header)
}

func (c *Client) do(ctx context.Context, method, url string, body []byte, header []string) ([]byte, error) {
	backoff := c.Backoff
	for attempt := 0; ; attempt++ {
		var rd io.Reader
		if body != nil {
			rd = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, url, rd)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", c.UserAgent)
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		if err := c.wait(ctx, req.URL.Host); err != nil {
			return nil, err
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			if attempt < c.MaxRetries && ctx.Err() == nil {
				if err := sleep(ctx, backoff); err != nil {
					return nil, err
				}
				backoff *= 2
				continue
			}
			return nil, err
		}
		out, readErr := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
		resp.Body.Close()
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		if retryable && attempt < c.MaxRetries {
			wait := backoff
			if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
				wait = time.Duration(s) * time.Second
			}
			if err := sleep(ctx, wait); err != nil {
				return nil, err
			}
			backoff *= 2
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return nil, &HTTPError{Method: method, URL: url, Status: resp.StatusCode}
		}
		return out, readErr
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

var (
	reBlockTags = regexp.MustCompile(`(?i)<\s*(br|/p|/div|/ul|/ol|/h[1-6]|/tr)\s*/?>`)
	reLi        = regexp.MustCompile(`(?i)<\s*li[^>]*>`)
	reTags      = regexp.MustCompile(`<[^>]*>`)
	reSpaces    = regexp.MustCompile(`[ \t\r\f\v]+`)
	reNewlines  = regexp.MustCompile(`\n\s*\n+`)
)

// StripHTML turns HTML (possibly entity-escaped, as Greenhouse returns it)
// into plain text, keeping line breaks between blocks.
func StripHTML(s string) string {
	s = html.UnescapeString(s) // Greenhouse double-escapes content
	s = reBlockTags.ReplaceAllString(s, "\n")
	s = reLi.ReplaceAllString(s, "\n- ")
	s = reTags.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = reSpaces.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	s = strings.Join(lines, "\n")
	s = reNewlines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
