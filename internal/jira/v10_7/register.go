package v10_7

import (
	"context"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/attachment"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/issue"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/metadata"
	jirauser "github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/user"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/workflow"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Definitions returns the exact Jira 10.7 partial-rollout roster. The full
// 10.7 reference contract remains larger; deferred domains stay absent until
// their handlers and SDK-boundary tests are accepted.
func Definitions() []*mcp.Tool {
	open := true
	additive := false
	destructive := true
	tools := []struct {
		name        string
		description string
		readOnly    bool
		destructive *bool
	}{
		{"jira_authenticate", "Revalidate the configured Jira 10.7 access token with GET /myself.", true, nil},

		{"jira_get_issue", "Read one Jira issue by ID or key.", true, nil},
		{"jira_create_issue", "Create one Jira issue.", false, &additive},
		{"jira_bulk_create_issues", "Create multiple Jira issues in one accepted bulk request.", false, &additive},
		{"jira_update_issue_fields", "Update one Jira issue's native fields or update operations.", false, &destructive},
		{"jira_delete_issue", "Delete one Jira issue.", false, &destructive},
		{"jira_assign_issue", "Assign or unassign one Jira issue.", false, &destructive},
		{"jira_archive_issue", "Archive one Jira issue.", false, &destructive},
		{"jira_restore_issue", "Restore one archived Jira issue.", false, &destructive},
		{"jira_get_issue_editmeta", "Read edit metadata for one Jira issue.", true, nil},
		{"jira_get_create_issue_types", "Read issue types available for creating issues in one project.", true, nil},
		{"jira_get_create_fields", "Read create-field metadata for one project issue type.", true, nil},
		{"jira_list_issue_transitions", "List available workflow transitions for one Jira issue.", true, nil},
		{"jira_transition_issue", "Perform one Jira issue workflow transition.", false, &destructive},

		{"jira_search_issues", "Search Jira issues with POST /search.", true, nil},

		{"jira_list_issue_comments", "List comments for one Jira issue.", true, nil},
		{"jira_add_issue_comment", "Add one comment to a Jira issue.", false, &additive},
		{"jira_get_issue_comment", "Read one Jira issue comment.", true, nil},
		{"jira_update_issue_comment", "Update one Jira issue comment.", false, &destructive},
		{"jira_delete_issue_comment", "Delete one Jira issue comment.", false, &destructive},

		{"jira_get_attachment_capabilities", "Read Jira attachment enabled and upload-limit metadata.", true, nil},
		{"jira_add_issue_attachment", "Upload one base64 JSON-safe attachment to a Jira issue.", false, &additive},
		{"jira_get_attachment", "Read one Jira attachment metadata record.", true, nil},
		{"jira_delete_issue_attachment", "Delete one Jira attachment.", false, &destructive},

		{"jira_get_fields", "Read Jira field metadata.", true, nil},
		{"jira_create_custom_field", "Create one Jira custom field.", false, &destructive},
		{"jira_get_issue_types", "Read Jira issue type metadata.", true, nil},
		{"jira_get_priorities", "Read Jira priority metadata.", true, nil},
		{"jira_get_statuses", "Read Jira status metadata.", true, nil},
		{"jira_get_resolutions", "Read Jira resolution metadata.", true, nil},

		{"jira_get_current_user", "Read the access-token-authenticated Jira user.", true, nil},
		{"jira_get_user", "Read one Jira user by username or key.", true, nil},
		{"jira_search_users", "Search Jira users.", true, nil},
		{"jira_pick_users", "Read Jira user-picker matches.", true, nil},
		{"jira_find_assignable_users", "Find users assignable in one Jira issue or project context.", true, nil},

		{"jira_get_workflows", "Read Jira workflow metadata.", true, nil},
	}
	defs := make([]*mcp.Tool, 0, len(tools))
	for _, item := range tools {
		def := &mcp.Tool{
			Name:         item.name,
			Description:  item.description,
			OutputSchema: result.MustOutputSchema(),
			Annotations: &mcp.ToolAnnotations{
				OpenWorldHint: &open,
			},
		}
		if item.readOnly {
			def.Annotations.ReadOnlyHint = true
		}
		if item.destructive != nil {
			def.Annotations.DestructiveHint = item.destructive
		}
		defs = append(defs, def)
	}
	return defs
}

// Register binds Jira 10.7 handlers to MCP.
func (s *Service) Register(server *mcp.Server) {
	defs := Definitions()
	mcp.AddTool(
		server,
		defs[0],
		func(
			ctx context.Context,
			req *mcp.CallToolRequest,
			input AuthenticateInput,
		) (*mcp.CallToolResult, result.Envelope, error) {
			return nil, s.Authenticate(ctx, input), nil
		},
	)
	issue.Register(s.core, server, defs)
	issue.RegisterSearch(s.core, server, defs)
	issue.RegisterComments(s.core, server, defs)
	attachment.Register(s.core, server, defs)
	metadata.Register(s.core, server, defs)
	jirauser.Register(s.core, server, defs)
	workflow.Register(s.core, server, defs)
}
