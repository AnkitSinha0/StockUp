package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// fakeClock advances only when the client sleeps, so tests can check gaps exactly.
type fakeClock struct {
	mu     sync.Mutex
	t      time.Time
	slept  []time.Duration
	starts []time.Time
}

func (f *fakeClock) now() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.t }
func (f *fakeClock) sleep(_ context.Context, d time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.slept = append(f.slept, d)
	f.t = f.t.Add(d)
	return nil
}

// newClient starts a fake server that answers with the given statuses in order (the
// last one repeats) and returns a client pointed at it.
func newClient(t *testing.T, statuses ...int) (c *Client, url string, clock *fakeClock, calls *int) {
	t.Helper()
	clock = &fakeClock{t: time.Unix(1_800_000_000, 0)}
	n := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clock.mu.Lock()
		clock.starts = append(clock.starts, clock.t)
		clock.mu.Unlock()
		if r.Header.Get("User-Agent") != "ua" || r.Header.Get("Referer") != "ref" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		st := statuses[len(statuses)-1]
		if n < len(statuses) {
			st = statuses[n]
		}
		n++
		w.WriteHeader(st)
		if st == http.StatusOK {
			w.Write([]byte("PK-body"))
		}
	}))
	t.Cleanup(srv.Close)
	c = &Client{HTTP: srv.Client(), UserAgent: "ua", Referer: "ref", MinGap: 3 * time.Second,
		MaxRetries: 3, Now: clock.now, Sleep: clock.sleep}
	return c, srv.URL + "/file.zip", clock, &n
}

func TestGapBetweenEveryRequest(t *testing.T) {
	c, url, clock, _ := newClient(t, 200)
	for i := 0; i < 3; i++ {
		body, err := c.Get(context.Background(), url)
		if err != nil || string(body) != "PK-body" {
			t.Fatalf("get %d: %q, %v", i, body, err)
		}
	}
	if len(clock.starts) != 3 {
		t.Fatalf("server saw %d requests", len(clock.starts))
	}
	for i := 1; i < len(clock.starts); i++ {
		if gap := clock.starts[i].Sub(clock.starts[i-1]); gap < 3*time.Second {
			t.Errorf("gap before request %d = %v, want >= 3s", i, gap)
		}
	}
}

func TestStatusHandling(t *testing.T) {
	cases := []struct {
		name      string
		statuses  []int
		wantErr   error
		wantCalls int
	}{
		{"ok", []int{200}, nil, 1},
		{"404 is an answer, not retried", []int{404}, ErrNotFound, 1},
		{"403 stops at once", []int{403}, ErrBlocked, 1},
		{"503 then ok", []int{503, 200}, nil, 2},
		{"429 twice then ok", []int{429, 429, 200}, nil, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, url, _, calls := newClient(t, tc.statuses...)
			_, err := c.Get(context.Background(), url)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if *calls != tc.wantCalls {
				t.Fatalf("server saw %d requests, want %d", *calls, tc.wantCalls)
			}
		})
	}
}

func TestPersistent5xxGivesUpWithGrowingBackoff(t *testing.T) {
	c, url, clock, calls := newClient(t, 500)
	if _, err := c.Get(context.Background(), url); err == nil {
		t.Fatal("500 forever returned no error")
	}
	if *calls != 4 { // first try + 3 retries
		t.Fatalf("calls = %d, want 4", *calls)
	}
	// Back-off waits are 2×, 4×, 8× the 3 s gap.
	var backoffs []time.Duration
	for _, d := range clock.slept {
		if d > 3*time.Second {
			backoffs = append(backoffs, d)
		}
	}
	want := []time.Duration{6 * time.Second, 12 * time.Second, 24 * time.Second}
	if len(backoffs) != len(want) {
		t.Fatalf("back-offs = %v, want %v", backoffs, want)
	}
	for i := range want {
		if backoffs[i] != want[i] {
			t.Fatalf("back-offs = %v, want %v", backoffs, want)
		}
	}
}
