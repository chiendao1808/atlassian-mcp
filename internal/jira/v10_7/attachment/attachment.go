package attachment

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/observability"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// AddIssueAttachmentInput carries one JSON-safe attachment upload for Jira's multipart endpoint.
type AddIssueAttachmentInput struct {
	IssueIDOrKey  string `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	Filename      string `json:"filename" jsonschema:"Filename to send in the multipart file part"`
	ContentBase64 string `json:"contentBase64" jsonschema:"Base64-encoded file content"`
}

// GetAttachmentInput selects one Jira attachment metadata record.
type GetAttachmentInput struct {
	AttachmentID string `json:"attachmentId" jsonschema:"Jira attachment ID"`
}

// DeleteIssueAttachmentInput selects one Jira attachment for deletion.
type DeleteIssueAttachmentInput struct {
	AttachmentID string `json:"attachmentId" jsonschema:"Jira attachment ID"`
}

// GetAttachmentCapabilities returns Jira's native attachment enabled/uploadLimit metadata.
func GetAttachmentCapabilities(ctx context.Context, svc *common.Service, _ struct{}) result.Envelope {
	var meta map[string]any
	if err := svc.Client().GetJSON(ctx, "/attachment/meta", nil, &meta); err != nil {
		return common.ClientError("jira_get_attachment_capabilities", "", err)
	}
	return result.OK("jira", "jira_get_attachment_capabilities", observability.Redact(meta))
}

// AddIssueAttachment uploads one base64-decoded file as multipart field "file".
// The decoded size is estimated before decoding so oversized JSON payloads do
// not allocate upload buffers or reach Jira.
func AddIssueAttachment(ctx context.Context, svc *common.Service, input AddIssueAttachmentInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_add_issue_attachment", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	if strings.TrimSpace(input.Filename) == "" {
		return common.ValidationError("jira_add_issue_attachment", "filename is required")
	}
	if strings.ContainsAny(input.Filename, "\r\n\x00") {
		return common.ValidationError("jira_add_issue_attachment", "filename must not contain CR, LF, or NUL")
	}
	if strings.ContainsAny(input.ContentBase64, "\r\n") {
		return common.ValidationError("jira_add_issue_attachment", "contentBase64 must not contain CR or LF")
	}
	if estimatedDecodedBase64Len(input.ContentBase64) > svc.AttachmentMaxBytes() {
		return common.ValidationError("jira_add_issue_attachment", "contentBase64 decoded size exceeds JIRA_MAX_ATTACHMENT_BYTES")
	}
	content, err := base64.StdEncoding.DecodeString(input.ContentBase64)
	if err != nil {
		return common.ValidationError("jira_add_issue_attachment", "contentBase64 must be valid base64")
	}

	var attachments []any
	headers := map[string]string{"X-Atlassian-Token": "no-check"}
	err = svc.Client().DoMultipart(
		ctx,
		"/issue/"+issueID+"/attachments",
		nil,
		"file",
		input.Filename,
		bytes.NewReader(content),
		headers,
		&attachments,
	)
	if err != nil {
		return common.ClientError("jira_add_issue_attachment", "", err)
	}
	return result.OK("jira", "jira_add_issue_attachment", observability.Redact(attachments))
}

// estimatedDecodedBase64Len returns the decoded length implied by canonical
// padded base64 without allocating the decoded byte slice. DecodeString still
// performs full syntax validation afterward.
func estimatedDecodedBase64Len(value string) int64 {
	n := len(value)
	if n == 0 {
		return 0
	}

	padding := 0
	if value[n-1] == '=' {
		padding++
	}
	if n > 1 && value[n-2] == '=' {
		padding++
	}
	decodedLen := n/4*3 - padding
	if decodedLen < 0 {
		return 0
	}
	return int64(decodedLen)
}

// GetAttachment returns Jira's native attachment metadata after path-segment validation.
func GetAttachment(ctx context.Context, svc *common.Service, input GetAttachmentInput) result.Envelope {
	attachmentID, invalid := common.CleanPathSegment("jira_get_attachment", "attachmentId", input.AttachmentID)
	if invalid != nil {
		return *invalid
	}
	var attachment map[string]any
	if err := svc.Client().GetJSON(ctx, "/attachment/"+attachmentID, nil, &attachment); err != nil {
		return common.ClientError("jira_get_attachment", "", err)
	}
	return result.OK("jira", "jira_get_attachment", observability.Redact(attachment))
}

// DeleteIssueAttachment deletes one attachment by its global attachment ID and returns Jira's 204 ack.
func DeleteIssueAttachment(ctx context.Context, svc *common.Service, input DeleteIssueAttachmentInput) result.Envelope {
	attachmentID, invalid := common.CleanPathSegment("jira_delete_issue_attachment", "attachmentId", input.AttachmentID)
	if invalid != nil {
		return *invalid
	}
	if err := svc.Client().DeleteJSON(ctx, "/attachment/"+attachmentID, nil, nil); err != nil {
		return common.ClientError("jira_delete_issue_attachment", "", err)
	}
	return common.MutationOK("jira_delete_issue_attachment")
}

// Register binds attachment handlers in the central Jira 10.7 roster.
func Register(svc *common.Service, server *mcp.Server, defs []*mcp.Tool) {
	common.AddTool(server, defs, "jira_get_attachment_capabilities", func(ctx context.Context, input struct{}) result.Envelope {
		return GetAttachmentCapabilities(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_add_issue_attachment", func(ctx context.Context, input AddIssueAttachmentInput) result.Envelope {
		return AddIssueAttachment(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_get_attachment", func(ctx context.Context, input GetAttachmentInput) result.Envelope {
		return GetAttachment(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_delete_issue_attachment", func(ctx context.Context, input DeleteIssueAttachmentInput) result.Envelope {
		return DeleteIssueAttachment(ctx, svc, input)
	})
}
