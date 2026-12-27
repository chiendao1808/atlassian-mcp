package transport

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
)

func newTestClient(t *testing.T) *http.Client {
	t.Helper()
	client, err := NewHTTPClient(config.Shared{ConnectTimeout: 5 * time.Second, RequestTimeout: 10 * time.Second}, "")
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func get(t *testing.T, client *http.Client, rawURL string) (int, error) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer synthetic-token")
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, nil
}

// requireBlocked asserts the refusal is an error whose own text carries no URL.
func requireBlocked(t *testing.T, status int, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("cross-origin redirect was followed or returned status %d, want an error", status)
	}
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		t.Fatalf("error type = %T, want *url.Error from the redirect policy", err)
	}
	if text := urlErr.Err.Error(); strings.Contains(text, "://") || strings.Contains(text, "redirect-marker") {
		t.Fatal("redirect error text exposes the target URL")
	}
}

// PRE-O-003 / VP-007 over real loopback listeners.
func TestRedirectAcrossLoopbackOrigins(t *testing.T) {
	var targetHits atomic.Int32
	targetHandler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { targetHits.Add(1) })
	otherPort := httptest.NewServer(targetHandler)
	defer otherPort.Close()
	otherScheme := httptest.NewTLSServer(targetHandler)
	defer otherScheme.Close()

	cases := map[string]string{
		"changed port":   otherPort.URL,
		"changed host":   strings.Replace(otherPort.URL, "127.0.0.1", "localhost", 1),
		"changed scheme": otherScheme.URL,
	}
	for name, target := range cases {
		t.Run(name, func(t *testing.T) {
			targetHits.Store(0)
			origin := httptest.NewServer(http.RedirectHandler(target+"/redirect-marker", http.StatusFound))
			defer origin.Close()
			status, err := get(t, newTestClient(t), origin.URL)
			if n := targetHits.Load(); n != 0 {
				t.Fatalf("redirect target received %d request(s), want 0", n)
			}
			requireBlocked(t, status, err)
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// redirectOnce answers the first request with a redirect and records every request.
func redirectOnce(client *http.Client, location string) *[]string {
	var seen []string
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r.URL.String())
		res := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody, Request: r}
		if len(seen) == 1 {
			res.StatusCode = http.StatusFound
			res.Header.Set("Location", location)
		}
		return res, nil
	})
	return &seen
}

// PRE-O-003 / VP-007: origin comparison with default ports and host forms that loopback
// listeners cannot express. No request leaves the process.
func TestRedirectOriginComparison(t *testing.T) {
	const start = "https://jira.example/context/api"
	followed := map[string]string{
		"relative path":               "/other",
		"explicit default https port": "https://jira.example:443/other",
		"host case":                   "https://JIRA.EXAMPLE/other",
		"protocol relative same host": "//jira.example/other",
	}
	for name, location := range followed {
		t.Run("follows "+name, func(t *testing.T) {
			client := newTestClient(t)
			seen := redirectOnce(client, location)
			status, err := get(t, client, start)
			if err != nil || status != http.StatusOK || len(*seen) != 2 {
				t.Fatalf("status=%d requests=%d error=%v, want the same-origin redirect followed", status, len(*seen), err != nil)
			}
		})
	}
	blocked := map[string]string{
		"downgrade to http":            "http://jira.example/redirect-marker",
		"other scheme on same port":    "http://jira.example:443/redirect-marker",
		"subdomain":                    "https://sso.jira.example/redirect-marker",
		"parent domain":                "https://example/redirect-marker",
		"protocol relative other host": "//login.example/redirect-marker",
		"other port":                   "https://jira.example:8443/redirect-marker",
	}
	for name, location := range blocked {
		t.Run("blocks "+name, func(t *testing.T) {
			client := newTestClient(t)
			seen := redirectOnce(client, location)
			status, err := get(t, client, start)
			if len(*seen) != 1 {
				t.Fatalf("sent %d requests, want only the original", len(*seen))
			}
			requireBlocked(t, status, err)
		})
	}
}

// PRE-O-003 / REQ-035: same-origin redirects keep working and stay bounded.
func TestRedirectSameOriginStaysWithinLimit(t *testing.T) {
	var hits atomic.Int32
	var authorized atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			authorized.Add(1)
		}
		if r.URL.Path == "/loop" {
			hits.Add(1)
			http.Redirect(w, r, "/loop", http.StatusFound)
			return
		}
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
		}
	}))
	defer server.Close()

	status, err := get(t, newTestClient(t), server.URL+"/start")
	if err != nil || status != http.StatusOK || authorized.Load() != 2 {
		t.Fatalf("status=%d authorized requests=%d error=%v, want followed with credentials", status, authorized.Load(), err != nil)
	}
	if _, err := get(t, newTestClient(t), server.URL+"/loop"); err == nil {
		t.Fatal("endless redirect did not fail")
	}
	if n := hits.Load(); n != 10 {
		t.Fatalf("redirect loop sent %d requests, want the limit of 10", n)
	}
}

// VP-007: 307 and 308 keep the method and credentials, so they must be refused like any other,
// also after a redirect that stayed on the first origin.
func TestRedirectPreservingStatusesAndChains(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		var targetHits atomic.Int32
		target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { targetHits.Add(1) }))
		origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/start" {
				http.Redirect(w, r, "/hop", status)
				return
			}
			http.Redirect(w, r, target.URL+"/redirect-marker", status)
		}))
		code, err := get(t, newTestClient(t), origin.URL+"/start")
		requireBlocked(t, code, err)
		if targetHits.Load() != 0 {
			t.Fatalf("status %d: the other origin received the request", status)
		}
		origin.Close()
		target.Close()
	}
}
