// Package netclock knows the network time without asking for it when a document is issued: it reads the
// Date header of the Farvoo server now and then and counts on with the monotonic clock, which does not
// follow changes to the system clock.
package netclock

import (
	"context"
	"net/http"
	"sync"
	"time"
)

const (
	tick       = 30 * time.Second
	sampleAge  = 6 * time.Hour
	changedBy  = time.Minute
	httpWithin = 5 * time.Second
)

// Clock is network time as last seen.
type Clock struct {
	url    func() string // empty: no server known
	client *http.Client

	mu   sync.Mutex
	seen time.Time // the server's time
	at   time.Time // when it was asked, read from the monotonic clock
	wall time.Time // the system clock then
}

// New returns a clock that asks the server at url().
func New(url func() string) *Clock {
	return &Clock{url: url, client: &http.Client{Timeout: httpWithin,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Now returns network time; false when it is not known.
func (c *Clock) Now() (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at.IsZero() {
		return time.Time{}, false
	}
	return c.seen.Add(time.Since(c.at)), true
}

// Run keeps the sample fresh until ctx ends.
func (c *Clock) Run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		c.refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// refresh asks again when the sample is old, or when the system clock and the monotonic clock moved
// apart: the clock was changed, or the computer slept and the monotonic clock stood still. In that case
// the old sample is no longer trusted if the server does not answer.
func (c *Clock) refresh(ctx context.Context) {
	now := time.Now()
	c.mu.Lock()
	at, wall := c.at, c.wall
	c.mu.Unlock()
	moved := !at.IsZero() && (now.Round(0).Sub(wall)-now.Sub(at)).Abs() > changedBy
	if !at.IsZero() && !moved && now.Sub(at) < sampleAge {
		return
	}
	got, ok := c.ask(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if ok {
		c.seen, c.at = got, time.Now()
		c.wall = c.at.Round(0)
	} else if moved {
		c.seen, c.at = time.Time{}, time.Time{}
	}
}

func (c *Clock) ask(ctx context.Context) (time.Time, bool) {
	url := c.url()
	if url == "" {
		return time.Time{}, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return time.Time{}, false
	}
	res, err := c.client.Do(req)
	if err != nil {
		return time.Time{}, false
	}
	_ = res.Body.Close()
	t, err := http.ParseTime(res.Header.Get("Date"))
	return t, err == nil
}
