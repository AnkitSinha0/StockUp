// Package fetch is a deliberately slow, single-threaded HTTP client for exchange
// websites.
//
// Rules (SPEC §2.5):
//   - at least MinGap between the start of one request and the next, always;
//   - 403 Forbidden stops everything: the server is refusing *us*, and retrying only
//     confirms we're a bot and prolongs the block;
//   - 404 Not Found is a normal answer (e.g. no file on a holiday), returned as
//     ErrNotFound;
//   - 429 Too Many Requests, 5xx and network errors are retried a few times with a
//     growing wait, because those mean "try later";
//   - every request looks like the same browser (User-Agent, Referer).
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

var (
	ErrNotFound = errors.New("not found (404)")
	ErrBlocked  = errors.New("blocked by the server (403): stop and try again another day")
)

// MaxBody caps a response. The biggest bhavcopy zip is about 0.2 MB; 50 MB means
// something is badly wrong.
const MaxBody = 50 << 20

// Client fetches URLs politely. Use one Client for a whole run so the gap holds across
// every request.
type Client struct {
	HTTP       *http.Client
	UserAgent  string
	Referer    string
	MinGap     time.Duration
	MaxRetries int

	// Now and Sleep are replaceable so tests run instantly.
	Now   func() time.Time
	Sleep func(context.Context, time.Duration) error

	last     time.Time
	Requests int // number of HTTP requests actually sent
}

// Get returns the body of a 200 response.
func (c *Client) Get(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		if attempt > 0 {
			// Back off: 2×, 4×, 8× the normal gap on top of it.
			if err := c.sleep(ctx, c.MinGap*time.Duration(1<<attempt)); err != nil {
				return nil, err
			}
		}
		body, status, err := c.once(ctx, url)
		switch {
		case err == nil && status == http.StatusOK:
			return body, nil
		case err == nil && status == http.StatusNotFound:
			return nil, ErrNotFound
		case err == nil && status == http.StatusForbidden:
			return nil, ErrBlocked
		case err == nil && (status == http.StatusTooManyRequests || status >= 500):
			lastErr = fmt.Errorf("HTTP %d", status)
		case err == nil:
			// Any other status (401, 410, 3xx left unfollowed...) won't fix itself.
			return nil, fmt.Errorf("unexpected HTTP %d from %s", status, url)
		case ctx.Err() != nil:
			return nil, ctx.Err()
		default:
			lastErr = err
		}
	}
	return nil, fmt.Errorf("giving up on %s after %d attempt(s): %w", url, c.MaxRetries+1, lastErr)
}

func (c *Client) once(ctx context.Context, url string) ([]byte, int, error) {
	if !c.last.IsZero() {
		if wait := c.MinGap - c.now().Sub(c.last); wait > 0 {
			if err := c.sleep(ctx, wait); err != nil {
				return nil, 0, err
			}
		}
	}
	c.last = c.now()
	c.Requests++

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Referer", c.Referer)
	req.Header.Set("Accept", "*/*")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil, resp.StatusCode, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, 0, fmt.Errorf("read body: %w", err) // a cut-off download is retryable
	}
	if len(body) > MaxBody {
		return nil, 0, fmt.Errorf("response from %s is over %d bytes", url, MaxBody)
	}
	return body, resp.StatusCode, nil
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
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
