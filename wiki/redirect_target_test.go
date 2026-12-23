package wiki

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	publicAddress  = "http://8.8.8.8/"
	privateAddress = "http://10.0.0.1/"
)

// redirectingWeb stands in for the network, so no test here sends anything. It
// redirects every request for the address from to the address to, and remembers
// the hosts it was asked for.
type redirectingWeb struct {
	from, to string

	mu      sync.Mutex
	visited []string
}

func (w *redirectingWeb) RoundTrip(req *http.Request) (*http.Response, error) {
	w.mu.Lock()
	w.visited = append(w.visited, req.URL.Host)
	w.mu.Unlock()
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody, Request: req}
	if req.URL.String() == w.from {
		resp.StatusCode = http.StatusFound
		resp.Header.Set("Location", w.to)
	}
	return resp, nil
}

// visit has client open the address web redirects from. It returns the hosts
// that were contacted and the error.
func (w *redirectingWeb) visit(ctx context.Context, t *testing.T, client *http.Client) (string, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.from, nil)
	if err != nil {
		t.Fatal(err)
	}
	onFakeWeb := *client
	onFakeWeb.Transport = w
	resp, err := onFakeWeb.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	return strings.Join(w.visited, " "), err
}

// Both clients open addresses that someone else chose, and a public address can
// redirect anywhere. What counts is where the redirect leads.
func TestRedirectsAreJudgedByTheirTarget(t *testing.T) {
	for name, client := range map[string]*http.Client{"link check": linkCheckClient, "download": downloadClient} {
		t.Run(name+" refuses a private target", func(t *testing.T) {
			visited, err := (&redirectingWeb{from: publicAddress, to: privateAddress}).visit(t.Context(), t, client)
			assertFailsWith(t, err, SSRFCodeRedirect, "redirect to private network blocked")
			if visited != "8.8.8.8" {
				t.Errorf("contacted %s, want only 8.8.8.8", visited)
			}
		})
		t.Run(name+" follows a public target", func(t *testing.T) {
			visited, err := (&redirectingWeb{from: privateAddress, to: publicAddress}).visit(t.Context(), t, client)
			if err != nil || visited != "10.0.0.1 8.8.8.8" {
				t.Errorf("contacted %s with error %v, want both addresses", visited, err)
			}
		})
		t.Run(name+" names a target that does not resolve", func(t *testing.T) {
			_, err := (&redirectingWeb{from: publicAddress, to: "http://a..b/"}).visit(t.Context(), t, client)
			assertFailsWith(t, err, SSRFCodeDNSError, "a..b")
		})
		t.Run(name+" gives up on a loop", func(t *testing.T) {
			visited, err := (&redirectingWeb{from: publicAddress, to: publicAddress}).visit(t.Context(), t, client)
			if err == nil || !strings.Contains(err.Error(), "too many redirects") {
				t.Errorf("got %v after contacting %s, want it to give up", err, visited)
			}
		})
	}
}

// silenceDNS makes every lookup of a name wait for an answer that never comes.
func silenceDNS(t *testing.T) {
	t.Helper()
	resolver := net.DefaultResolver
	t.Cleanup(func() { net.DefaultResolver = resolver })
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
}

// A name whose servers do not answer takes half a minute to fail. Someone who
// gave a link one second must not wait for that.
func TestRedirectCheckKeepsToTheTimeLimit(t *testing.T) {
	silenceDNS(t)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := (&redirectingWeb{from: publicAddress, to: "http://silent.example/"}).visit(ctx, t, linkCheckClient)
	assertFailsWith(t, err, SSRFCodeDNSError, "silent.example")
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %s, want about 50ms", took)
	}
}
