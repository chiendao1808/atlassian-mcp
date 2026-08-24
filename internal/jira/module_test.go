package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var legacyModuleRoster = []string{
	"jira_authenticate",
	"jira_get_issue",
	"jira_add_issue_comment",
	"jira_update_issue_fields",
	"jira_transition_issue",
	"jira_create_issue",
	"jira_bulk_create_issues",
	"jira_delete_issue",
	"jira_assign_issue",
	"jira_search_issues",
	"jira_list_issue_comments",
	"jira_update_issue_comment",
	"jira_delete_issue_comment",
	"jira_list_issue_transitions",
	"jira_add_issue_attachment",
	"jira_delete_issue_attachment",
	"jira_list_issue_worklogs",
	"jira_add_issue_worklog",
	"jira_get_issue_watchers",
	"jira_add_issue_watcher",
	"jira_remove_issue_watcher",
	"jira_vote_issue",
	"jira_unvote_issue",
	"jira_create_issue_link",
	"jira_create_component",
	"jira_get_component",
	"jira_update_component",
	"jira_delete_component",
	"jira_get_component_issue_count",
	"jira_list_project_components",
}

func connectModuleForTest(t *testing.T, module *Module) *mcp.ClientSession {
	t.Helper()

	server := mcp.NewServer(&mcp.Implementation{Name: "test-jira-module-server", Version: "v0"}, nil)
	module.RegisterTools(server)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-jira-module-client", Version: "v0"}, nil)
	clientSession, err := client.Connect(t.Context(), clientTransport, nil)
	if err != nil {
		_ = serverSession.Close()
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() {
		_ = clientSession.Close()
		if err := serverSession.Wait(); err != nil {
			t.Errorf("server session wait: %v", err)
		}
	})
	return clientSession
}

func moduleToolsForTest(t *testing.T, client *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	list, err := client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	registered := make(map[string]*mcp.Tool, len(list.Tools))
	for _, tool := range list.Tools {
		if _, duplicate := registered[tool.Name]; duplicate {
			t.Fatalf("duplicate registered tool %q", tool.Name)
		}
		registered[tool.Name] = tool
	}
	return registered
}

func requireModuleRoster(t *testing.T, registered map[string]*mcp.Tool, want []string) {
	t.Helper()
	got := make([]string, 0, len(registered))
	for name := range registered {
		got = append(got, name)
	}
	sort.Strings(got)
	want = append([]string(nil), want...)
	sort.Strings(want)
	if len(got) != len(want) {
		t.Fatalf("registered tools=%d (%v), want %d (%v)", len(got), got, len(want), want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("registered tools=%v, want %v", got, want)
		}
	}
}

func moduleSchemaMap(t *testing.T, schema any) map[string]any {
	t.Helper()
	data, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("marshal input schema: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal input schema %s: %v", string(data), err)
	}
	return out
}

func requireEmptyAuthSchema(t *testing.T, tool *mcp.Tool) {
	t.Helper()
	schema := moduleSchemaMap(t, tool.InputSchema)
	if properties, ok := schema["properties"].(map[string]any); ok && len(properties) != 0 {
		t.Fatalf("jira_authenticate exposes input properties: %v", properties)
	}
	if required, ok := schema["required"].([]any); ok && len(required) != 0 {
		t.Fatalf("jira_authenticate exposes required input fields: %v", required)
	}
}

func TestModuleRegisterToolsKeepsLegacyRosterForUnsetAndLegacyVersion(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)

	for _, apiVersion := range []string{"", "legacy"} {
		t.Run(map[string]string{"": "unset", "legacy": "legacy"}[apiVersion], func(t *testing.T) {
			env := map[string]string{"JIRA_BASE_URL": server.URL, "JIRA_API_VERSION": apiVersion}
			module := NewModule(func(key string) string { return env[key] })
			if err := module.ValidateStaticConfig(config.Shared{}); err != nil {
				t.Fatalf("ValidateStaticConfig: %v", err)
			}

			client := connectModuleForTest(t, module)
			requireModuleRoster(t, moduleToolsForTest(t, client), legacyModuleRoster)
		})
	}
}

func TestModuleRegisterTools10_7ExposesPartialRosterWithNoCredentialFields(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	env := map[string]string{
		"JIRA_BASE_URL":     server.URL,
		"JIRA_API_VERSION":  "10.7",
		"JIRA_ACCESS_TOKEN": "fixture-access-token-module-10-7",
	}
	module := NewModule(func(key string) string { return env[key] })
	if err := module.ValidateStaticConfig(config.Shared{}); err != nil {
		t.Fatalf("ValidateStaticConfig: %v", err)
	}

	client := connectModuleForTest(t, module)
	registered := moduleToolsForTest(t, client)
	if len(registered) != 36 {
		t.Fatalf("registered tools=%d (%v), want exact partial v10.7 roster", len(registered), registered)
	}
	authTool, ok := registered["jira_authenticate"]
	if !ok {
		t.Fatalf("registered tools=%v, want jira_authenticate", registered)
	}
	if authTool.OutputSchema == nil {
		t.Fatal("jira_authenticate is missing output schema")
	}
	requireEmptyAuthSchema(t, authTool)
	if _, ok := registered["jira_get_fields"]; !ok {
		t.Fatal("v10.7 partial roster is missing jira_get_fields")
	}
	for _, excluded := range []string{
		"jira_list_issue_worklogs",
		"jira_get_issue_watchers",
		"jira_list_project_components",
		"jira_create_project",
		"jira_create_component",
		"jira_create_user",
	} {
		if _, ok := registered[excluded]; ok {
			t.Fatalf("v10.7 roster contains excluded tool %q", excluded)
		}
	}
}

func TestModuleVersionSelectionReplacesPriorServiceAtSDKBoundary(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)

	env := map[string]string{
		"JIRA_BASE_URL":     server.URL,
		"JIRA_API_VERSION":  "10.7",
		"JIRA_ACCESS_TOKEN": "fixture-access-token-module-switch",
	}
	module := NewModule(func(key string) string { return env[key] })
	if err := module.ValidateStaticConfig(config.Shared{}); err != nil {
		t.Fatalf("ValidateStaticConfig(10.7): %v", err)
	}
	v10Client := connectModuleForTest(t, module)
	v10Registered := moduleToolsForTest(t, v10Client)
	if len(v10Registered) != 36 || v10Registered["jira_get_fields"] == nil || v10Registered["jira_create_component"] != nil {
		t.Fatalf("10.7 registration=%v, want partial v10.7-only roster", v10Registered)
	}

	env["JIRA_API_VERSION"] = "legacy"
	if err := module.ValidateStaticConfig(config.Shared{}); err != nil {
		t.Fatalf("ValidateStaticConfig(legacy): %v", err)
	}
	legacyRegistered := moduleToolsForTest(t, connectModuleForTest(t, module))
	if len(legacyRegistered) != len(legacyModuleRoster) || legacyRegistered["jira_create_component"] == nil || legacyRegistered["jira_get_fields"] != nil {
		t.Fatalf("legacy registration=%v, want legacy-only roster", legacyRegistered)
	}
}

func TestModuleDiagnosticFormattingDoesNotExposePAT(t *testing.T) {
	const pat = "fixture-access-token-module-diagnostic"
	env := map[string]string{
		"JIRA_BASE_URL":     "https://jira.example.test",
		"JIRA_API_VERSION":  "10.7",
		"JIRA_ACCESS_TOKEN": pat,
	}
	module := NewModule(func(key string) string { return env[key] })
	if err := module.ValidateStaticConfig(config.Shared{}); err != nil {
		t.Fatalf("ValidateStaticConfig: %v", err)
	}

	if diagnostic := fmt.Sprintf("%+v", module); strings.Contains(diagnostic, pat) {
		t.Fatal("module diagnostic formatting exposes access token")
	}
}

func TestModuleAutoAuthenticate10_7UsesBearerPATAndSDKAuthRevalidates(t *testing.T) {
	const pat = "fixture-PAT-module-success"
	var requests []struct {
		method        string
		path          string
		authorization string
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, struct {
			method        string
			path          string
			authorization string
		}{method: r.Method, path: r.URL.Path, authorization: r.Header.Get("Authorization")})
		if r.URL.Path != "/rest/api/2/myself" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "fixture-user"})
	}))
	t.Cleanup(server.Close)
	env := map[string]string{
		"JIRA_BASE_URL":     server.URL,
		"JIRA_API_VERSION":  "10.7",
		"JIRA_ACCESS_TOKEN": pat,
	}
	module := NewModule(func(key string) string { return env[key] })
	if err := module.ValidateStaticConfig(config.Shared{}); err != nil {
		t.Fatalf("ValidateStaticConfig: %v", err)
	}

	client := connectModuleForTest(t, module)
	var stderr bytes.Buffer
	module.AutoAuthenticate(context.Background(), &stderr)
	if stderr.Len() != 0 {
		t.Fatalf("unexpected successful startup warning: %s", stderr.String())
	}
	if len(requests) != 1 {
		t.Fatalf("startup requests=%d (%v), want exactly one", len(requests), requests)
	}
	if got := requests[0]; got.method != http.MethodGet || got.path != "/rest/api/2/myself" || got.authorization != "Bearer "+pat {
		t.Fatalf("startup request=%+v, want GET /rest/api/2/myself with Bearer auth", got)
	}
	if strings.HasPrefix(requests[0].authorization, "Basic ") {
		t.Fatalf("startup request used Basic auth: %q", requests[0].authorization)
	}

	registered := moduleToolsForTest(t, client)
	authTool := registered["jira_authenticate"]
	if authTool == nil {
		t.Fatalf("registered tools=%v, want jira_authenticate", registered)
	}
	requireEmptyAuthSchema(t, authTool)
	res, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "jira_authenticate", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("jira_authenticate protocol error: %v", err)
	}
	if res.IsError {
		t.Fatalf("jira_authenticate returned protocol error: %#v", res.Content)
	}
	data, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal jira_authenticate result: %v", err)
	}
	if strings.Contains(string(data), pat) {
		t.Fatalf("jira_authenticate result leaked PAT: %s", string(data))
	}
	if len(requests) != 2 || requests[1].method != http.MethodGet || requests[1].path != "/rest/api/2/myself" || requests[1].authorization != "Bearer "+pat {
		t.Fatalf("explicit auth requests=%+v, want a second Bearer GET /rest/api/2/myself", requests)
	}
}

func TestModuleAutoAuthenticate10_7WarnsSanitizedOn401AndKeepsAuthRegistered(t *testing.T) {
	const pat = "fixture-PAT-module-unauthorized"
	var requests []struct {
		method        string
		path          string
		authorization string
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, struct {
			method        string
			path          string
			authorization string
		}{method: r.Method, path: r.URL.Path, authorization: r.Header.Get("Authorization")})
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errorMessages":["upstream rejected fixture-PAT-module-unauthorized"]}`))
	}))
	t.Cleanup(server.Close)
	env := map[string]string{
		"JIRA_BASE_URL":     server.URL,
		"JIRA_API_VERSION":  "10.7",
		"JIRA_ACCESS_TOKEN": pat,
	}
	module := NewModule(func(key string) string { return env[key] })
	if err := module.ValidateStaticConfig(config.Shared{}); err != nil {
		t.Fatalf("ValidateStaticConfig: %v", err)
	}

	client := connectModuleForTest(t, module)
	var stderr bytes.Buffer
	module.AutoAuthenticate(context.Background(), &stderr)
	if len(requests) != 1 {
		t.Fatalf("startup requests=%d, want exactly one", len(requests))
	}
	if got := requests[0]; got.method != http.MethodGet || got.path != "/rest/api/2/myself" || got.authorization != "Bearer "+pat {
		t.Fatalf("startup request=%+v, want GET /rest/api/2/myself with Bearer auth", got)
	}
	if stderr.Len() == 0 {
		t.Fatal("expected sanitized startup warning on 401")
	}
	if strings.Contains(stderr.String(), pat) || strings.Contains(stderr.String(), "upstream rejected") {
		t.Fatalf("startup warning was not sanitized: %q", stderr.String())
	}

	registered := moduleToolsForTest(t, client)
	if len(registered) != 36 || registered["jira_authenticate"] == nil {
		t.Fatalf("registered tools after failed startup=%v, want partial roster with auth retained", registered)
	}
	requireEmptyAuthSchema(t, registered["jira_authenticate"])
	res, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "jira_authenticate", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("jira_authenticate protocol error: %v", err)
	}
	data, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal failed auth result: %v", err)
	}
	if strings.Contains(string(data), pat) {
		t.Fatalf("failed jira_authenticate result leaked PAT: %s", string(data))
	}
	if len(requests) != 2 {
		t.Fatalf("requests after explicit auth=%d, want 2", len(requests))
	}
}

func TestModuleUsesSharedTLSClientConfig(t *testing.T) {
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, []byte("not pem"), 0600); err != nil {
		t.Fatal(err)
	}
	module := NewModule(func(key string) string {
		switch key {
		case "JIRA_BASE_URL":
			return "https://jira.internal.example.com/jira"
		case "JIRA_CA_FILE":
			return ca
		default:
			return ""
		}
	})
	err := module.ValidateStaticConfig(config.Shared{TLSVerify: true})
	if err == nil || !strings.Contains(err.Error(), "PEM") {
		t.Fatalf("expected shared transport CA validation error, got %v", err)
	}
}

func TestAutoAuthenticateUsesEnvironmentCredentialsWhenPresent(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/rest/api/2/serverInfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"version": "6.4.14"})
		case "/rest/api/2/myself":
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "alice"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	env := map[string]string{
		"JIRA_BASE_URL": server.URL,
		"JIRA_USERNAME": "alice",
		"JIRA_PASSWORD": "secret",
	}
	module := NewModule(func(key string) string { return env[key] })
	if err := module.ValidateStaticConfig(config.Shared{}); err != nil {
		t.Fatalf("ValidateStaticConfig: %v", err)
	}

	var stderr bytes.Buffer
	module.AutoAuthenticate(context.Background(), &stderr)

	if got := paths; len(got) != 2 || got[0] != "/rest/api/2/serverInfo" || got[1] != "/rest/api/2/myself" {
		t.Fatalf("paths=%v", got)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
}

func TestAutoAuthenticateSkipsNetworkWhenCredentialsAbsent(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls++
	}))
	t.Cleanup(server.Close)

	env := map[string]string{"JIRA_BASE_URL": server.URL}
	module := NewModule(func(key string) string { return env[key] })
	if err := module.ValidateStaticConfig(config.Shared{}); err != nil {
		t.Fatalf("ValidateStaticConfig: %v", err)
	}

	var stderr bytes.Buffer
	module.AutoAuthenticate(context.Background(), &stderr)

	if calls != 0 {
		t.Fatalf("auto-authenticate without credentials sent %d requests", calls)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr when credentials are absent: %s", stderr.String())
	}
}

func TestAutoAuthenticateLogsWarningOnFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied", http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)

	env := map[string]string{
		"JIRA_BASE_URL": server.URL,
		"JIRA_USERNAME": "alice",
		"JIRA_PASSWORD": "wrong",
	}
	module := NewModule(func(key string) string { return env[key] })
	if err := module.ValidateStaticConfig(config.Shared{}); err != nil {
		t.Fatalf("ValidateStaticConfig: %v", err)
	}

	var stderr bytes.Buffer
	module.AutoAuthenticate(context.Background(), &stderr)

	if !strings.Contains(stderr.String(), "automatic authentication") {
		t.Fatalf("expected a logged warning, got: %q", stderr.String())
	}
}
