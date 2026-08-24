package issue

import (
	"context"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/observability"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SearchIssuesInput runs Jira's POST search contract; changelog search is expand=["changelog"].
type SearchIssuesInput struct {
	JQL           string   `json:"jql" jsonschema:"JQL query string"`
	StartAt       *int     `json:"startAt,omitempty" jsonschema:"Pagination offset; omitted means Jira's default"`
	MaxResults    *int     `json:"maxResults,omitempty" jsonschema:"Maximum results; omitted means Jira's default"`
	Fields        []string `json:"fields,omitempty" jsonschema:"Optional Jira fields to include per issue"`
	Expand        []string `json:"expand,omitempty" jsonschema:"Optional Jira expand values"`
	ValidateQuery *bool    `json:"validateQuery,omitempty" jsonschema:"Whether Jira should validate the JQL"`
}

// SearchIssues runs JQL through POST /search so long queries do not depend on URL length.
func SearchIssues(ctx context.Context, svc *common.Service, input SearchIssuesInput) result.Envelope {
	jql := strings.TrimSpace(input.JQL)
	if jql == "" {
		return common.ValidationError("jira_search_issues", "jql is required")
	}
	body := map[string]any{"jql": jql}
	if input.StartAt != nil {
		body["startAt"] = *input.StartAt
	}
	if input.MaxResults != nil {
		body["maxResults"] = *input.MaxResults
	}
	if len(input.Fields) > 0 {
		body["fields"] = input.Fields
	}
	if len(input.Expand) > 0 {
		body["expand"] = input.Expand
	}
	if input.ValidateQuery != nil {
		body["validateQuery"] = *input.ValidateQuery
	}
	var searchResult map[string]any
	if err := svc.Client().PostJSON(ctx, "/search", body, &searchResult); err != nil {
		return common.ClientError("jira_search_issues", "", err)
	}
	return result.OK("jira", "jira_search_issues", observability.Redact(searchResult))
}

// RegisterSearch binds the search handler in the central Jira 10.7 roster.
func RegisterSearch(svc *common.Service, server *mcp.Server, defs []*mcp.Tool) {
	common.AddTool(server, defs, "jira_search_issues", func(ctx context.Context, input SearchIssuesInput) result.Envelope {
		return SearchIssues(ctx, svc, input)
	})
}
