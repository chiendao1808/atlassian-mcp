package issue

import (
	"context"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/observability"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Visibility is Jira's native role/group visibility shape for comments.
type Visibility struct {
	Type  string `json:"type" jsonschema:"Jira visibility type, usually role or group"`
	Value string `json:"value" jsonschema:"Jira role or group value for the selected visibility type"`
}

// ListIssueCommentsInput selects one issue's comments with optional Jira paging and expansion.
type ListIssueCommentsInput struct {
	IssueIDOrKey string   `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	StartAt      *int     `json:"startAt,omitempty" jsonschema:"Pagination offset; omitted means Jira's default"`
	MaxResults   *int     `json:"maxResults,omitempty" jsonschema:"Maximum results; omitted means Jira's default"`
	OrderBy      string   `json:"orderBy,omitempty" jsonschema:"Optional Jira orderBy value"`
	Expand       []string `json:"expand,omitempty" jsonschema:"Optional Jira expand query values"`
}

// AddIssueCommentInput carries the caller-supplied fields Jira accepts when creating a comment.
type AddIssueCommentInput struct {
	IssueIDOrKey string      `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	Body         string      `json:"body" jsonschema:"Comment body text"`
	Visibility   *Visibility `json:"visibility,omitempty" jsonschema:"Optional Jira role/group visibility"`
	Expand       []string    `json:"expand,omitempty" jsonschema:"Optional Jira expand query values"`
}

// GetIssueCommentInput selects one issue comment and optional Jira response expansions.
type GetIssueCommentInput struct {
	IssueIDOrKey string   `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	CommentID    string   `json:"commentId" jsonschema:"Jira comment ID"`
	Expand       []string `json:"expand,omitempty" jsonschema:"Optional Jira expand query values"`
}

// UpdateIssueCommentInput carries the caller-supplied fields Jira accepts when updating a comment.
type UpdateIssueCommentInput struct {
	IssueIDOrKey string      `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	CommentID    string      `json:"commentId" jsonschema:"Jira comment ID"`
	Body         string      `json:"body" jsonschema:"Updated comment body text"`
	Visibility   *Visibility `json:"visibility,omitempty" jsonschema:"Optional replacement Jira role/group visibility"`
	Expand       []string    `json:"expand,omitempty" jsonschema:"Optional Jira expand query values"`
}

// DeleteIssueCommentInput selects one Jira issue comment to delete.
type DeleteIssueCommentInput struct {
	IssueIDOrKey string `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	CommentID    string `json:"commentId" jsonschema:"Jira comment ID"`
}

// ListIssueComments returns Jira's native comments page for one issue.
func ListIssueComments(ctx context.Context, svc *common.Service, input ListIssueCommentsInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_list_issue_comments", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	q := common.Query{}.Int("startAt", input.StartAt).Int("maxResults", input.MaxResults).Add("orderBy", input.OrderBy).CSV("expand", input.Expand)
	var comments map[string]any
	if err := svc.Client().GetJSON(ctx, "/issue/"+issueID+"/comment", map[string][]string(q), &comments); err != nil {
		return common.ClientError("jira_list_issue_comments", "", err)
	}
	return result.OK("jira", "jira_list_issue_comments", observability.Redact(comments))
}

// AddIssueComment creates one Jira comment without synthesizing server-managed fields.
func AddIssueComment(ctx context.Context, svc *common.Service, input AddIssueCommentInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_add_issue_comment", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	body, invalid := commentBody("jira_add_issue_comment", input.Body, input.Visibility)
	if invalid != nil {
		return *invalid
	}
	q := common.Query{}.CSV("expand", input.Expand)
	var comment map[string]any
	if err := svc.Client().PostJSONQuery(ctx, "/issue/"+issueID+"/comment", map[string][]string(q), body, &comment); err != nil {
		return common.ClientError("jira_add_issue_comment", "", err)
	}
	return result.OK("jira", "jira_add_issue_comment", observability.Redact(comment))
}

// GetIssueComment returns Jira's native comment document for one issue comment.
func GetIssueComment(ctx context.Context, svc *common.Service, input GetIssueCommentInput) result.Envelope {
	path, invalid := commentPath("jira_get_issue_comment", input.IssueIDOrKey, input.CommentID)
	if invalid != nil {
		return *invalid
	}
	q := common.Query{}.CSV("expand", input.Expand)
	var comment map[string]any
	if err := svc.Client().GetJSON(ctx, path, map[string][]string(q), &comment); err != nil {
		return common.ClientError("jira_get_issue_comment", "", err)
	}
	return result.OK("jira", "jira_get_issue_comment", observability.Redact(comment))
}

// UpdateIssueComment updates one Jira comment without sending server-managed fields.
func UpdateIssueComment(ctx context.Context, svc *common.Service, input UpdateIssueCommentInput) result.Envelope {
	path, invalid := commentPath("jira_update_issue_comment", input.IssueIDOrKey, input.CommentID)
	if invalid != nil {
		return *invalid
	}
	body, invalid := commentBody("jira_update_issue_comment", input.Body, input.Visibility)
	if invalid != nil {
		return *invalid
	}
	q := common.Query{}.CSV("expand", input.Expand)
	var comment map[string]any
	if err := svc.Client().PutJSONQuery(ctx, path, map[string][]string(q), body, &comment); err != nil {
		return common.ClientError("jira_update_issue_comment", "", err)
	}
	return result.OK("jira", "jira_update_issue_comment", observability.Redact(comment))
}

// DeleteIssueComment deletes one Jira comment and returns a mutation acknowledgement for 204 responses.
func DeleteIssueComment(ctx context.Context, svc *common.Service, input DeleteIssueCommentInput) result.Envelope {
	path, invalid := commentPath("jira_delete_issue_comment", input.IssueIDOrKey, input.CommentID)
	if invalid != nil {
		return *invalid
	}
	if err := svc.Client().DeleteJSON(ctx, path, nil, nil); err != nil {
		return common.ClientError("jira_delete_issue_comment", "", err)
	}
	return common.MutationOK("jira_delete_issue_comment")
}

func commentPath(tool, issueIDOrKey, commentID string) (string, *result.Envelope) {
	issueID, invalid := common.CleanPathSegment(tool, "issueIdOrKey", issueIDOrKey)
	if invalid != nil {
		return "", invalid
	}
	id, invalid := common.CleanPathSegment(tool, "commentId", commentID)
	if invalid != nil {
		return "", invalid
	}
	return "/issue/" + issueID + "/comment/" + id, nil
}

func commentBody(tool, text string, visibility *Visibility) (map[string]any, *result.Envelope) {
	if strings.TrimSpace(text) == "" {
		env := common.ValidationError(tool, "body is required")
		return nil, &env
	}
	body := map[string]any{"body": text}
	if visibility != nil {
		body["visibility"] = visibility
	}
	return body, nil
}

// RegisterComments binds comment handlers in the central Jira 10.7 roster.
func RegisterComments(svc *common.Service, server *mcp.Server, defs []*mcp.Tool) {
	common.AddTool(server, defs, "jira_list_issue_comments", func(ctx context.Context, input ListIssueCommentsInput) result.Envelope {
		return ListIssueComments(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_add_issue_comment", func(ctx context.Context, input AddIssueCommentInput) result.Envelope {
		return AddIssueComment(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_get_issue_comment", func(ctx context.Context, input GetIssueCommentInput) result.Envelope {
		return GetIssueComment(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_update_issue_comment", func(ctx context.Context, input UpdateIssueCommentInput) result.Envelope {
		return UpdateIssueComment(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_delete_issue_comment", func(ctx context.Context, input DeleteIssueCommentInput) result.Envelope {
		return DeleteIssueComment(ctx, svc, input)
	})
}
