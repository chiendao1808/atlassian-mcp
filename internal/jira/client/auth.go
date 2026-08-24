package client

import (
	"net/http"

	"github.com/chiendao1808/atlassian-mcp/internal/auth"
)

// RequestAuthenticator applies Jira authentication headers to an outbound request.
// Implementations must keep credentials out of formatted values and errors.
type RequestAuthenticator interface {
	Apply(*http.Request)
}

type basicAuthenticator struct {
	credential auth.Credential
}

func (a basicAuthenticator) Apply(req *http.Request) {
	req.SetBasicAuth(a.credential.Username(), a.credential.Password())
}

// String hides the legacy credential when wrappers or authenticators are formatted.
func (a basicAuthenticator) String() string {
	return "jira basic authenticator"
}

func (a basicAuthenticator) GoString() string {
	return a.String()
}

type bearerAuthenticator struct {
	token string
}

// NewBearerAuthenticator returns an authenticator that overwrites Authorization with Bearer auth.
func NewBearerAuthenticator(token string) RequestAuthenticator {
	return bearerAuthenticator{token: token}
}

func (a bearerAuthenticator) Apply(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+a.token)
}

// String hides the Bearer token when wrappers or authenticators are formatted.
func (a bearerAuthenticator) String() string {
	return "jira bearer authenticator"
}

func (a bearerAuthenticator) GoString() string {
	return a.String()
}

// AuthenticatedClient exposes Jira client operations bound to one request authenticator.
// A nil authenticator is retained so operation methods can fail locally before any request.
type AuthenticatedClient struct {
	client        *Client
	authenticator RequestAuthenticator
}

// WithAuthenticator binds a Jira client to an authenticator while preserving the shared response path.
// Passing nil still returns a wrapper; the first operation returns a sanitized local error.
func (c *Client) WithAuthenticator(authenticator RequestAuthenticator) *AuthenticatedClient {
	return &AuthenticatedClient{client: c, authenticator: authenticator}
}

func (c AuthenticatedClient) String() string {
	return "jira authenticated client"
}

func (c AuthenticatedClient) GoString() string {
	return c.String()
}
