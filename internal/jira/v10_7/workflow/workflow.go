package workflow

import (
	"context"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/observability"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// GetWorkflowsInput filters Jira workflows by native workflowName when supplied.
type GetWorkflowsInput struct {
	WorkflowName string `json:"workflowName,omitempty" jsonschema:"Optional Jira workflowName query filter"`
}

// GetWorkflows returns Jira's native workflow array from GET /workflow.
func GetWorkflows(ctx context.Context, svc *common.Service, input GetWorkflowsInput) result.Envelope {
	q := common.Query{}.Add("workflowName", input.WorkflowName)
	var workflows []any
	if err := svc.Client().GetJSON(ctx, "/workflow", map[string][]string(q), &workflows); err != nil {
		return common.ClientError("jira_get_workflows", "", err)
	}
	return result.OK("jira", "jira_get_workflows", observability.Redact(workflows))
}

// Register binds workflow handlers present in the supplied roster.
func Register(svc *common.Service, server *mcp.Server, defs []*mcp.Tool) {
	common.AddTool(server, defs, "jira_get_workflows", func(ctx context.Context, input GetWorkflowsInput) result.Envelope {
		return GetWorkflows(ctx, svc, input)
	})
}
