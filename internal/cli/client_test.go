package cli

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// A request that takes too long must not look like a server that is not running.
func TestClientTimeout(t *testing.T) {
	stop := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stop }))
	defer ts.Close()
	defer close(stop)
	c, err := newClient(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	if c.forImages().http.Timeout <= c.http.Timeout {
		t.Error("an image has no more time than other requests")
	}
	c.http.Timeout = 50 * time.Millisecond
	err = c.do(context.Background(), http.MethodGet, "/api/tasks", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "took too long") || strings.Contains(err.Error(), "Is the server running") {
		t.Errorf("got %v", err)
	}

	// No connection in time: the advice on the address must show.
	c.http = &http.Client{Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: time.Nanosecond}).DialContext}}
	err = c.do(context.Background(), http.MethodGet, "/api/tasks", nil, nil)
	if err == nil || !os.IsTimeout(errors.Unwrap(err)) || !strings.Contains(err.Error(), "dk config server") {
		t.Errorf("no connection: got %v", err)
	}
}
