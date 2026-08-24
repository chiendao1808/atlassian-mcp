package issue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/client"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
)

const t06BearerToken = "t06-fixture-token"

type Service struct{ *common.Service }

func newT06Service(t *testing.T, handler http.Handler) *Service {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	httpClient := client.New(server.URL, server.Client(), 1<<20).WithAuthenticator(client.NewBearerAuthenticator(t06BearerToken))
	return &Service{common.NewService(httpClient)}
}

func (s *Service) GetIssue(ctx context.Context, input GetIssueInput) result.Envelope {
	return GetIssue(ctx, s.Service, input)
}

func (s *Service) CreateIssue(ctx context.Context, input CreateIssueInput) result.Envelope {
	return CreateIssue(ctx, s.Service, input)
}

func (s *Service) BulkCreateIssues(ctx context.Context, input BulkCreateIssuesInput) result.Envelope {
	return BulkCreateIssues(ctx, s.Service, input)
}

func (s *Service) UpdateIssueFields(ctx context.Context, input UpdateIssueInput) result.Envelope {
	return UpdateIssueFields(ctx, s.Service, input)
}

func (s *Service) DeleteIssue(ctx context.Context, input DeleteIssueInput) result.Envelope {
	return DeleteIssue(ctx, s.Service, input)
}

func (s *Service) AssignIssue(ctx context.Context, input AssignIssueInput) result.Envelope {
	return AssignIssue(ctx, s.Service, input)
}

func (s *Service) ArchiveIssue(ctx context.Context, input ArchiveIssueInput) result.Envelope {
	return ArchiveIssue(ctx, s.Service, input)
}

func (s *Service) RestoreIssue(ctx context.Context, input RestoreIssueInput) result.Envelope {
	return RestoreIssue(ctx, s.Service, input)
}

func (s *Service) GetIssueEditMeta(ctx context.Context, input GetIssueEditMetaInput) result.Envelope {
	return GetIssueEditMeta(ctx, s.Service, input)
}

func (s *Service) GetCreateIssueTypes(ctx context.Context, input GetCreateIssueTypesInput) result.Envelope {
	return GetCreateIssueTypes(ctx, s.Service, input)
}

func (s *Service) GetCreateFields(ctx context.Context, input GetCreateFieldsInput) result.Envelope {
	return GetCreateFields(ctx, s.Service, input)
}

func (s *Service) ListIssueTransitions(ctx context.Context, input ListIssueTransitionsInput) result.Envelope {
	return ListIssueTransitions(ctx, s.Service, input)
}

func (s *Service) TransitionIssue(ctx context.Context, input TransitionIssueInput) result.Envelope {
	return TransitionIssue(ctx, s.Service, input)
}

func (s *Service) SearchIssues(ctx context.Context, input SearchIssuesInput) result.Envelope {
	return SearchIssues(ctx, s.Service, input)
}

func (s *Service) ListIssueComments(ctx context.Context, input ListIssueCommentsInput) result.Envelope {
	return ListIssueComments(ctx, s.Service, input)
}

func (s *Service) AddIssueComment(ctx context.Context, input AddIssueCommentInput) result.Envelope {
	return AddIssueComment(ctx, s.Service, input)
}

func (s *Service) GetIssueComment(ctx context.Context, input GetIssueCommentInput) result.Envelope {
	return GetIssueComment(ctx, s.Service, input)
}

func (s *Service) UpdateIssueComment(ctx context.Context, input UpdateIssueCommentInput) result.Envelope {
	return UpdateIssueComment(ctx, s.Service, input)
}

func (s *Service) DeleteIssueComment(ctx context.Context, input DeleteIssueCommentInput) result.Envelope {
	return DeleteIssueComment(ctx, s.Service, input)
}

func decodeT06Body(t *testing.T, r *http.Request) any {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return nil
	}
	var body any
	if err := json.Unmarshal(b, &body); err != nil {
		t.Fatalf("decode request body %q: %v", string(b), err)
	}
	return body
}

func writeT06Response(w http.ResponseWriter, status int) {
	w.WriteHeader(status)
	if status != http.StatusNoContent {
		_, _ = io.WriteString(w, `{"id":"10001","key":"PROJ-1","fields":{"summary":"T06"}}`)
	}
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

func assertT06Request(t *testing.T, r *http.Request, method, path string, query map[string][]string, body any) {
	t.Helper()
	if r.Method != method {
		t.Fatalf("method=%q, want %q", r.Method, method)
	}
	if r.URL.Path != path {
		t.Fatalf("path=%q, want %q", r.URL.Path, path)
	}
	if query == nil {
		query = map[string][]string{}
	}
	if !reflect.DeepEqual(map[string][]string(r.URL.Query()), query) {
		t.Fatalf("query=%v, want %v", r.URL.Query(), query)
	}
	if got := r.Header.Get("Authorization"); got != "Bearer "+t06BearerToken {
		t.Fatalf("Authorization=%q, want Bearer fixture", got)
	}
	if got := decodeT06Body(t, r); !reflect.DeepEqual(got, body) {
		t.Fatalf("body=%#v, want %#v", got, body)
	}
}

func TestIssueMethodsMatchT06WireContracts(t *testing.T) {
	fields := map[string]any{
		"project": map[string]any{"key": "PROJ"},
		"summary": "T06 issue",
	}
	update := map[string]any{"labels": []any{map[string]any{"add": "t06"}}}
	transition := map[string]any{"id": "31"}
	historyMetadata := map[string]any{"activityDescription": "T06 contract test"}
	startAt, maxResults := 0, 50

	tests := []struct {
		name   string
		tool   string
		status int
		method string
		path   string
		query  map[string][]string
		body   any
		call   func(*Service) result.Envelope
	}{
		{
			name:   "get issue",
			tool:   "jira_get_issue",
			status: http.StatusOK,
			method: http.MethodGet,
			path:   "/rest/api/2/issue/PROJ-1",
			query: map[string][]string{
				"expand":        {"names,changelog"},
				"fields":        {"summary,status"},
				"properties":    {"prop.one,prop.two"},
				"updateHistory": {"true"},
			},
			call: func(s *Service) result.Envelope {
				return s.GetIssue(context.Background(), GetIssueInput{
					IssueIDOrKey:  "PROJ-1",
					Fields:        []string{"summary", "status"},
					Expand:        []string{"names", "changelog"},
					UpdateHistory: true,
					Properties:    []string{"prop.one", "prop.two"},
				})
			},
		},
		{
			name:   "create issue",
			tool:   "jira_create_issue",
			status: http.StatusCreated,
			method: http.MethodPost,
			path:   "/rest/api/2/issue",
			query:  map[string][]string{"updateHistory": {"true"}},
			body: map[string]any{
				"fields":          fields,
				"update":          update,
				"transition":      transition,
				"historyMetadata": historyMetadata,
			},
			call: func(s *Service) result.Envelope {
				return s.CreateIssue(context.Background(), CreateIssueInput{
					Fields:          fields,
					Update:          update,
					Transition:      transition,
					HistoryMetadata: historyMetadata,
					UpdateHistory:   true,
				})
			},
		},
		{
			name:   "bulk create issues",
			tool:   "jira_bulk_create_issues",
			status: http.StatusCreated,
			method: http.MethodPost,
			path:   "/rest/api/2/issue/bulk",
			body: map[string]any{
				"issueUpdates": []any{
					map[string]any{"fields": fields},
					map[string]any{"fields": fields, "update": update},
				},
			},
			call: func(s *Service) result.Envelope {
				return s.BulkCreateIssues(context.Background(), BulkCreateIssuesInput{
					IssueUpdates: []map[string]any{
						{"fields": fields},
						{"fields": fields, "update": update},
					},
				})
			},
		},
		{
			name:   "update issue fields",
			tool:   "jira_update_issue_fields",
			status: http.StatusNoContent,
			method: http.MethodPut,
			path:   "/rest/api/2/issue/PROJ-1",
			query:  map[string][]string{"notifyUsers": {"true"}},
			body: map[string]any{
				"fields":          fields,
				"update":          update,
				"transition":      transition,
				"historyMetadata": historyMetadata,
			},
			call: func(s *Service) result.Envelope {
				return s.UpdateIssueFields(context.Background(), UpdateIssueInput{
					IssueIDOrKey:    "PROJ-1",
					Fields:          fields,
					Update:          update,
					Transition:      transition,
					HistoryMetadata: historyMetadata,
					NotifyUsers:     true,
				})
			},
		},
		{
			name:   "delete issue",
			tool:   "jira_delete_issue",
			status: http.StatusNoContent,
			method: http.MethodDelete,
			path:   "/rest/api/2/issue/PROJ-1",
			query:  map[string][]string{"deleteSubtasks": {"true"}},
			call: func(s *Service) result.Envelope {
				return s.DeleteIssue(context.Background(), DeleteIssueInput{IssueIDOrKey: "PROJ-1", DeleteSubtasks: true})
			},
		},
		{
			name:   "assign issue",
			tool:   "jira_assign_issue",
			status: http.StatusNoContent,
			method: http.MethodPut,
			path:   "/rest/api/2/issue/PROJ-1/assignee",
			body:   map[string]any{"name": "alice"},
			call: func(s *Service) result.Envelope {
				return s.AssignIssue(context.Background(), AssignIssueInput{IssueIDOrKey: "PROJ-1", Name: "alice"})
			},
		},
		{
			name:   "archive issue",
			tool:   "jira_archive_issue",
			status: http.StatusNoContent,
			method: http.MethodPut,
			path:   "/rest/api/2/issue/PROJ-1/archive",
			query:  map[string][]string{"notifyUsers": {"true"}},
			call: func(s *Service) result.Envelope {
				return s.ArchiveIssue(context.Background(), ArchiveIssueInput{IssueIDOrKey: "PROJ-1", NotifyUsers: true})
			},
		},
		{
			name:   "restore issue",
			tool:   "jira_restore_issue",
			status: http.StatusNoContent,
			method: http.MethodPut,
			path:   "/rest/api/2/issue/PROJ-1/restore",
			query:  map[string][]string{"notifyUsers": {"true"}},
			call: func(s *Service) result.Envelope {
				return s.RestoreIssue(context.Background(), RestoreIssueInput{IssueIDOrKey: "PROJ-1", NotifyUsers: true})
			},
		},
		{
			name:   "get edit metadata",
			tool:   "jira_get_issue_editmeta",
			status: http.StatusOK,
			method: http.MethodGet,
			path:   "/rest/api/2/issue/PROJ-1/editmeta",
			call: func(s *Service) result.Envelope {
				return s.GetIssueEditMeta(context.Background(), GetIssueEditMetaInput{IssueIDOrKey: "PROJ-1"})
			},
		},
		{
			name:   "get create issue types",
			tool:   "jira_get_create_issue_types",
			status: http.StatusOK,
			method: http.MethodGet,
			path:   "/rest/api/2/issue/createmeta/PROJ/issuetypes",
			query:  map[string][]string{"startAt": {"0"}, "maxResults": {"50"}},
			call: func(s *Service) result.Envelope {
				return s.GetCreateIssueTypes(context.Background(), GetCreateIssueTypesInput{ProjectIDOrKey: "PROJ", StartAt: &startAt, MaxResults: &maxResults})
			},
		},
		{
			name:   "get create fields",
			tool:   "jira_get_create_fields",
			status: http.StatusOK,
			method: http.MethodGet,
			path:   "/rest/api/2/issue/createmeta/PROJ/issuetypes/10002",
			query:  map[string][]string{"startAt": {"0"}, "maxResults": {"50"}},
			call: func(s *Service) result.Envelope {
				return s.GetCreateFields(context.Background(), GetCreateFieldsInput{ProjectIDOrKey: "PROJ", IssueTypeID: "10002", StartAt: &startAt, MaxResults: &maxResults})
			},
		},
		{
			name:   "get issue transitions",
			tool:   "jira_list_issue_transitions",
			status: http.StatusOK,
			method: http.MethodGet,
			path:   "/rest/api/2/issue/PROJ-1/transitions",
			query:  map[string][]string{"transitionId": {"31"}, "expand": {"transitions.fields"}},
			call: func(s *Service) result.Envelope {
				return s.ListIssueTransitions(context.Background(), ListIssueTransitionsInput{IssueIDOrKey: "PROJ-1", TransitionID: "31", Expand: []string{"transitions.fields"}})
			},
		},
		{
			name:   "perform transition",
			tool:   "jira_transition_issue",
			status: http.StatusNoContent,
			method: http.MethodPost,
			path:   "/rest/api/2/issue/PROJ-1/transitions",
			body: map[string]any{
				"transition":      transition,
				"fields":          fields,
				"update":          update,
				"historyMetadata": historyMetadata,
			},
			call: func(s *Service) result.Envelope {
				return s.TransitionIssue(context.Background(), TransitionIssueInput{
					IssueIDOrKey:    "PROJ-1",
					Transition:      transition,
					Fields:          fields,
					Update:          update,
					HistoryMetadata: historyMetadata,
				})
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var seen *http.Request
			serverHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen = snapshotT06Request(t, r)
				writeT06Response(w, tc.status)
			})
			svc := newT06Service(t, serverHandler)
			out := tc.call(svc)
			if !out.Success {
				t.Fatalf("out=%+v", out)
			}
			if out.Tool != tc.tool {
				t.Fatalf("tool=%q, want canonical %q", out.Tool, tc.tool)
			}
			if seen == nil {
				t.Fatal("service made no request")
			}
			assertT06Request(t, seen, tc.method, tc.path, tc.query, tc.body)
		})
	}
}

func TestIssueMethodsRejectUnsafePathSegmentsBeforeNetwork(t *testing.T) {
	cases := []struct {
		name string
		call func(*Service) result.Envelope
	}{
		{
			name: "get issue",
			call: func(s *Service) result.Envelope {
				return s.GetIssue(context.Background(), GetIssueInput{IssueIDOrKey: "PROJ/1"})
			},
		},
		{
			name: "update issue",
			call: func(s *Service) result.Envelope {
				return s.UpdateIssueFields(context.Background(), UpdateIssueInput{IssueIDOrKey: "PROJ/1", Fields: map[string]any{"summary": "bad"}})
			},
		},
		{
			name: "delete issue",
			call: func(s *Service) result.Envelope {
				return s.DeleteIssue(context.Background(), DeleteIssueInput{IssueIDOrKey: "PROJ/1"})
			},
		},
		{
			name: "assign issue",
			call: func(s *Service) result.Envelope {
				return s.AssignIssue(context.Background(), AssignIssueInput{IssueIDOrKey: "PROJ/1", Name: "alice"})
			},
		},
		{
			name: "archive issue",
			call: func(s *Service) result.Envelope {
				return s.ArchiveIssue(context.Background(), ArchiveIssueInput{IssueIDOrKey: "PROJ/1"})
			},
		},
		{
			name: "restore issue",
			call: func(s *Service) result.Envelope {
				return s.RestoreIssue(context.Background(), RestoreIssueInput{IssueIDOrKey: "PROJ/1"})
			},
		},
		{
			name: "edit metadata",
			call: func(s *Service) result.Envelope {
				return s.GetIssueEditMeta(context.Background(), GetIssueEditMetaInput{IssueIDOrKey: "PROJ/1"})
			},
		},
		{
			name: "create issue types project",
			call: func(s *Service) result.Envelope {
				return s.GetCreateIssueTypes(context.Background(), GetCreateIssueTypesInput{ProjectIDOrKey: "PROJ/1"})
			},
		},
		{
			name: "create fields project",
			call: func(s *Service) result.Envelope {
				return s.GetCreateFields(context.Background(), GetCreateFieldsInput{ProjectIDOrKey: "PROJ/1", IssueTypeID: "10002"})
			},
		},
		{
			name: "create fields issue type",
			call: func(s *Service) result.Envelope {
				return s.GetCreateFields(context.Background(), GetCreateFieldsInput{ProjectIDOrKey: "PROJ", IssueTypeID: "100/2"})
			},
		},
		{
			name: "list transitions",
			call: func(s *Service) result.Envelope {
				return s.ListIssueTransitions(context.Background(), ListIssueTransitionsInput{IssueIDOrKey: "PROJ/1"})
			},
		},
		{
			name: "perform transition",
			call: func(s *Service) result.Envelope {
				return s.TransitionIssue(context.Background(), TransitionIssueInput{IssueIDOrKey: "PROJ/1", Transition: map[string]any{"id": "31"}})
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			svc := newT06Service(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
			out := tc.call(svc)
			if out.Success || out.Error == nil || out.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("out=%+v", out)
			}
			if calls != 0 {
				t.Fatalf("invalid path sent %d requests", calls)
			}
		})
	}
}

func TestIssueErrorsAreSanitized(t *testing.T) {
	const secret = t06BearerToken
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprintf(w, `{"errorMessages":["denied %s"],"errors":{"summary":"%s"}}`, secret, secret)
	}))

	out := svc.GetIssue(context.Background(), GetIssueInput{IssueIDOrKey: "PROJ-1"})
	if out.Success || out.Error == nil || out.Error.Code != "UPSTREAM_PERMISSION_DENIED" {
		t.Fatalf("out=%+v", out)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal error envelope: %v", err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatalf("error envelope leaked bearer token: %s", raw)
	}
}

func TestIssueResponseIsRedacted(t *testing.T) {
	const secret = "t06-response-secret"
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"10001","token":%q,"authorization":%q,"fields":{"summary":"safe"}}`, secret, "Bearer "+secret)
	}))

	out := svc.GetIssue(context.Background(), GetIssueInput{IssueIDOrKey: "PROJ-1"})
	if !out.Success {
		t.Fatalf("out=%+v", out)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal response envelope: %v", err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatalf("response envelope leaked secret: %s", raw)
	}
	if !strings.Contains(string(raw), "[REDACTED]") {
		t.Fatalf("response envelope did not show redaction: %s", raw)
	}
}
