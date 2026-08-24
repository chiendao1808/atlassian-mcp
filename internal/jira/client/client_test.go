package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/auth"
)

type jiraLegacyClientContract interface {
	GetJSON(context.Context, auth.Credential, string, map[string][]string, any) error
	PostJSON(context.Context, auth.Credential, string, any, any) error
	PutJSON(context.Context, auth.Credential, string, any, any) error
	DeleteJSON(context.Context, auth.Credential, string, map[string][]string, any) error
	PostJSONQuery(context.Context, auth.Credential, string, map[string][]string, any, any) error
	PutJSONQuery(context.Context, auth.Credential, string, map[string][]string, any, any) error
	DoMultipart(context.Context, auth.Credential, string, map[string]string, string, string, io.Reader, map[string]string, any) error
}

type jiraAuthenticatedClientContract interface {
	GetJSON(context.Context, string, map[string][]string, any) error
	PostJSON(context.Context, string, any, any) error
	PutJSON(context.Context, string, any, any) error
	DeleteJSON(context.Context, string, map[string][]string, any) error
	PostJSONQuery(context.Context, string, map[string][]string, any, any) error
	PutJSONQuery(context.Context, string, map[string][]string, any, any) error
	DoMultipart(context.Context, string, map[string]string, string, string, io.Reader, map[string]string, any) error
}

var _ jiraLegacyClientContract = (*Client)(nil)
var _ jiraAuthenticatedClientContract = (*AuthenticatedClient)(nil)

func TestClientBuildsContextPathURLAndAddsBasicAuth(t *testing.T) {
	var seenPath, seenQuery, seenAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		seenAuth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]any{"key": "PROJ-1"})
	}))
	t.Cleanup(server.Close)

	c := New(server.URL+"/jira", server.Client(), 1<<20)
	var out map[string]any
	err := c.GetJSON(context.Background(), auth.NewCredential("alice", "secret"), "/issue/PROJ-1", map[string][]string{"fields": {"summary,status"}}, &out)
	if err != nil {
		t.Fatalf("GetJSON error = %v", err)
	}
	if seenPath != "/jira/rest/api/2/issue/PROJ-1" || seenQuery != "fields=summary%2Cstatus" {
		t.Fatalf("path=%q query=%q", seenPath, seenQuery)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:secret"))
	if seenAuth != wantAuth {
		t.Fatalf("Authorization = %q", seenAuth)
	}
	if strings.Contains(seenAuth, "Bearer") {
		t.Fatalf("legacy Authorization unexpectedly used Bearer auth: %q", seenAuth)
	}
}

func TestAuthenticatedClientBuildsContextPathURLAndAddsBearerAuth(t *testing.T) {
	var seenPath, seenQuery, seenAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		seenAuth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]any{"key": "PROJ-1"})
	}))
	t.Cleanup(server.Close)

	const token = "fixture-token"
	c := New(server.URL+"/jira", server.Client(), 1<<20)
	wrapped := c.WithAuthenticator(NewBearerAuthenticator(token))
	var out map[string]any
	err := wrapped.GetJSON(context.Background(), "/issue/PROJ-1", map[string][]string{"fields": {"summary,status"}}, &out)
	if err != nil {
		t.Fatalf("AuthenticatedClient.GetJSON error = %v", err)
	}
	if seenPath != "/jira/rest/api/2/issue/PROJ-1" || seenQuery != "fields=summary%2Cstatus" {
		t.Fatalf("path=%q query=%q", seenPath, seenQuery)
	}
	if strings.Contains(seenPath+seenQuery, token) {
		t.Fatalf("Bearer token leaked into URL: path=%q query=%q", seenPath, seenQuery)
	}
	if seenAuth != "Bearer "+token {
		t.Fatalf("Authorization = %q, want %q", seenAuth, "Bearer "+token)
	}
	if strings.Contains(seenAuth, "Basic") {
		t.Fatalf("Bearer Authorization unexpectedly used Basic auth: %q", seenAuth)
	}
	if out["key"] != "PROJ-1" || strings.Contains(fmt.Sprint(out), token) {
		t.Fatalf("wrapper result = %v", out)
	}
}

func TestAuthenticatedClientOperationsUseBearerAndSharedResponseTail(t *testing.T) {
	const token = "fixture-token"
	var seenMethods, seenAuths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethods = append(seenMethods, r.Method)
		seenAuths = append(seenAuths, r.Header.Get("Authorization"))
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	t.Cleanup(server.Close)

	c := New(server.URL, server.Client(), 1<<20).WithAuthenticator(NewBearerAuthenticator(token))
	ctx := context.Background()
	var out map[string]any
	if err := c.PostJSON(ctx, "/post", map[string]any{"name": "one"}, &out); err != nil {
		t.Fatalf("PostJSON error = %v", err)
	}
	if err := c.PutJSON(ctx, "/put", map[string]any{"name": "two"}, &out); err != nil {
		t.Fatalf("PutJSON error = %v", err)
	}
	if err := c.DeleteJSON(ctx, "/delete", map[string][]string{"force": {"true"}}, nil); err != nil {
		t.Fatalf("DeleteJSON error = %v", err)
	}
	if err := c.PostJSONQuery(ctx, "/post-query", map[string][]string{"mode": {"fast"}}, map[string]any{"name": "three"}, &out); err != nil {
		t.Fatalf("PostJSONQuery error = %v", err)
	}
	var multipartOut map[string]any
	if err := c.DoMultipart(ctx, "/multipart", map[string]string{"description": "upload"}, "file", "notes.txt", strings.NewReader("hello"), map[string]string{"X-Atlassian-Token": "nocheck"}, &multipartOut); err != nil {
		t.Fatalf("DoMultipart error = %v", err)
	}

	if len(seenMethods) != 5 {
		t.Fatalf("request count = %d, want 5", len(seenMethods))
	}
	for i, got := range seenAuths {
		if got != "Bearer "+token {
			t.Fatalf("request %d Authorization = %q, want %q", i, got, "Bearer "+token)
		}
		if strings.Contains(got, "Basic") {
			t.Fatalf("request %d unexpectedly used Basic auth: %q", i, got)
		}
	}
}

func TestAuthenticatedClientRejectsNilAuthenticatorBeforeHTTP(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests++
	}))
	t.Cleanup(server.Close)

	wrapped := New(server.URL, server.Client(), 1<<20).WithAuthenticator(nil)
	if wrapped == nil {
		t.Fatal("WithAuthenticator(nil) returned nil wrapper")
	}
	err := wrapped.GetJSON(context.Background(), "/myself", nil, nil)
	if err == nil {
		t.Fatal("expected nil authenticator error")
	}
	if requests != 0 {
		t.Fatalf("server requests = %d, want 0", requests)
	}
}

func TestAuthenticatedClientMapsErrorsRedactsTokenAndRejectsOversizedResponses(t *testing.T) {
	const token = "fixture-token"
	tests := []struct {
		name         string
		status       int
		body         string
		maxResponse  int64
		wantCode     string
		wantRedacted bool
	}{
		{
			name:        "validation error",
			status:      http.StatusBadRequest,
			body:        `{"errorMessages":["invalid request"]}`,
			maxResponse: 1 << 20,
			wantCode:    "VALIDATION_ERROR",
		},
		{
			name:         "parsed error",
			status:       http.StatusUnauthorized,
			body:         `{"errorMessages":["bad token"],"errors":{"token":"fixture-token"}}`,
			maxResponse:  1 << 20,
			wantCode:     "UPSTREAM_AUTHENTICATION_FAILED",
			wantRedacted: true,
		},
		{
			name:        "permission denied",
			status:      http.StatusForbidden,
			body:        `{"errorMessages":["forbidden"]}`,
			maxResponse: 1 << 20,
			wantCode:    "UPSTREAM_PERMISSION_DENIED",
		},
		{
			name:        "not found or not visible",
			status:      http.StatusNotFound,
			body:        `{"errorMessages":["hidden"]}`,
			maxResponse: 1 << 20,
			wantCode:    "UPSTREAM_NOT_FOUND",
		},
		{
			name:        "conflict",
			status:      http.StatusConflict,
			body:        `{"errorMessages":["conflict"]}`,
			maxResponse: 1 << 20,
			wantCode:    "UPSTREAM_CONFLICT",
		},
		{
			name:        "rate limited",
			status:      http.StatusTooManyRequests,
			body:        `{"errorMessages":["slow down"]}`,
			maxResponse: 1 << 20,
			wantCode:    "UPSTREAM_RATE_LIMITED",
		},
		{
			name:        "server error",
			status:      http.StatusInternalServerError,
			body:        `{"errorMessages":["broken"]}`,
			maxResponse: 1 << 20,
			wantCode:    "UPSTREAM_SERVER_ERROR",
		},
		{
			name:        "bearer token in non-sensitive error message",
			status:      http.StatusUnauthorized,
			body:        `{"errorMessages":["upstream rejected Bearer fixture-token"]}`,
			maxResponse: 1 << 20,
			wantCode:    "UPSTREAM_AUTHENTICATION_FAILED",
		},
		{
			name:        "non-json error",
			status:      http.StatusBadGateway,
			body:        "upstream rejected fixture-token",
			maxResponse: 1 << 20,
			wantCode:    "UPSTREAM_SERVER_ERROR",
		},
		{
			name:        "response too large",
			status:      http.StatusOK,
			body:        strings.Repeat("x", 40) + token,
			maxResponse: 32,
			wantCode:    "RESPONSE_TOO_LARGE",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			t.Cleanup(server.Close)

			wrapped := New(server.URL, server.Client(), tt.maxResponse).WithAuthenticator(NewBearerAuthenticator(token))
			var out map[string]any
			err := wrapped.GetJSON(context.Background(), "/myself", nil, &out)
			if err == nil {
				t.Fatal("expected HTTP error")
			}
			var httpErr *HTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("error type = %T, want *HTTPError", err)
			}
			if httpErr.Code != tt.wantCode {
				t.Fatalf("HTTPError.Code = %q, want %q", httpErr.Code, tt.wantCode)
			}
			if formatted := fmt.Sprintf("%v", err); strings.Contains(formatted, token) {
				t.Fatalf("formatted error leaked token: %q", formatted)
			}
			if detail := fmt.Sprint(httpErr.Detail); strings.Contains(detail, token) {
				t.Fatalf("error detail leaked token: %q", detail)
			}
			if tt.wantRedacted {
				detail, ok := httpErr.Detail.(map[string]any)
				if !ok {
					t.Fatalf("Detail type = %T, want map[string]any", httpErr.Detail)
				}
				errorsDetail, ok := detail["errors"].(map[string]any)
				if !ok || errorsDetail["token"] != "[REDACTED]" {
					t.Fatalf("redacted detail = %v", detail)
				}
			}
		})
	}
}

func TestClientAcceptsSuccessfulJSONStatusCodes(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusCreated, http.StatusAccepted} {
		t.Run(fmt.Sprintf("status-%d", status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(map[string]any{"status": status})
			}))
			t.Cleanup(server.Close)

			var out map[string]any
			err := New(server.URL, server.Client(), 1<<20).GetJSON(
				context.Background(), auth.NewCredential("alice", "secret"), "/issue/PROJ-1", nil, &out,
			)
			if err != nil {
				t.Fatalf("GetJSON error = %v", err)
			}
			if out["status"] != float64(status) {
				t.Fatalf("decoded status = %v, want %d", out["status"], status)
			}
		})
	}
}

func TestClientRejectsInvalidJSONForBasicAndBearerRequests(t *testing.T) {
	for _, bearer := range []bool{false, true} {
		name := "basic"
		if bearer {
			name = "bearer"
		}
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "{not-json")
			}))
			t.Cleanup(server.Close)

			var out map[string]any
			var err error
			if bearer {
				err = New(server.URL, server.Client(), 1<<20).WithAuthenticator(NewBearerAuthenticator("fixture-token")).GetJSON(
					context.Background(), "/issue/PROJ-1", nil, &out,
				)
			} else {
				err = New(server.URL, server.Client(), 1<<20).GetJSON(
					context.Background(), auth.NewCredential("alice", "secret"), "/issue/PROJ-1", nil, &out,
				)
			}
			var httpErr *HTTPError
			if !errors.As(err, &httpErr) || httpErr.Code != "UPSTREAM_SERVER_ERROR" {
				t.Fatalf("error = %v, want invalid-JSON UPSTREAM_SERVER_ERROR", err)
			}
		})
	}
}

func TestClientEnforcesResponseLimitForBasicAndBearerRequests(t *testing.T) {
	for _, bearer := range []bool{false, true} {
		name := "basic"
		if bearer {
			name = "bearer"
		}
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, strings.Repeat("x", 33))
			}))
			t.Cleanup(server.Close)

			var out map[string]any
			var err error
			if bearer {
				err = New(server.URL, server.Client(), 32).WithAuthenticator(NewBearerAuthenticator("fixture-token")).GetJSON(
					context.Background(), "/issue/PROJ-1", nil, &out,
				)
			} else {
				err = New(server.URL, server.Client(), 32).GetJSON(
					context.Background(), auth.NewCredential("alice", "secret"), "/issue/PROJ-1", nil, &out,
				)
			}
			var httpErr *HTTPError
			if !errors.As(err, &httpErr) || httpErr.Code != "RESPONSE_TOO_LARGE" {
				t.Fatalf("error = %v, want RESPONSE_TOO_LARGE", err)
			}
		})
	}
}

func TestClientMapsJiraAndProxyErrorsWithoutLeakingAuthorization(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errorMessages":["bad password"],"errors":{"password":"sentinel-secret"}}`))
	}))
	t.Cleanup(server.Close)

	c := New(server.URL, server.Client(), 1<<20)
	var out map[string]any
	err := c.GetJSON(context.Background(), auth.NewCredential("alice", "sentinel-secret"), "/myself", nil, &out)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(strings.ToLower(err.Error()), "sentinel-secret") || strings.Contains(strings.ToLower(err.Error()), "authorization") {
		t.Fatalf("error leaked secret: %v", err)
	}
}

func TestClientDeleteJSONSendsQueryAndHandlesNoContent(t *testing.T) {
	var seenMethod, seenPath, seenQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)

	c := New(server.URL, server.Client(), 1<<20)
	err := c.DeleteJSON(context.Background(), auth.NewCredential("alice", "secret"), "/issue/PROJ-1", map[string][]string{"deleteSubtasks": {"true"}}, nil)
	if err != nil {
		t.Fatalf("DeleteJSON error = %v", err)
	}
	if seenMethod != http.MethodDelete || seenPath != "/rest/api/2/issue/PROJ-1" || seenQuery != "deleteSubtasks=true" {
		t.Fatalf("method=%q path=%q query=%q", seenMethod, seenPath, seenQuery)
	}
}

func TestClientPostJSONQuerySendsQueryAndJSONBody(t *testing.T) {
	var seenMethod, seenQuery string
	var seenBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenQuery = r.URL.RawQuery
		_ = json.NewDecoder(r.Body).Decode(&seenBody)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "10001"})
	}))
	t.Cleanup(server.Close)

	c := New(server.URL, server.Client(), 1<<20)
	var out map[string]any
	err := c.PostJSONQuery(context.Background(), auth.NewCredential("alice", "secret"), "/issue/PROJ-1/worklog",
		map[string][]string{"adjustEstimate": {"new"}, "newEstimate": {"2d"}},
		map[string]any{"timeSpentSeconds": 3600}, &out)
	if err != nil {
		t.Fatalf("PostJSONQuery error = %v", err)
	}
	if seenMethod != http.MethodPost || seenQuery != "adjustEstimate=new&newEstimate=2d" {
		t.Fatalf("method=%q query=%q", seenMethod, seenQuery)
	}
	if seenBody["timeSpentSeconds"] != float64(3600) {
		t.Fatalf("body=%+v", seenBody)
	}
	if out["id"] != "10001" {
		t.Fatalf("out=%+v", out)
	}
}

func TestPutJSONQuerySendsExactRequestWithBasicAndBearerAuth(t *testing.T) {
	tests := []struct {
		name      string
		useBearer bool
		wantAuth  string
	}{
		{name: "legacy basic", wantAuth: "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:secret"))},
		{name: "authenticated bearer", useBearer: true, wantAuth: "Bearer fixture-token"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var seenMethod, seenPath, seenQuery, seenContentType, seenAccept, seenAuth, seenBody string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seenMethod = r.Method
				seenPath = r.URL.Path
				seenQuery = r.URL.RawQuery
				seenContentType = r.Header.Get("Content-Type")
				seenAccept = r.Header.Get("Accept")
				seenAuth = r.Header.Get("Authorization")
				body, _ := io.ReadAll(r.Body)
				seenBody = string(body)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			}))
			t.Cleanup(server.Close)

			c := New(server.URL, server.Client(), 1<<20)
			query := map[string][]string{"notifyUsers": {"false"}, "expand": {"changelog"}}
			body := map[string]any{
				"fields": map[string]any{"summary": "updated"},
				"update": map[string]any{"labels": []string{"ready"}},
			}
			var out map[string]any
			var err error
			if tt.useBearer {
				err = c.WithAuthenticator(NewBearerAuthenticator("fixture-token")).PutJSONQuery(context.Background(), "/issue/PROJ-1", query, body, &out)
			} else {
				err = c.PutJSONQuery(context.Background(), auth.NewCredential("alice", "secret"), "/issue/PROJ-1", query, body, &out)
			}
			if err != nil {
				t.Fatalf("PutJSONQuery error = %v", err)
			}
			if seenMethod != http.MethodPut || seenPath != "/rest/api/2/issue/PROJ-1" || seenQuery != "expand=changelog&notifyUsers=false" {
				t.Fatalf("method=%q path=%q query=%q", seenMethod, seenPath, seenQuery)
			}
			if seenBody != `{"fields":{"summary":"updated"},"update":{"labels":["ready"]}}` {
				t.Fatalf("body=%q", seenBody)
			}
			if seenContentType != "application/json" || seenAccept != "application/json" || seenAuth != tt.wantAuth {
				t.Fatalf("headers: Content-Type=%q Accept=%q Authorization=%q", seenContentType, seenAccept, seenAuth)
			}
			if out["ok"] != true {
				t.Fatalf("out=%+v", out)
			}
		})
	}
}

func TestClientDoMultipartSendsFieldsFileAndExtraHeaders(t *testing.T) {
	var seenContentType, seenToken, seenFileName, seenFileContent, seenFormValue string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenContentType = r.Header.Get("Content-Type")
		seenToken = r.Header.Get("X-Atlassian-Token")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		seenFormValue = r.FormValue("description")
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("FormFile: %v", err)
		}
		defer file.Close()
		seenFileName = header.Filename
		b, _ := io.ReadAll(file)
		seenFileContent = string(b)
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "10000", "filename": "notes.txt"}})
	}))
	t.Cleanup(server.Close)

	c := New(server.URL, server.Client(), 1<<20)
	var out []map[string]any
	err := c.DoMultipart(context.Background(), auth.NewCredential("alice", "secret"), "/issue/PROJ-1/attachments",
		map[string]string{"description": "upload"}, "file", "notes.txt", strings.NewReader("hello world"),
		map[string]string{"X-Atlassian-Token": "nocheck"}, &out)
	if err != nil {
		t.Fatalf("DoMultipart error = %v", err)
	}
	if !strings.HasPrefix(seenContentType, "multipart/form-data") {
		t.Fatalf("content type = %q", seenContentType)
	}
	if seenToken != "nocheck" {
		t.Fatalf("X-Atlassian-Token = %q", seenToken)
	}
	if seenFileName != "notes.txt" || seenFileContent != "hello world" {
		t.Fatalf("file=%q content=%q", seenFileName, seenFileContent)
	}
	if seenFormValue != "upload" {
		t.Fatalf("form value = %q", seenFormValue)
	}
	if len(out) != 1 || out[0]["id"] != "10000" {
		t.Fatalf("out=%+v", out)
	}
}
