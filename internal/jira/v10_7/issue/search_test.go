package issue

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestSearchIssuesUsesPOSTBodyContract(t *testing.T) {
	startAt, maxResults := 0, 50
	validateQuery := true
	var seenMethod, seenPath, seenQuery string
	var seenBody any
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		seenBody = decodeT06Body(t, r)
		writeT06Response(w, http.StatusOK)
	}))

	out := svc.SearchIssues(context.Background(), SearchIssuesInput{
		JQL:           "project = PROJ AND updated >= -7d ORDER BY updated DESC",
		StartAt:       &startAt,
		MaxResults:    &maxResults,
		Fields:        []string{"summary", "status", "assignee"},
		Expand:        []string{"changelog"},
		ValidateQuery: &validateQuery,
	})
	if !out.Success {
		t.Fatalf("out=%+v", out)
	}
	if out.Tool != "jira_search_issues" {
		t.Fatalf("tool=%q, want canonical jira_search_issues", out.Tool)
	}
	if seenMethod != http.MethodPost || seenPath != "/rest/api/2/search" || seenQuery != "" {
		t.Fatalf("method=%q path=%q query=%q", seenMethod, seenPath, seenQuery)
	}
	wantBody := map[string]any{
		"jql":           "project = PROJ AND updated >= -7d ORDER BY updated DESC",
		"startAt":       float64(0),
		"maxResults":    float64(50),
		"fields":        []any{"summary", "status", "assignee"},
		"expand":        []any{"changelog"},
		"validateQuery": true,
	}
	if !reflect.DeepEqual(seenBody, wantBody) {
		t.Fatalf("body=%#v, want %#v", seenBody, wantBody)
	}
}

func TestSearchIssuesRejectsBlankJQLBeforeNetwork(t *testing.T) {
	calls := 0
	svc := newT06Service(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))

	out := svc.SearchIssues(context.Background(), SearchIssuesInput{})
	if out.Success || out.Error == nil || out.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("out=%+v", out)
	}
	if calls != 0 {
		t.Fatalf("blank JQL sent %d requests", calls)
	}
}

func TestSearchIssuesUsesBearerAuthorization(t *testing.T) {
	var seenAuth string
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		writeT06Response(w, http.StatusOK)
	}))

	out := svc.SearchIssues(context.Background(), SearchIssuesInput{JQL: "project = PROJ"})
	if !out.Success {
		t.Fatalf("out=%+v", out)
	}
	if seenAuth != "Bearer "+t06BearerToken {
		t.Fatalf("Authorization=%q, want Bearer fixture", seenAuth)
	}
}

func TestSearchIssuesErrorDoesNotLeakBearer(t *testing.T) {
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errorMessages":["invalid t06-fixture-token"]}`))
	}))

	out := svc.SearchIssues(context.Background(), SearchIssuesInput{JQL: "project = PROJ"})
	if out.Success || out.Error == nil || out.Error.Code != "UPSTREAM_AUTHENTICATION_FAILED" {
		t.Fatalf("out=%+v", out)
	}
	if strings.Contains(fmt.Sprint(out.Error), t06BearerToken) {
		t.Fatalf("error leaked bearer token: %+v", out.Error)
	}
}
