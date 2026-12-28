package netclock

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNetworkTimeFromServer(t *testing.T) {
	ahead := 48 * time.Hour
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodHead || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("%s %s sends more than a question for the time", r.Method, r.URL)
		}
		w.Header().Set("Date", time.Now().Add(ahead).UTC().Format(http.TimeFormat))
	}))
	defer srv.Close()
	url := ""
	c := New(func() string { return url })
	ctx := context.Background()

	c.refresh(ctx)
	if _, ok := c.Now(); ok {
		t.Fatal("no server, no time")
	}
	url = srv.URL
	c.refresh(ctx)
	got, ok := c.Now()
	if off := time.Until(got) - ahead; !ok || off.Abs() > 3*time.Second {
		t.Fatalf("got %v (%v)", got, off)
	}
	c.refresh(ctx)
	if calls != 1 {
		t.Fatalf("a fresh sample is kept: %d calls", calls)
	}

	// The clock was changed (or the computer slept): ask again; without an answer the time is unknown.
	c.wall = c.wall.Add(-time.Hour)
	c.refresh(ctx)
	if calls != 2 {
		t.Fatalf("not asked again: %d calls", calls)
	}
	srv.Close()
	c.wall = c.wall.Add(-time.Hour)
	c.refresh(ctx)
	if _, ok := c.Now(); ok {
		t.Fatal("an old sample must not be trusted after the clock was changed")
	}
}
