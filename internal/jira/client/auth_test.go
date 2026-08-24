package client

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBearerAuthenticatorAppliesExactAuthorization(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("legacy-user", "legacy-secret")

	NewBearerAuthenticator("fixture-token").Apply(req)

	if got := req.Header.Get("Authorization"); got != "Bearer fixture-token" {
		t.Fatalf("Authorization = %q, want %q", got, "Bearer fixture-token")
	}
	if got := req.Header.Values("Authorization"); len(got) != 1 {
		t.Fatalf("Authorization values = %v, want exactly one value", got)
	}
}

func TestJiraAuthValuesDoNotLeakFixtureTokenWhenFormatted(t *testing.T) {
	const token = "fixture-token"
	authenticator := NewBearerAuthenticator(token)
	wrapper := New("http://jira.example", nil, 1<<20).WithAuthenticator(authenticator)

	for _, value := range []any{authenticator, wrapper} {
		formatted := fmt.Sprintf("%v|%s|%#v", value, value, value)
		if strings.Contains(formatted, token) {
			t.Fatalf("formatted %T leaked fixture token: %q", value, formatted)
		}
	}
}
