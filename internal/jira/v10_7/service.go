package v10_7

import (
	"context"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/client"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/attachment"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/issue"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/metadata"
	jirauser "github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/user"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/workflow"
	"github.com/chiendao1808/atlassian-mcp/internal/observability"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
)

// Service is the module-facing Jira Data Center 10.7 facade over functional domain packages.
type Service struct {
	core *common.Service
}

// NewService returns a Jira 10.7 service bound to a pre-authenticated client.
// The optional attachment limit preserves the original NewService(client) call
// shape while letting module wiring supply validated static configuration.
func NewService(client *client.AuthenticatedClient, attachmentMaxBytes ...int64) *Service {
	return &Service{core: common.NewService(client, attachmentMaxBytes...)}
}

// AuthenticateInput is intentionally empty because Jira 10.7 auth comes from JIRA_ACCESS_TOKEN.
type AuthenticateInput struct{}

// Authenticate revalidates the configured access token with GET /myself and returns sanitized user data.
func (s *Service) Authenticate(ctx context.Context, _ AuthenticateInput) result.Envelope {
	if s == nil || s.core == nil || s.core.Client() == nil {
		return result.Fail("jira", "jira_authenticate", "UPSTREAM_UNREACHABLE", "Jira request failed")
	}

	var myself map[string]any
	if err := s.core.Client().GetJSON(ctx, "/myself", nil, &myself); err != nil {
		return common.ClientError("jira_authenticate", "JIRA_AUTHENTICATION_FAILED", err)
	}
	return result.OK("jira", "jira_authenticate", map[string]any{"user": observability.Redact(myself)})
}

type GetIssueInput = issue.GetIssueInput
type CreateIssueInput = issue.CreateIssueInput
type BulkCreateIssuesInput = issue.BulkCreateIssuesInput
type UpdateIssueInput = issue.UpdateIssueInput
type DeleteIssueInput = issue.DeleteIssueInput
type AssignIssueInput = issue.AssignIssueInput
type ArchiveIssueInput = issue.ArchiveIssueInput
type RestoreIssueInput = issue.RestoreIssueInput
type GetIssueEditMetaInput = issue.GetIssueEditMetaInput
type GetCreateIssueTypesInput = issue.GetCreateIssueTypesInput
type GetCreateFieldsInput = issue.GetCreateFieldsInput
type ListIssueTransitionsInput = issue.ListIssueTransitionsInput
type TransitionIssueInput = issue.TransitionIssueInput
type SearchIssuesInput = issue.SearchIssuesInput
type Visibility = issue.Visibility
type ListIssueCommentsInput = issue.ListIssueCommentsInput
type AddIssueCommentInput = issue.AddIssueCommentInput
type GetIssueCommentInput = issue.GetIssueCommentInput
type UpdateIssueCommentInput = issue.UpdateIssueCommentInput
type DeleteIssueCommentInput = issue.DeleteIssueCommentInput
type AddIssueAttachmentInput = attachment.AddIssueAttachmentInput
type GetAttachmentInput = attachment.GetAttachmentInput
type DeleteIssueAttachmentInput = attachment.DeleteIssueAttachmentInput
type CreateCustomFieldInput = metadata.CreateCustomFieldInput
type GetUserInput = jirauser.GetUserInput
type SearchUsersInput = jirauser.SearchUsersInput
type PickUsersInput = jirauser.PickUsersInput
type FindAssignableUsersInput = jirauser.FindAssignableUsersInput
type GetWorkflowsInput = workflow.GetWorkflowsInput

func (s *Service) GetIssue(ctx context.Context, input GetIssueInput) result.Envelope {
	return issue.GetIssue(ctx, s.core, input)
}

func (s *Service) CreateIssue(ctx context.Context, input CreateIssueInput) result.Envelope {
	return issue.CreateIssue(ctx, s.core, input)
}

func (s *Service) BulkCreateIssues(ctx context.Context, input BulkCreateIssuesInput) result.Envelope {
	return issue.BulkCreateIssues(ctx, s.core, input)
}

func (s *Service) UpdateIssueFields(ctx context.Context, input UpdateIssueInput) result.Envelope {
	return issue.UpdateIssueFields(ctx, s.core, input)
}

func (s *Service) DeleteIssue(ctx context.Context, input DeleteIssueInput) result.Envelope {
	return issue.DeleteIssue(ctx, s.core, input)
}

func (s *Service) AssignIssue(ctx context.Context, input AssignIssueInput) result.Envelope {
	return issue.AssignIssue(ctx, s.core, input)
}

func (s *Service) ArchiveIssue(ctx context.Context, input ArchiveIssueInput) result.Envelope {
	return issue.ArchiveIssue(ctx, s.core, input)
}

func (s *Service) RestoreIssue(ctx context.Context, input RestoreIssueInput) result.Envelope {
	return issue.RestoreIssue(ctx, s.core, input)
}

func (s *Service) GetIssueEditMeta(ctx context.Context, input GetIssueEditMetaInput) result.Envelope {
	return issue.GetIssueEditMeta(ctx, s.core, input)
}

func (s *Service) GetCreateIssueTypes(ctx context.Context, input GetCreateIssueTypesInput) result.Envelope {
	return issue.GetCreateIssueTypes(ctx, s.core, input)
}

func (s *Service) GetCreateFields(ctx context.Context, input GetCreateFieldsInput) result.Envelope {
	return issue.GetCreateFields(ctx, s.core, input)
}

func (s *Service) ListIssueTransitions(ctx context.Context, input ListIssueTransitionsInput) result.Envelope {
	return issue.ListIssueTransitions(ctx, s.core, input)
}

func (s *Service) TransitionIssue(ctx context.Context, input TransitionIssueInput) result.Envelope {
	return issue.TransitionIssue(ctx, s.core, input)
}

func (s *Service) SearchIssues(ctx context.Context, input SearchIssuesInput) result.Envelope {
	return issue.SearchIssues(ctx, s.core, input)
}

func (s *Service) ListIssueComments(ctx context.Context, input ListIssueCommentsInput) result.Envelope {
	return issue.ListIssueComments(ctx, s.core, input)
}

func (s *Service) AddIssueComment(ctx context.Context, input AddIssueCommentInput) result.Envelope {
	return issue.AddIssueComment(ctx, s.core, input)
}

func (s *Service) GetIssueComment(ctx context.Context, input GetIssueCommentInput) result.Envelope {
	return issue.GetIssueComment(ctx, s.core, input)
}

func (s *Service) UpdateIssueComment(ctx context.Context, input UpdateIssueCommentInput) result.Envelope {
	return issue.UpdateIssueComment(ctx, s.core, input)
}

func (s *Service) DeleteIssueComment(ctx context.Context, input DeleteIssueCommentInput) result.Envelope {
	return issue.DeleteIssueComment(ctx, s.core, input)
}

func (s *Service) GetAttachmentCapabilities(ctx context.Context, input struct{}) result.Envelope {
	return attachment.GetAttachmentCapabilities(ctx, s.core, input)
}

func (s *Service) AddIssueAttachment(ctx context.Context, input AddIssueAttachmentInput) result.Envelope {
	return attachment.AddIssueAttachment(ctx, s.core, input)
}

func (s *Service) GetAttachment(ctx context.Context, input GetAttachmentInput) result.Envelope {
	return attachment.GetAttachment(ctx, s.core, input)
}

func (s *Service) DeleteIssueAttachment(ctx context.Context, input DeleteIssueAttachmentInput) result.Envelope {
	return attachment.DeleteIssueAttachment(ctx, s.core, input)
}

func (s *Service) GetFields(ctx context.Context, input struct{}) result.Envelope {
	return metadata.GetFields(ctx, s.core, input)
}

func (s *Service) CreateCustomField(ctx context.Context, input CreateCustomFieldInput) result.Envelope {
	return metadata.CreateCustomField(ctx, s.core, input)
}

func (s *Service) GetIssueTypes(ctx context.Context, input struct{}) result.Envelope {
	return metadata.GetIssueTypes(ctx, s.core, input)
}

func (s *Service) GetPriorities(ctx context.Context, input struct{}) result.Envelope {
	return metadata.GetPriorities(ctx, s.core, input)
}

func (s *Service) GetStatuses(ctx context.Context, input struct{}) result.Envelope {
	return metadata.GetStatuses(ctx, s.core, input)
}

func (s *Service) GetResolutions(ctx context.Context, input struct{}) result.Envelope {
	return metadata.GetResolutions(ctx, s.core, input)
}

func (s *Service) GetCurrentUser(ctx context.Context, input struct{}) result.Envelope {
	return jirauser.GetCurrentUser(ctx, s.core, input)
}

func (s *Service) GetUser(ctx context.Context, input GetUserInput) result.Envelope {
	return jirauser.GetUser(ctx, s.core, input)
}

func (s *Service) SearchUsers(ctx context.Context, input SearchUsersInput) result.Envelope {
	return jirauser.SearchUsers(ctx, s.core, input)
}

func (s *Service) PickUsers(ctx context.Context, input PickUsersInput) result.Envelope {
	return jirauser.PickUsers(ctx, s.core, input)
}

func (s *Service) FindAssignableUsers(ctx context.Context, input FindAssignableUsersInput) result.Envelope {
	return jirauser.FindAssignableUsers(ctx, s.core, input)
}

func (s *Service) GetWorkflows(ctx context.Context, input GetWorkflowsInput) result.Envelope {
	return workflow.GetWorkflows(ctx, s.core, input)
}
