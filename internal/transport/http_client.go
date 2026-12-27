package transport

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
)

// maxRequests is Go's default redirect limit, which a custom CheckRedirect replaces.
const maxRequests = 10

// RedirectMessage is the fixed, URL-free guidance that every client returns for a refused redirect.
const RedirectMessage = "The server redirected to a different scheme, host or port. Set the base URL to the final address of the server."

// ErrCrossOriginRedirect matches every RedirectError with errors.Is.
var ErrCrossOriginRedirect = errors.New("redirect to a different origin refused")

// RedirectError reports a refused redirect. It holds only the target origin, which setup may show.
// Its text has no address, because servers log it. The server chose these values: do not trust them.
type RedirectError struct {
	Scheme string
	Host   string // hostname without port or IPv6 brackets
	Port   string // effective port, empty for an unknown scheme without one
}

func (e *RedirectError) Error() string { return ErrCrossOriginRedirect.Error() }

func (e *RedirectError) Unwrap() error { return ErrCrossOriginRedirect }

// checkRedirect refuses to leave the origin of the first request, since Go would otherwise resend
// credentials to subdomains, other ports and plain http. Even http to https on one host is refused:
// the first request already sent the credentials without encryption, so the base URL must change.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if target := originOf(req.URL); target != originOf(via[0].URL) {
		return &target
	}
	if len(via) >= maxRequests {
		return fmt.Errorf("stopped after %d redirects", maxRequests)
	}
	return nil
}

// originOf normalizes letter case and default ports, so equal origins compare equal.
func originOf(u *url.URL) RedirectError {
	origin := RedirectError{Scheme: strings.ToLower(u.Scheme), Host: strings.ToLower(u.Hostname()), Port: u.Port()}
	if port, err := strconv.Atoi(origin.Port); err == nil {
		origin.Port = strconv.Itoa(port)
	} else if origin.Port == "" && origin.Scheme == "https" {
		origin.Port = "443"
	} else if origin.Port == "" && origin.Scheme == "http" {
		origin.Port = "80"
	}
	return origin
}

// NewHTTPClient builds the client shared by all modules and setup, with the redirect guard on.
func NewHTTPClient(shared config.Shared, caFile string) (*http.Client, error) {
	tlsConfig := &tls.Config{InsecureSkipVerify: !shared.TLSVerify} //nolint:gosec
	if shared.TLSVerify && caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("read CA file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("CA file contains no PEM certificates")
		}
		tlsConfig.RootCAs = pool
	}
	return &http.Client{
		Timeout:       shared.RequestTimeout,
		CheckRedirect: checkRedirect,
		Transport: &http.Transport{
			TLSClientConfig:     tlsConfig,
			TLSHandshakeTimeout: shared.ConnectTimeout,
		},
	}, nil
}
