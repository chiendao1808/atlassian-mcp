package user

import (
	"context"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/observability"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// GetUserInput selects exactly one Jira user by username or key.
type GetUserInput struct {
	Username       string `json:"username,omitempty" jsonschema:"Jira username selector"`
	Key            string `json:"key,omitempty" jsonschema:"Jira user key selector"`
	IncludeDeleted *bool  `json:"includeDeleted,omitempty" jsonschema:"Whether Jira should include deleted users when supported"`
}

// SearchUsersInput carries Jira's optional user-search filters and paging controls.
type SearchUsersInput struct {
	Username        string `json:"username,omitempty" jsonschema:"Username search term"`
	StartAt         *int   `json:"startAt,omitempty" jsonschema:"Pagination offset; omitted means Jira's default"`
	MaxResults      *int   `json:"maxResults,omitempty" jsonschema:"Maximum results; omitted means Jira's default"`
	IncludeActive   *bool  `json:"includeActive,omitempty" jsonschema:"Whether active users should be included"`
	IncludeInactive *bool  `json:"includeInactive,omitempty" jsonschema:"Whether inactive users should be included"`
}

// PickUsersInput carries Jira user-picker search text plus optional presentation controls.
type PickUsersInput struct {
	Query      string   `json:"query,omitempty" jsonschema:"Picker search text"`
	MaxResults *int     `json:"maxResults,omitempty" jsonschema:"Maximum results; omitted means Jira's default"`
	Exclude    []string `json:"exclude,omitempty" jsonschema:"Usernames to exclude from picker results"`
	ShowAvatar *bool    `json:"showAvatar,omitempty" jsonschema:"Whether Jira should include avatar URLs"`
}

// FindAssignableUsersInput carries Jira's assignable-user filters for an issue or project context.
type FindAssignableUsersInput struct {
	Username           string `json:"username,omitempty" jsonschema:"Username filter"`
	IssueKey           string `json:"issueKey,omitempty" jsonschema:"Issue key context"`
	Project            string `json:"project,omitempty" jsonschema:"Project key or ID context"`
	ActionDescriptorID *int   `json:"actionDescriptorId,omitempty" jsonschema:"Workflow action descriptor ID"`
	MaxResults         *int   `json:"maxResults,omitempty" jsonschema:"Maximum results; omitted means Jira's default"`
}

// GetCurrentUser returns Jira's native representation of the access-token-authenticated user.
func GetCurrentUser(ctx context.Context, svc *common.Service, _ struct{}) result.Envelope {
	var user map[string]any
	if err := svc.Client().GetJSON(ctx, "/myself", nil, &user); err != nil {
		return common.ClientError("jira_get_current_user", "", err)
	}
	return result.OK("jira", "jira_get_current_user", observability.Redact(user))
}

// GetUser returns one Jira user after enforcing Jira's deterministic username/key selector rule.
func GetUser(ctx context.Context, svc *common.Service, input GetUserInput) result.Envelope {
	username := strings.TrimSpace(input.Username)
	key := strings.TrimSpace(input.Key)
	if (username == "") == (key == "") {
		return common.ValidationError("jira_get_user", "exactly one of username or key is required")
	}

	var q common.Query
	q = q.Add("username", username).Add("key", key).Bool("includeDeleted", input.IncludeDeleted)
	var user map[string]any
	if err := svc.Client().GetJSON(ctx, "/user", map[string][]string(q), &user); err != nil {
		return common.ClientError("jira_get_user", "", err)
	}
	return result.OK("jira", "jira_get_user", observability.Redact(user))
}

// SearchUsers returns Jira's native user-search array while omitting unset optional query fields.
func SearchUsers(ctx context.Context, svc *common.Service, input SearchUsersInput) result.Envelope {
	var q common.Query
	q = q.Add("username", input.Username).
		Int("startAt", input.StartAt).
		Int("maxResults", input.MaxResults).
		Bool("includeActive", input.IncludeActive).
		Bool("includeInactive", input.IncludeInactive)
	var users []any
	if err := svc.Client().GetJSON(ctx, "/user/search", map[string][]string(q), &users); err != nil {
		return common.ClientError("jira_search_users", "", err)
	}
	return result.OK("jira", "jira_search_users", observability.Redact(users))
}

// PickUsers returns Jira's native user-picker response for one nonblank search query.
func PickUsers(ctx context.Context, svc *common.Service, input PickUsersInput) result.Envelope {
	pickerQuery := strings.TrimSpace(input.Query)
	if pickerQuery == "" {
		return common.ValidationError("jira_pick_users", "query is required")
	}

	var q common.Query
	q = q.Add("query", pickerQuery).
		Int("maxResults", input.MaxResults).
		CSV("exclude", input.Exclude).
		Bool("showAvatar", input.ShowAvatar)
	var users map[string]any
	if err := svc.Client().GetJSON(ctx, "/user/picker", map[string][]string(q), &users); err != nil {
		return common.ClientError("jira_pick_users", "", err)
	}
	return result.OK("jira", "jira_pick_users", observability.Redact(users))
}

// FindAssignableUsers returns Jira's native assignable-user array for exactly one issue or project context.
func FindAssignableUsers(ctx context.Context, svc *common.Service, input FindAssignableUsersInput) result.Envelope {
	issueKey := strings.TrimSpace(input.IssueKey)
	project := strings.TrimSpace(input.Project)
	if (issueKey == "") == (project == "") {
		return common.ValidationError("jira_find_assignable_users", "exactly one of issueKey or project is required")
	}

	var q common.Query
	q = q.Add("username", input.Username).
		Add("issueKey", issueKey).
		Add("project", project).
		Int("actionDescriptorId", input.ActionDescriptorID).
		Int("maxResults", input.MaxResults)
	var users []any
	if err := svc.Client().GetJSON(ctx, "/user/assignable/search", map[string][]string(q), &users); err != nil {
		return common.ClientError("jira_find_assignable_users", "", err)
	}
	return result.OK("jira", "jira_find_assignable_users", observability.Redact(users))
}

// Register binds user handlers in the central Jira 10.7 roster.
func Register(svc *common.Service, server *mcp.Server, defs []*mcp.Tool) {
	common.AddTool(server, defs, "jira_get_current_user", func(ctx context.Context, input struct{}) result.Envelope {
		return GetCurrentUser(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_get_user", func(ctx context.Context, input GetUserInput) result.Envelope {
		return GetUser(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_search_users", func(ctx context.Context, input SearchUsersInput) result.Envelope {
		return SearchUsers(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_pick_users", func(ctx context.Context, input PickUsersInput) result.Envelope {
		return PickUsers(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_find_assignable_users", func(ctx context.Context, input FindAssignableUsersInput) result.Envelope {
		return FindAssignableUsers(ctx, svc, input)
	})
}
