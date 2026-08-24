package workflow

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/client"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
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

func (s *Service) GetWorkflows(ctx context.Context, input GetWorkflowsInput) result.Envelope {
	return GetWorkflows(ctx, s.Service, input)
}

func TestGetWorkflowsUsesExactEndpointFilterEncodingBearerAndNativeRedaction(t *testing.T) {
	const responseSecret = "t14-workflow-response-secret"
	const workflowName = "Software / Simplified? Workflow [prod]"

	var gotMethod, gotPath, gotRawQuery, gotAuth string
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotRawQuery = r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"name":"Software Simplified Workflow","description":"Generated workflow","steps":4,"token":"` + responseSecret + `"}]`))
	}))

	out := svc.GetWorkflows(context.Background(), GetWorkflowsInput{WorkflowName: workflowName})
	if !out.Success || out.Tool != "jira_get_workflows" {
		t.Fatalf("out=%+v", out)
	}
	if gotMethod != http.MethodGet || gotPath != "/rest/api/2/workflow" {
		t.Fatalf("method=%q path=%q, want GET /rest/api/2/workflow", gotMethod, gotPath)
	}
	if gotRawQuery != "workflowName=Software+%2F+Simplified%3F+Workflow+%5Bprod%5D" {
		t.Fatalf("raw query=%q, want exact URL encoding", gotRawQuery)
	}
	if gotAuth != "Bearer "+t06BearerToken {
		t.Fatalf("Authorization=%q, want Bearer fixture", gotAuth)
	}

	data, ok := out.Data.([]any)
	if !ok || len(data) != 1 {
		t.Fatalf("data=%T %#v, want native workflow array", out.Data, out.Data)
	}
	item, ok := data[0].(map[string]any)
	if !ok || item["name"] != "Software Simplified Workflow" || item["steps"] != float64(4) {
		t.Fatalf("data[0]=%#v, want native workflow object", data[0])
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal workflow result: %v", err)
	}
	if strings.Contains(string(raw), responseSecret) || !strings.Contains(string(raw), "[REDACTED]") {
		t.Fatalf("workflow result redaction=%s", raw)
	}
}

func TestGetWorkflowsOmitsAbsentWorkflowName(t *testing.T) {
	var gotMethod, gotPath, gotRawQuery, gotAuth string
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotRawQuery = r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`[{"name":"Default Workflow","isDefault":true}]`))
	}))

	out := svc.GetWorkflows(context.Background(), GetWorkflowsInput{})
	if !out.Success || out.Tool != "jira_get_workflows" {
		t.Fatalf("out=%+v", out)
	}
	if gotMethod != http.MethodGet || gotPath != "/rest/api/2/workflow" || gotRawQuery != "" {
		t.Fatalf("request=%s %s?%s, want GET /rest/api/2/workflow with no query", gotMethod, gotPath, gotRawQuery)
	}
	if gotAuth != "Bearer "+t06BearerToken {
		t.Fatalf("Authorization=%q, want Bearer fixture", gotAuth)
	}
}

func TestRegisterWorkflowToolsBindsOnlyReadOnlyWorkflowTool(t *testing.T) {
	open := true
	defs := []*mcp.Tool{
		{
			Name: "jira_get_workflows",
			Annotations: &mcp.ToolAnnotations{
				OpenWorldHint: &open,
				ReadOnlyHint:  true,
			},
		},
		{Name: "jira_list_issue_transitions"},
		{Name: "jira_get_project_statuses"},
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "test-jira-workflow-server", Version: "v0"}, nil)
	svc := newT06Service(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	Register(svc.Service, server, defs)

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-jira-workflow-client", Version: "v0"}, nil)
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
	if len(list.Tools) != 1 || list.Tools[0].Name != "jira_get_workflows" {
		t.Fatalf("registered tools=%v, want only jira_get_workflows", list.Tools)
	}
	annotations := list.Tools[0].Annotations
	if annotations == nil || annotations.OpenWorldHint == nil || !*annotations.OpenWorldHint || !annotations.ReadOnlyHint {
		t.Fatalf("workflow annotations=%+v, want open-world read-only", annotations)
	}
	schemaBytes, err := json.Marshal(list.Tools[0].InputSchema)
	if err != nil {
		t.Fatalf("marshal workflow input schema: %v", err)
	}
	var schema map[string]any
	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		t.Fatalf("unmarshal workflow input schema: %v", err)
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("workflow schema properties=%#v", schema["properties"])
	}
	if _, ok := properties["workflowName"]; !ok {
		t.Fatalf("workflow schema missing optional workflowName: %#v", properties)
	}
	if required, ok := schema["required"].([]any); ok && len(required) != 0 {
		t.Fatalf("workflow schema required=%v, want no required fields", required)
	}
}
