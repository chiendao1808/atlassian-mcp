package user

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/client"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const t13ResponseSecret = "t13-user-response-secret"
const t06BearerToken = "t06-fixture-token"

type Service struct{ *common.Service }

func newT06Service(t *testing.T, handler http.Handler) *Service {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	httpClient := client.New(server.URL, server.Client(), 1<<20).WithAuthenticator(client.NewBearerAuthenticator(t06BearerToken))
	return &Service{common.NewService(httpClient)}
}

func snapshotT06Request(t *testing.T, r *http.Request) *http.Request {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read request body in handler: %v", err)
	}
	_ = r.Body.Close()
	snapshot := r.Clone(r.Context())
	snapshot.Body = io.NopCloser(bytes.NewReader(body))
	return snapshot
}

func (s *Service) GetCurrentUser(ctx context.Context, input struct{}) result.Envelope {
	return GetCurrentUser(ctx, s.Service, input)
}

func (s *Service) GetUser(ctx context.Context, input GetUserInput) result.Envelope {
	return GetUser(ctx, s.Service, input)
}

func (s *Service) SearchUsers(ctx context.Context, input SearchUsersInput) result.Envelope {
	return SearchUsers(ctx, s.Service, input)
}

func (s *Service) PickUsers(ctx context.Context, input PickUsersInput) result.Envelope {
	return PickUsers(ctx, s.Service, input)
}

func (s *Service) FindAssignableUsers(ctx context.Context, input FindAssignableUsersInput) result.Envelope {
	return FindAssignableUsers(ctx, s.Service, input)
}

func decodeT13Input(t *testing.T, raw string, input any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), input); err != nil {
		t.Fatalf("decode input %q: %v", raw, err)
	}
}

func assertT13ReadRequest(t *testing.T, r *http.Request, path string, wantQuery map[string][]string) {
	t.Helper()
	if r.Method != http.MethodGet || r.URL.Path != path {
		t.Fatalf("method=%q path=%q, want GET %s", r.Method, r.URL.Path, path)
	}
	if !reflect.DeepEqual(map[string][]string(r.URL.Query()), wantQuery) {
		t.Fatalf("query=%v, want %v", r.URL.Query(), wantQuery)
	}
	if got := r.Header.Get("Authorization"); got != "Bearer "+t06BearerToken {
		t.Fatalf("Authorization=%q, want Bearer fixture", got)
	}
}

func assertT13Redacted(t *testing.T, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if strings.Contains(string(raw), t13ResponseSecret) || !strings.Contains(string(raw), "[REDACTED]") {
		t.Fatalf("response redaction=%s", raw)
	}
}

func writeT13UserResponse(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(body); err != nil {
		panic(err)
	}
}

func TestGetCurrentUserUsesMyselfBearerAndRedactsResponse(t *testing.T) {
	var seen *http.Request
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = snapshotT06Request(t, r)
		writeT13UserResponse(w, map[string]any{
			"name":   "integration-user",
			"active": true,
			"token":  t13ResponseSecret,
		})
	}))

	out := svc.GetCurrentUser(context.Background(), struct{}{})
	if !out.Success || out.Tool != "jira_get_current_user" {
		t.Fatalf("out=%+v, want successful jira_get_current_user", out)
	}
	if seen == nil {
		t.Fatal("service made no request")
	}
	assertT13ReadRequest(t, seen, "/rest/api/2/myself", map[string][]string{})
	assertT13Redacted(t, out)
}

func TestGetUserUsesExactlyOneUsernameOrKeySelector(t *testing.T) {
	tests := []struct {
		name      string
		inputJSON string
		query     map[string][]string
	}{
		{
			name:      "username selector",
			inputJSON: `{"username":"john.doe"}`,
			query:     map[string][]string{"username": {"john.doe"}},
		},
		{
			name:      "key selector with include deleted",
			inputJSON: `{"key":"JIRAUSER10002","includeDeleted":true}`,
			query: map[string][]string{
				"key":            {"JIRAUSER10002"},
				"includeDeleted": {"true"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var seen *http.Request
			svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen = snapshotT06Request(t, r)
				writeT13UserResponse(w, map[string]any{
					"name":   "john.doe",
					"active": true,
					"token":  t13ResponseSecret,
				})
			}))

			var input GetUserInput
			decodeT13Input(t, tc.inputJSON, &input)
			out := svc.GetUser(context.Background(), input)
			if !out.Success || out.Tool != "jira_get_user" {
				t.Fatalf("out=%+v, want successful jira_get_user", out)
			}
			if seen == nil {
				t.Fatal("service made no request")
			}
			assertT13ReadRequest(t, seen, "/rest/api/2/user", tc.query)
			assertT13Redacted(t, out)
		})
	}
}

func TestGetUserRejectsMissingOrAmbiguousSelectorBeforeNetwork(t *testing.T) {
	for _, tc := range []struct {
		name      string
		inputJSON string
	}{
		{name: "missing selector", inputJSON: `{}`},
		{name: "both selectors", inputJSON: `{"username":"john.doe","key":"JIRAUSER10002"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			svc := newT06Service(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
			var input GetUserInput
			decodeT13Input(t, tc.inputJSON, &input)

			out := svc.GetUser(context.Background(), input)
			if out.Success || out.Error == nil || out.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("out=%+v, want selector validation failure", out)
			}
			if calls != 0 {
				t.Fatalf("invalid selector sent %d requests", calls)
			}
		})
	}
}

func TestUserQueriesOmitUnsetOptionalsAndPreserveExplicitFalse(t *testing.T) {
	falseValue := false
	tests := []struct {
		name     string
		path     string
		response any
		want     map[string][]string
		invoke   func(*Service) bool
	}{
		{
			name:     "get user explicit false selector flag",
			path:     "/rest/api/2/user",
			response: map[string]any{},
			want: map[string][]string{
				"key":            {"JIRAUSER10002"},
				"includeDeleted": {"false"},
			},
			invoke: func(s *Service) bool {
				return s.GetUser(context.Background(), GetUserInput{Key: "JIRAUSER10002", IncludeDeleted: &falseValue}).Success
			},
		},
		{
			name:     "search users unset optionals",
			path:     "/rest/api/2/user/search",
			response: []any{},
			want:     map[string][]string{},
			invoke: func(s *Service) bool {
				return s.SearchUsers(context.Background(), SearchUsersInput{}).Success
			},
		},
		{
			name:     "pick users unset optionals",
			path:     "/rest/api/2/user/picker",
			response: map[string]any{},
			want:     map[string][]string{"query": {"john"}},
			invoke: func(s *Service) bool {
				return s.PickUsers(context.Background(), PickUsersInput{Query: "john"}).Success
			},
		},
		{
			name:     "assignable users unset optionals",
			path:     "/rest/api/2/user/assignable/search",
			response: []any{},
			want:     map[string][]string{"issueKey": {"PROJ-123"}},
			invoke: func(s *Service) bool {
				return s.FindAssignableUsers(context.Background(), FindAssignableUsersInput{IssueKey: "PROJ-123"}).Success
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var seen *http.Request
			svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen = snapshotT06Request(t, r)
				writeT13UserResponse(w, tc.response)
			}))

			if !tc.invoke(svc) {
				t.Fatal("user query returned failure")
			}
			if seen == nil {
				t.Fatal("service made no request")
			}
			assertT13ReadRequest(t, seen, tc.path, tc.want)
		})
	}
}

func TestSearchUsersUsesPagingAndActiveInactiveFilters(t *testing.T) {
	var seen *http.Request
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = snapshotT06Request(t, r)
		writeT13UserResponse(w, []any{
			map[string]any{"name": "john.doe", "active": true, "token": t13ResponseSecret},
			map[string]any{"name": "john.smith", "active": false},
		})
	}))

	var input SearchUsersInput
	decodeT13Input(t, `{"username":"john","startAt":0,"maxResults":50,"includeActive":false,"includeInactive":true}`, &input)
	out := svc.SearchUsers(context.Background(), input)
	if !out.Success || out.Tool != "jira_search_users" {
		t.Fatalf("out=%+v, want successful jira_search_users", out)
	}
	if seen == nil {
		t.Fatal("service made no request")
	}
	assertT13ReadRequest(t, seen, "/rest/api/2/user/search", map[string][]string{
		"username":        {"john"},
		"startAt":         {"0"},
		"maxResults":      {"50"},
		"includeActive":   {"false"},
		"includeInactive": {"true"},
	})
	assertT13Redacted(t, out)
}

func TestPickUsersUsesQueryExclusionsAndAvatarFlag(t *testing.T) {
	var seen *http.Request
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = snapshotT06Request(t, r)
		writeT13UserResponse(w, map[string]any{
			"users": []any{map[string]any{"name": "john.doe", "token": t13ResponseSecret}},
			"total": 1,
		})
	}))

	var input PickUsersInput
	decodeT13Input(t, `{"query":"john","maxResults":10,"exclude":["alice","bob"],"showAvatar":true}`, &input)
	out := svc.PickUsers(context.Background(), input)
	if !out.Success || out.Tool != "jira_pick_users" {
		t.Fatalf("out=%+v, want successful jira_pick_users", out)
	}
	if seen == nil {
		t.Fatal("service made no request")
	}
	assertT13ReadRequest(t, seen, "/rest/api/2/user/picker", map[string][]string{
		"query":      {"john"},
		"maxResults": {"10"},
		"exclude":    {"alice,bob"},
		"showAvatar": {"true"},
	})
	assertT13Redacted(t, out)
}

func TestPickUsersRejectsBlankQueryBeforeNetwork(t *testing.T) {
	for _, tc := range []struct {
		name      string
		inputJSON string
	}{
		{name: "missing query", inputJSON: `{}`},
		{name: "blank query", inputJSON: `{"query":"  "}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			svc := newT06Service(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
			var input PickUsersInput
			decodeT13Input(t, tc.inputJSON, &input)

			out := svc.PickUsers(context.Background(), input)
			if out.Success || out.Error == nil || out.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("out=%+v, want query validation failure", out)
			}
			if calls != 0 {
				t.Fatalf("invalid query sent %d requests", calls)
			}
		})
	}
}

func TestFindAssignableUsersUsesIssueOrProjectContext(t *testing.T) {
	tests := []struct {
		name      string
		inputJSON string
		query     map[string][]string
	}{
		{
			name:      "issue context",
			inputJSON: `{"username":"john","issueKey":"PROJ-123","actionDescriptorId":31,"maxResults":50}`,
			query: map[string][]string{
				"username":           {"john"},
				"issueKey":           {"PROJ-123"},
				"actionDescriptorId": {"31"},
				"maxResults":         {"50"},
			},
		},
		{
			name:      "project context",
			inputJSON: `{"username":"john","project":"PROJ","actionDescriptorId":31,"maxResults":50}`,
			query: map[string][]string{
				"username":           {"john"},
				"project":            {"PROJ"},
				"actionDescriptorId": {"31"},
				"maxResults":         {"50"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var seen *http.Request
			svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen = snapshotT06Request(t, r)
				writeT13UserResponse(w, []any{map[string]any{"name": "john.doe", "token": t13ResponseSecret}})
			}))

			var input FindAssignableUsersInput
			decodeT13Input(t, tc.inputJSON, &input)
			out := svc.FindAssignableUsers(context.Background(), input)
			if !out.Success || out.Tool != "jira_find_assignable_users" {
				t.Fatalf("out=%+v, want successful jira_find_assignable_users", out)
			}
			if seen == nil {
				t.Fatal("service made no request")
			}
			assertT13ReadRequest(t, seen, "/rest/api/2/user/assignable/search", tc.query)
			assertT13Redacted(t, out)
		})
	}
}

func TestFindAssignableUsersRejectsMissingOrAmbiguousContextBeforeNetwork(t *testing.T) {
	for _, tc := range []struct {
		name      string
		inputJSON string
	}{
		{name: "neither context", inputJSON: `{}`},
		{name: "blank contexts", inputJSON: `{"issueKey":" ","project":"\t"}`},
		{name: "both contexts", inputJSON: `{"issueKey":"PROJ-123","project":"PROJ"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			svc := newT06Service(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
			var input FindAssignableUsersInput
			decodeT13Input(t, tc.inputJSON, &input)

			out := svc.FindAssignableUsers(context.Background(), input)
			if out.Success || out.Error == nil || out.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("out=%+v, want issue/project validation failure", out)
			}
			if calls != 0 {
				t.Fatalf("invalid context sent %d requests", calls)
			}
		})
	}
}

func TestUserDefinitionsExcludeMutations(t *testing.T) {
	defs := []*mcp.Tool{
		{Name: "jira_create_user"},
		{Name: "jira_delete_user"},
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "test-jira-user-server", Version: "v0"}, nil)
	Register(common.NewService(nil), server, defs)

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-jira-user-client", Version: "v0"}, nil)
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

	list, err := clientSession.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, def := range list.Tools {
		if def.Name == "jira_create_user" || def.Name == "jira_delete_user" {
			t.Fatalf("out-of-scope user mutation registered: %q", def.Name)
		}
	}
}
