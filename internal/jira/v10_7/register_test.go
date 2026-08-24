package v10_7

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var partialV10Roster = []string{
	"jira_authenticate",
	"jira_get_issue",
	"jira_create_issue",
	"jira_bulk_create_issues",
	"jira_update_issue_fields",
	"jira_delete_issue",
	"jira_assign_issue",
	"jira_archive_issue",
	"jira_restore_issue",
	"jira_get_issue_editmeta",
	"jira_get_create_issue_types",
	"jira_get_create_fields",
	"jira_list_issue_transitions",
	"jira_transition_issue",
	"jira_search_issues",
	"jira_list_issue_comments",
	"jira_add_issue_comment",
	"jira_get_issue_comment",
	"jira_update_issue_comment",
	"jira_delete_issue_comment",
	"jira_get_attachment_capabilities",
	"jira_add_issue_attachment",
	"jira_get_attachment",
	"jira_delete_issue_attachment",
	"jira_get_fields",
	"jira_create_custom_field",
	"jira_get_issue_types",
	"jira_get_priorities",
	"jira_get_statuses",
	"jira_get_resolutions",
	"jira_get_current_user",
	"jira_get_user",
	"jira_search_users",
	"jira_pick_users",
	"jira_find_assignable_users",
	"jira_get_workflows",
}

var deferredV10Roster = []string{
	"jira_list_issue_worklogs",
	"jira_add_issue_worklog",
	"jira_get_issue_worklog",
	"jira_update_issue_worklog",
	"jira_delete_issue_worklog",
	"jira_get_issue_watchers",
	"jira_add_issue_watcher",
	"jira_remove_issue_watcher",
	"jira_get_issue_votes",
	"jira_vote_issue",
	"jira_unvote_issue",
	"jira_list_projects",
	"jira_get_project",
	"jira_list_project_components",
	"jira_list_project_versions",
	"jira_get_project_statuses",
	"jira_get_project_roles",
	"jira_get_project_role",
	"jira_add_project_role_actors",
	"jira_remove_project_role_actor",
	"jira_create_project",
	"jira_update_project",
	"jira_delete_project",
}

var legacyOnlyV10Roster = []string{
	"jira_create_issue_link",
	"jira_create_component",
	"jira_get_component",
	"jira_update_component",
	"jira_delete_component",
	"jira_get_component_issue_count",
}

var userMutationV10Roster = []string{"jira_create_user", "jira_delete_user"}

type v10AnnotationExpectation struct {
	readOnly    bool
	destructive *bool
}

func v10BoolPtr(value bool) *bool { return &value }

var partialV10Annotations = map[string]v10AnnotationExpectation{
	"jira_authenticate":                {readOnly: true},
	"jira_get_issue":                   {readOnly: true},
	"jira_create_issue":                {destructive: v10BoolPtr(false)},
	"jira_bulk_create_issues":          {destructive: v10BoolPtr(false)},
	"jira_update_issue_fields":         {destructive: v10BoolPtr(true)},
	"jira_delete_issue":                {destructive: v10BoolPtr(true)},
	"jira_assign_issue":                {destructive: v10BoolPtr(true)},
	"jira_archive_issue":               {destructive: v10BoolPtr(true)},
	"jira_restore_issue":               {destructive: v10BoolPtr(true)},
	"jira_get_issue_editmeta":          {readOnly: true},
	"jira_get_create_issue_types":      {readOnly: true},
	"jira_get_create_fields":           {readOnly: true},
	"jira_list_issue_transitions":      {readOnly: true},
	"jira_transition_issue":            {destructive: v10BoolPtr(true)},
	"jira_search_issues":               {readOnly: true},
	"jira_list_issue_comments":         {readOnly: true},
	"jira_add_issue_comment":           {destructive: v10BoolPtr(false)},
	"jira_get_issue_comment":           {readOnly: true},
	"jira_update_issue_comment":        {destructive: v10BoolPtr(true)},
	"jira_delete_issue_comment":        {destructive: v10BoolPtr(true)},
	"jira_get_attachment_capabilities": {readOnly: true},
	"jira_add_issue_attachment":        {destructive: v10BoolPtr(false)},
	"jira_get_attachment":              {readOnly: true},
	"jira_delete_issue_attachment":     {destructive: v10BoolPtr(true)},
	"jira_get_fields":                  {readOnly: true},
	"jira_create_custom_field":         {destructive: v10BoolPtr(true)},
	"jira_get_issue_types":             {readOnly: true},
	"jira_get_priorities":              {readOnly: true},
	"jira_get_statuses":                {readOnly: true},
	"jira_get_resolutions":             {readOnly: true},
	"jira_get_current_user":            {readOnly: true},
	"jira_get_user":                    {readOnly: true},
	"jira_search_users":                {readOnly: true},
	"jira_pick_users":                  {readOnly: true},
	"jira_find_assignable_users":       {readOnly: true},
	"jira_get_workflows":               {readOnly: true},
}

func listV10ToolsAtSDKBoundary(t *testing.T) []*mcp.Tool {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "test-jira-v10-registration-server", Version: "v0"}, nil)
	NewService(nil).Register(server)

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-jira-v10-registration-client", Version: "v0"}, nil)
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
	return list.Tools
}

func v10SchemaMap(t *testing.T, schema any) map[string]any {
	t.Helper()
	data, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal schema %q: %v", data, err)
	}
	return out
}

func TestRegisterExposesExactPartialRosterAtMCPBoundary(t *testing.T) {
	tools := listV10ToolsAtSDKBoundary(t)
	if len(tools) != len(partialV10Roster) {
		t.Fatalf("registered tools=%d, want exact partial roster count %d", len(tools), len(partialV10Roster))
	}

	wantNames := append([]string(nil), partialV10Roster...)
	sort.Strings(wantNames)
	gotNames := make([]string, 0, len(tools))
	registered := make(map[string]*mcp.Tool, len(tools))
	wantSchema := v10SchemaMap(t, result.MustOutputSchema())
	for _, tool := range tools {
		if tool == nil {
			t.Fatal("SDK returned nil tool")
		}
		if _, duplicate := registered[tool.Name]; duplicate {
			t.Fatalf("duplicate registered tool %q", tool.Name)
		}
		registered[tool.Name] = tool
		gotNames = append(gotNames, tool.Name)
		if tool.OutputSchema == nil {
			t.Fatalf("%s missing output schema", tool.Name)
		}
		if gotSchema := v10SchemaMap(t, tool.OutputSchema); !reflect.DeepEqual(gotSchema, wantSchema) {
			t.Fatalf("%s output schema=%#v, want canonical result.Envelope schema=%#v", tool.Name, gotSchema, wantSchema)
		}
	}
	sort.Strings(gotNames)
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("registered tool names=%v, want exact partial roster=%v", gotNames, wantNames)
	}

	for _, name := range append(append(append([]string(nil), deferredV10Roster...), legacyOnlyV10Roster...), userMutationV10Roster...) {
		if _, present := registered[name]; present {
			t.Fatalf("out-of-scope tool %q is registered", name)
		}
	}

	auth := registered["jira_authenticate"]
	if auth == nil {
		t.Fatal("jira_authenticate is not registered")
	}
	authSchema := v10SchemaMap(t, auth.InputSchema)
	if properties, ok := authSchema["properties"].(map[string]any); ok && len(properties) != 0 {
		t.Fatalf("jira_authenticate input properties=%v, want none", properties)
	}
	if required, ok := authSchema["required"].([]any); ok && len(required) != 0 {
		t.Fatalf("jira_authenticate required fields=%v, want none", required)
	}
}

func TestRegisterExposesPartialRosterAnnotationsAtMCPBoundary(t *testing.T) {
	tools := listV10ToolsAtSDKBoundary(t)
	if len(tools) != len(partialV10Roster) {
		t.Fatalf("registered tools=%d, want exact partial roster count %d", len(tools), len(partialV10Roster))
	}
	if len(partialV10Annotations) != len(partialV10Roster) {
		t.Fatalf("annotation expectations=%d, want %d", len(partialV10Annotations), len(partialV10Roster))
	}

	for _, tool := range tools {
		want, ok := partialV10Annotations[tool.Name]
		if !ok {
			continue
		}
		got := tool.Annotations
		if got == nil || got.OpenWorldHint == nil || !*got.OpenWorldHint {
			t.Fatalf("%s missing open-world annotation", tool.Name)
		}
		if got.ReadOnlyHint != want.readOnly {
			t.Fatalf("%s ReadOnlyHint=%t, want %t", tool.Name, got.ReadOnlyHint, want.readOnly)
		}
		if !want.readOnly && got.IdempotentHint {
			t.Fatalf("%s IdempotentHint=%t, want false for non-read-only tool", tool.Name, got.IdempotentHint)
		}
		if (got.DestructiveHint == nil) != (want.destructive == nil) ||
			got.DestructiveHint != nil && *got.DestructiveHint != *want.destructive {
			t.Fatalf("%s DestructiveHint=%v, want %v", tool.Name, got.DestructiveHint, want.destructive)
		}
	}
}
