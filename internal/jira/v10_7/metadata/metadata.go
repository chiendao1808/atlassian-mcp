package metadata

import (
	"context"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/observability"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CreateCustomFieldInput carries only the caller-supplied fields Jira accepts for custom-field creation.
type CreateCustomFieldInput struct {
	Name         string   `json:"name" jsonschema:"Custom field name"`
	Description  string   `json:"description,omitempty" jsonschema:"Optional custom field description"`
	Type         string   `json:"type" jsonschema:"Jira custom field type key"`
	SearcherKey  string   `json:"searcherKey,omitempty" jsonschema:"Optional Jira searcher key"`
	ProjectIDs   []int    `json:"projectIds,omitempty" jsonschema:"Optional project IDs that should use the field"`
	IssueTypeIDs []string `json:"issueTypeIds,omitempty" jsonschema:"Optional issue type IDs that should use the field"`
}

// GetFields returns Jira's native field metadata.
func GetFields(ctx context.Context, svc *common.Service, _ struct{}) result.Envelope {
	return getMetadata(ctx, svc, "jira_get_fields", "/field")
}

// CreateCustomField creates one Jira custom field without synthesizing server-managed IDs.
func CreateCustomField(ctx context.Context, svc *common.Service, input CreateCustomFieldInput) result.Envelope {
	body, invalid := customFieldBody(input)
	if invalid != nil {
		return *invalid
	}
	var field map[string]any
	if err := svc.Client().PostJSON(ctx, "/field", body, &field); err != nil {
		return common.ClientError("jira_create_custom_field", "", err)
	}
	if field == nil {
		return common.MutationOK("jira_create_custom_field")
	}
	return result.OK("jira", "jira_create_custom_field", observability.Redact(field))
}

// GetIssueTypes returns Jira's native issue type metadata.
func GetIssueTypes(ctx context.Context, svc *common.Service, _ struct{}) result.Envelope {
	return getMetadata(ctx, svc, "jira_get_issue_types", "/issuetype")
}

// GetPriorities returns Jira's native priority metadata.
func GetPriorities(ctx context.Context, svc *common.Service, _ struct{}) result.Envelope {
	return getMetadata(ctx, svc, "jira_get_priorities", "/priority")
}

// GetStatuses returns Jira's native workflow status metadata.
func GetStatuses(ctx context.Context, svc *common.Service, _ struct{}) result.Envelope {
	return getMetadata(ctx, svc, "jira_get_statuses", "/status")
}

// GetResolutions returns Jira's native resolution metadata.
func GetResolutions(ctx context.Context, svc *common.Service, _ struct{}) result.Envelope {
	return getMetadata(ctx, svc, "jira_get_resolutions", "/resolution")
}

// getMetadata returns native array-shaped Jira metadata while keeping all response data redacted.
func getMetadata(ctx context.Context, svc *common.Service, tool, path string) result.Envelope {
	var items []any
	if err := svc.Client().GetJSON(ctx, path, nil, &items); err != nil {
		return common.ClientError(tool, "", err)
	}
	return result.OK("jira", tool, observability.Redact(items))
}

// customFieldBody validates the only required custom-field fields and omits unset optional fields.
func customFieldBody(input CreateCustomFieldInput) (map[string]any, *result.Envelope) {
	if strings.TrimSpace(input.Name) == "" {
		env := common.ValidationError("jira_create_custom_field", "name is required")
		return nil, &env
	}
	if strings.TrimSpace(input.Type) == "" {
		env := common.ValidationError("jira_create_custom_field", "type is required")
		return nil, &env
	}

	body := map[string]any{
		"name": input.Name,
		"type": input.Type,
	}
	if strings.TrimSpace(input.Description) != "" {
		body["description"] = input.Description
	}
	if strings.TrimSpace(input.SearcherKey) != "" {
		body["searcherKey"] = input.SearcherKey
	}
	if len(input.ProjectIDs) > 0 {
		body["projectIds"] = input.ProjectIDs
	}
	if len(input.IssueTypeIDs) > 0 {
		body["issueTypeIds"] = input.IssueTypeIDs
	}
	return body, nil
}

// Register binds metadata handlers in the central Jira 10.7 roster.
func Register(svc *common.Service, server *mcp.Server, defs []*mcp.Tool) {
	common.AddTool(server, defs, "jira_get_fields", func(ctx context.Context, input struct{}) result.Envelope {
		return GetFields(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_create_custom_field", func(ctx context.Context, input CreateCustomFieldInput) result.Envelope {
		return CreateCustomField(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_get_issue_types", func(ctx context.Context, input struct{}) result.Envelope {
		return GetIssueTypes(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_get_priorities", func(ctx context.Context, input struct{}) result.Envelope {
		return GetPriorities(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_get_statuses", func(ctx context.Context, input struct{}) result.Envelope {
		return GetStatuses(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_get_resolutions", func(ctx context.Context, input struct{}) result.Envelope {
		return GetResolutions(ctx, svc, input)
	})
}
