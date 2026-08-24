package issue

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/result"
)

func TestCommentMethodsMatchT07WireContracts(t *testing.T) {
	startAt, maxResults := 0, 20
	visibility := &Visibility{Type: "role", Value: "Developers"}
	listResponse := map[string]any{
		"startAt":    0,
		"maxResults": 20,
		"total":      1,
		"comments": []any{
			map[string]any{"id": "10011", "body": "Existing deployment comment."},
		},
	}
	listData := map[string]any{
		"startAt":    float64(0),
		"maxResults": float64(20),
		"total":      float64(1),
		"comments": []any{
			map[string]any{"id": "10011", "body": "Existing deployment comment."},
		},
	}
	addVisibleResponse := map[string]any{
		"id":         "10011",
		"body":       "Deployment completed successfully.",
		"visibility": map[string]any{"type": "role", "value": "Developers"},
	}
	addWithoutVisibilityResponse := map[string]any{
		"id":   "10012",
		"body": "No visibility restriction.",
	}
	getResponse := map[string]any{
		"id":   "10011",
		"body": "Existing deployment comment.",
	}
	getData := map[string]any{
		"id":   "10011",
		"body": "Existing deployment comment.",
	}
	updateVisibleResponse := map[string]any{
		"id":         "10011",
		"body":       "Updated for Developers.",
		"visibility": map[string]any{"type": "role", "value": "Developers"},
	}
	updateWithoutVisibilityResponse := map[string]any{
		"id":   "10011",
		"body": "Updated deployment result.",
	}

	tests := []struct {
		name     string
		tool     string
		status   int
		method   string
		path     string
		query    map[string][]string
		body     any
		response any
		wantData any
		call     func(*Service) result.Envelope
	}{
		{
			name:     "list comments",
			tool:     "jira_list_issue_comments",
			status:   http.StatusOK,
			method:   http.MethodGet,
			path:     "/rest/api/2/issue/PROJ-1/comment",
			response: listResponse,
			wantData: listData,
			query: map[string][]string{
				"startAt":    {"0"},
				"maxResults": {"20"},
				"orderBy":    {"-created"},
				"expand":     {"renderedBody,properties"},
			},
			call: func(s *Service) result.Envelope {
				return s.ListIssueComments(context.Background(), ListIssueCommentsInput{
					IssueIDOrKey: "PROJ-1",
					StartAt:      &startAt,
					MaxResults:   &maxResults,
					OrderBy:      "-created",
					Expand:       []string{"renderedBody", "properties"},
				})
			},
		},
		{
			name:     "add comment with visibility",
			tool:     "jira_add_issue_comment",
			status:   http.StatusCreated,
			method:   http.MethodPost,
			path:     "/rest/api/2/issue/PROJ-1/comment",
			query:    map[string][]string{"expand": {"renderedBody,properties"}},
			response: addVisibleResponse,
			wantData: map[string]any{
				"id":         "10011",
				"body":       "Deployment completed successfully.",
				"visibility": map[string]any{"type": "role", "value": "Developers"},
			},
			body: map[string]any{
				"body":       "Deployment completed successfully.",
				"visibility": map[string]any{"type": "role", "value": "Developers"},
			},
			call: func(s *Service) result.Envelope {
				return s.AddIssueComment(context.Background(), AddIssueCommentInput{
					IssueIDOrKey: "PROJ-1",
					Body:         "Deployment completed successfully.",
					Visibility:   visibility,
					Expand:       []string{"renderedBody", "properties"},
				})
			},
		},
		{
			name:     "add comment without visibility",
			tool:     "jira_add_issue_comment",
			status:   http.StatusCreated,
			method:   http.MethodPost,
			path:     "/rest/api/2/issue/PROJ-1/comment",
			query:    map[string][]string{"expand": {"renderedBody"}},
			body:     map[string]any{"body": "No visibility restriction."},
			response: addWithoutVisibilityResponse,
			wantData: map[string]any{
				"id":   "10012",
				"body": "No visibility restriction.",
			},
			call: func(s *Service) result.Envelope {
				return s.AddIssueComment(context.Background(), AddIssueCommentInput{
					IssueIDOrKey: "PROJ-1",
					Body:         "No visibility restriction.",
					Expand:       []string{"renderedBody"},
				})
			},
		},
		{
			name:     "get comment",
			tool:     "jira_get_issue_comment",
			status:   http.StatusOK,
			method:   http.MethodGet,
			path:     "/rest/api/2/issue/PROJ-1/comment/10011",
			query:    map[string][]string{"expand": {"renderedBody,properties"}},
			response: getResponse,
			wantData: getData,
			call: func(s *Service) result.Envelope {
				return s.GetIssueComment(context.Background(), GetIssueCommentInput{
					IssueIDOrKey: "PROJ-1",
					CommentID:    "10011",
					Expand:       []string{"renderedBody", "properties"},
				})
			},
		},
		{
			name:     "update comment without visibility",
			tool:     "jira_update_issue_comment",
			status:   http.StatusOK,
			method:   http.MethodPut,
			path:     "/rest/api/2/issue/PROJ-1/comment/10011",
			query:    map[string][]string{"expand": {"renderedBody,properties"}},
			body:     map[string]any{"body": "Updated deployment result."},
			response: updateWithoutVisibilityResponse,
			wantData: map[string]any{
				"id":   "10011",
				"body": "Updated deployment result.",
			},
			call: func(s *Service) result.Envelope {
				return s.UpdateIssueComment(context.Background(), UpdateIssueCommentInput{
					IssueIDOrKey: "PROJ-1",
					CommentID:    "10011",
					Body:         "Updated deployment result.",
					Expand:       []string{"renderedBody", "properties"},
				})
			},
		},
		{
			name:     "update comment with visibility",
			tool:     "jira_update_issue_comment",
			status:   http.StatusOK,
			method:   http.MethodPut,
			path:     "/rest/api/2/issue/PROJ-1/comment/10011",
			query:    map[string][]string{"expand": {"renderedBody"}},
			response: updateVisibleResponse,
			wantData: map[string]any{
				"id":         "10011",
				"body":       "Updated for Developers.",
				"visibility": map[string]any{"type": "role", "value": "Developers"},
			},
			body: map[string]any{
				"body":       "Updated for Developers.",
				"visibility": map[string]any{"type": "role", "value": "Developers"},
			},
			call: func(s *Service) result.Envelope {
				return s.UpdateIssueComment(context.Background(), UpdateIssueCommentInput{
					IssueIDOrKey: "PROJ-1",
					CommentID:    "10011",
					Body:         "Updated for Developers.",
					Visibility:   visibility,
					Expand:       []string{"renderedBody"},
				})
			},
		},
		{
			name:     "delete comment",
			tool:     "jira_delete_issue_comment",
			status:   http.StatusNoContent,
			method:   http.MethodDelete,
			path:     "/rest/api/2/issue/PROJ-1/comment/10011",
			response: nil,
			wantData: map[string]any{"mutationApplied": true},
			call: func(s *Service) result.Envelope {
				return s.DeleteIssueComment(context.Background(), DeleteIssueCommentInput{
					IssueIDOrKey: "PROJ-1",
					CommentID:    "10011",
				})
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var seen *http.Request
			svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen = snapshotT06Request(t, r)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				if tc.status != http.StatusNoContent {
					if err := json.NewEncoder(w).Encode(tc.response); err != nil {
						t.Errorf("encode response: %v", err)
					}
				}
			}))

			out := tc.call(svc)
			if !out.Success {
				t.Fatalf("out=%+v", out)
			}
			if out.Tool != tc.tool {
				t.Fatalf("tool=%q, want canonical %q", out.Tool, tc.tool)
			}
			if !reflect.DeepEqual(out.Data, tc.wantData) {
				t.Fatalf("data=%#v, want %#v", out.Data, tc.wantData)
			}
			if seen == nil {
				t.Fatal("service made no request")
			}
			assertT06Request(t, seen, tc.method, tc.path, tc.query, tc.body)
		})
	}
}

func TestCommentMethodsRejectUnsafePathSegmentsBeforeNetwork(t *testing.T) {
	cases := []struct {
		name string
		call func(*Service) result.Envelope
	}{
		{
			name: "list issue segment",
			call: func(s *Service) result.Envelope {
				return s.ListIssueComments(context.Background(), ListIssueCommentsInput{IssueIDOrKey: "PROJ/1"})
			},
		},
		{
			name: "add issue segment",
			call: func(s *Service) result.Envelope {
				return s.AddIssueComment(context.Background(), AddIssueCommentInput{IssueIDOrKey: "PROJ/1", Body: "comment"})
			},
		},
		{
			name: "get issue segment",
			call: func(s *Service) result.Envelope {
				return s.GetIssueComment(context.Background(), GetIssueCommentInput{IssueIDOrKey: "PROJ/1", CommentID: "10011"})
			},
		},
		{
			name: "get comment segment",
			call: func(s *Service) result.Envelope {
				return s.GetIssueComment(context.Background(), GetIssueCommentInput{IssueIDOrKey: "PROJ-1", CommentID: "100/11"})
			},
		},
		{
			name: "update issue segment",
			call: func(s *Service) result.Envelope {
				return s.UpdateIssueComment(context.Background(), UpdateIssueCommentInput{IssueIDOrKey: "PROJ/1", CommentID: "10011", Body: "comment"})
			},
		},
		{
			name: "update comment segment",
			call: func(s *Service) result.Envelope {
				return s.UpdateIssueComment(context.Background(), UpdateIssueCommentInput{IssueIDOrKey: "PROJ-1", CommentID: "100/11", Body: "comment"})
			},
		},
		{
			name: "delete issue segment",
			call: func(s *Service) result.Envelope {
				return s.DeleteIssueComment(context.Background(), DeleteIssueCommentInput{IssueIDOrKey: "PROJ/1", CommentID: "10011"})
			},
		},
		{
			name: "delete comment segment",
			call: func(s *Service) result.Envelope {
				return s.DeleteIssueComment(context.Background(), DeleteIssueCommentInput{IssueIDOrKey: "PROJ-1", CommentID: "100/11"})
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

func TestCommentResponseIsRedacted(t *testing.T) {
	const secret = "t07-response-secret"
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"10011","body":"safe","token":%q,"authorization":%q}`, secret, "Bearer "+secret)
	}))

	out := svc.GetIssueComment(context.Background(), GetIssueCommentInput{IssueIDOrKey: "PROJ-1", CommentID: "10011"})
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
