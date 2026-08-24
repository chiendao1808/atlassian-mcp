package issue

import (
	"context"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/observability"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// GetIssueInput selects one Jira issue and optional native Jira query expansions.
type GetIssueInput struct {
	IssueIDOrKey  string   `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	Fields        []string `json:"fields,omitempty" jsonschema:"Optional Jira fields query values"`
	Expand        []string `json:"expand,omitempty" jsonschema:"Optional Jira expand query values"`
	UpdateHistory bool     `json:"updateHistory,omitempty" jsonschema:"Whether Jira should update issue history"`
	Properties    []string `json:"properties,omitempty" jsonschema:"Optional issue property keys to return"`
}

// CreateIssueInput carries Jira's native create issue payload fields.
type CreateIssueInput struct {
	Fields          map[string]any `json:"fields" jsonschema:"Native Jira fields payload for the new issue"`
	Update          map[string]any `json:"update,omitempty" jsonschema:"Optional native Jira update operations"`
	Transition      map[string]any `json:"transition,omitempty" jsonschema:"Optional native Jira transition object"`
	HistoryMetadata map[string]any `json:"historyMetadata,omitempty" jsonschema:"Optional native Jira history metadata"`
	UpdateHistory   bool           `json:"updateHistory,omitempty" jsonschema:"Whether Jira should update issue history"`
}

// BulkCreateIssuesInput carries one or more native Jira create payloads.
type BulkCreateIssuesInput struct {
	IssueUpdates []map[string]any `json:"issueUpdates" jsonschema:"One or more native Jira issue create payloads"`
}

// UpdateIssueInput passes Jira fields/update JSON through unchanged.
type UpdateIssueInput struct {
	IssueIDOrKey    string         `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	Fields          map[string]any `json:"fields,omitempty" jsonschema:"Optional native Jira fields payload"`
	Update          map[string]any `json:"update,omitempty" jsonschema:"Optional native Jira update operations"`
	Transition      map[string]any `json:"transition,omitempty" jsonschema:"Optional native Jira transition object"`
	HistoryMetadata map[string]any `json:"historyMetadata,omitempty" jsonschema:"Optional native Jira history metadata"`
	NotifyUsers     bool           `json:"notifyUsers,omitempty" jsonschema:"Whether Jira should notify users"`
}

// DeleteIssueInput deletes one Jira issue and can opt into deleting subtasks.
type DeleteIssueInput struct {
	IssueIDOrKey   string `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	DeleteSubtasks bool   `json:"deleteSubtasks,omitempty" jsonschema:"Also delete this issue's subtasks"`
}

// AssignIssueInput carries Jira's assignee user bean by name.
type AssignIssueInput struct {
	IssueIDOrKey string `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	Name         string `json:"name,omitempty" jsonschema:"Username to assign; empty unassigns according to Jira policy"`
}

// ArchiveIssueInput archives one issue and can opt into Jira notifications.
type ArchiveIssueInput struct {
	IssueIDOrKey string `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	NotifyUsers  bool   `json:"notifyUsers,omitempty" jsonschema:"Whether Jira should notify users"`
}

// RestoreIssueInput restores one archived issue and can opt into Jira notifications.
type RestoreIssueInput struct {
	IssueIDOrKey string `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	NotifyUsers  bool   `json:"notifyUsers,omitempty" jsonschema:"Whether Jira should notify users"`
}

// GetIssueEditMetaInput selects one issue's edit metadata.
type GetIssueEditMetaInput struct {
	IssueIDOrKey string `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
}

// GetCreateIssueTypesInput selects create metadata issue types for one project.
type GetCreateIssueTypesInput struct {
	ProjectIDOrKey string `json:"projectIdOrKey" jsonschema:"Jira project ID or key"`
	StartAt        *int   `json:"startAt,omitempty" jsonschema:"Pagination offset; omitted means Jira's default"`
	MaxResults     *int   `json:"maxResults,omitempty" jsonschema:"Maximum results; omitted means Jira's default"`
}

// GetCreateFieldsInput selects create metadata fields for one project and issue type.
type GetCreateFieldsInput struct {
	ProjectIDOrKey string `json:"projectIdOrKey" jsonschema:"Jira project ID or key"`
	IssueTypeID    string `json:"issueTypeId" jsonschema:"Jira issue type ID"`
	StartAt        *int   `json:"startAt,omitempty" jsonschema:"Pagination offset; omitted means Jira's default"`
	MaxResults     *int   `json:"maxResults,omitempty" jsonschema:"Maximum results; omitted means Jira's default"`
}

// ListIssueTransitionsInput selects one issue's available workflow transitions.
type ListIssueTransitionsInput struct {
	IssueIDOrKey string   `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	TransitionID string   `json:"transitionId,omitempty" jsonschema:"Optional transition ID filter"`
	Expand       []string `json:"expand,omitempty" jsonschema:"Optional Jira expand query values"`
}

// TransitionIssueInput carries Jira's native transition payload.
type TransitionIssueInput struct {
	IssueIDOrKey    string         `json:"issueIdOrKey" jsonschema:"Jira issue ID or key"`
	Transition      map[string]any `json:"transition" jsonschema:"Native Jira transition object"`
	Fields          map[string]any `json:"fields,omitempty" jsonschema:"Optional native Jira fields payload"`
	Update          map[string]any `json:"update,omitempty" jsonschema:"Optional native Jira update operations"`
	HistoryMetadata map[string]any `json:"historyMetadata,omitempty" jsonschema:"Optional native Jira history metadata"`
}

// GetIssue returns Jira's native issue document after validating the key stays in one URL segment.
func GetIssue(ctx context.Context, svc *common.Service, input GetIssueInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_get_issue", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	q := common.Query{}.CSV("fields", input.Fields).CSV("expand", input.Expand).CSV("properties", input.Properties)
	q = addBoolQuery(q, "updateHistory", input.UpdateHistory)
	var issue map[string]any
	if err := svc.Client().GetJSON(ctx, "/issue/"+issueID, map[string][]string(q), &issue); err != nil {
		return common.ClientError("jira_get_issue", "", err)
	}
	return result.OK("jira", "jira_get_issue", observability.Redact(map[string]any{"issue": issue}))
}

// CreateIssue creates one Jira issue using only caller-supplied native fields.
func CreateIssue(ctx context.Context, svc *common.Service, input CreateIssueInput) result.Envelope {
	if len(input.Fields) == 0 {
		return common.ValidationError("jira_create_issue", "fields is required")
	}
	body := issueBody(input.Fields, input.Update, input.Transition, input.HistoryMetadata)
	q := addBoolQuery(nil, "updateHistory", input.UpdateHistory)
	var created map[string]any
	if err := svc.Client().PostJSONQuery(ctx, "/issue", map[string][]string(q), body, &created); err != nil {
		return common.ClientError("jira_create_issue", "", err)
	}
	return result.OK("jira", "jira_create_issue", observability.Redact(created))
}

// BulkCreateIssues sends Jira's native issueUpdates array without per-row rewriting.
func BulkCreateIssues(ctx context.Context, svc *common.Service, input BulkCreateIssuesInput) result.Envelope {
	if len(input.IssueUpdates) == 0 {
		return common.ValidationError("jira_bulk_create_issues", "issueUpdates is required and must not be empty")
	}
	var created map[string]any
	if err := svc.Client().PostJSON(ctx, "/issue/bulk", map[string]any{"issueUpdates": input.IssueUpdates}, &created); err != nil {
		return common.ClientError("jira_bulk_create_issues", "", err)
	}
	return result.OK("jira", "jira_bulk_create_issues", observability.Redact(created))
}

// UpdateIssueFields sends Jira's native update body and returns a 204 mutation acknowledgement.
func UpdateIssueFields(ctx context.Context, svc *common.Service, input UpdateIssueInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_update_issue_fields", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	body := issueBody(input.Fields, input.Update, input.Transition, input.HistoryMetadata)
	q := addBoolQuery(nil, "notifyUsers", input.NotifyUsers)
	if err := svc.Client().PutJSONQuery(ctx, "/issue/"+issueID, map[string][]string(q), body, nil); err != nil {
		return common.ClientError("jira_update_issue_fields", "", err)
	}
	return common.MutationOK("jira_update_issue_fields")
}

// DeleteIssue deletes one issue and returns a 204 mutation acknowledgement.
func DeleteIssue(ctx context.Context, svc *common.Service, input DeleteIssueInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_delete_issue", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	q := addBoolQuery(nil, "deleteSubtasks", input.DeleteSubtasks)
	if err := svc.Client().DeleteJSON(ctx, "/issue/"+issueID, map[string][]string(q), nil); err != nil {
		return common.ClientError("jira_delete_issue", "", err)
	}
	return common.MutationOK("jira_delete_issue")
}

// AssignIssue sends Jira's assignee user bean by name and returns a 204 mutation acknowledgement.
func AssignIssue(ctx context.Context, svc *common.Service, input AssignIssueInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_assign_issue", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	if err := svc.Client().PutJSON(ctx, "/issue/"+issueID+"/assignee", map[string]any{"name": input.Name}, nil); err != nil {
		return common.ClientError("jira_assign_issue", "", err)
	}
	return common.MutationOK("jira_assign_issue")
}

// ArchiveIssue archives one issue without inventing a JSON body.
func ArchiveIssue(ctx context.Context, svc *common.Service, input ArchiveIssueInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_archive_issue", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	q := addBoolQuery(nil, "notifyUsers", input.NotifyUsers)
	if err := svc.Client().PutJSONQuery(ctx, "/issue/"+issueID+"/archive", map[string][]string(q), nil, nil); err != nil {
		return common.ClientError("jira_archive_issue", "", err)
	}
	return common.MutationOK("jira_archive_issue")
}

// RestoreIssue restores one archived issue without inventing a JSON body.
func RestoreIssue(ctx context.Context, svc *common.Service, input RestoreIssueInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_restore_issue", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	q := addBoolQuery(nil, "notifyUsers", input.NotifyUsers)
	if err := svc.Client().PutJSONQuery(ctx, "/issue/"+issueID+"/restore", map[string][]string(q), nil, nil); err != nil {
		return common.ClientError("jira_restore_issue", "", err)
	}
	return common.MutationOK("jira_restore_issue")
}

// GetIssueEditMeta returns Jira's native edit metadata for one issue.
func GetIssueEditMeta(ctx context.Context, svc *common.Service, input GetIssueEditMetaInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_get_issue_editmeta", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	var meta map[string]any
	if err := svc.Client().GetJSON(ctx, "/issue/"+issueID+"/editmeta", nil, &meta); err != nil {
		return common.ClientError("jira_get_issue_editmeta", "", err)
	}
	return result.OK("jira", "jira_get_issue_editmeta", observability.Redact(meta))
}

// GetCreateIssueTypes returns paged native create metadata issue types for one project.
func GetCreateIssueTypes(ctx context.Context, svc *common.Service, input GetCreateIssueTypesInput) result.Envelope {
	projectID, invalid := common.CleanPathSegment("jira_get_create_issue_types", "projectIdOrKey", input.ProjectIDOrKey)
	if invalid != nil {
		return *invalid
	}
	q := common.Query{}.Int("startAt", input.StartAt).Int("maxResults", input.MaxResults)
	var issueTypes map[string]any
	if err := svc.Client().GetJSON(ctx, "/issue/createmeta/"+projectID+"/issuetypes", map[string][]string(q), &issueTypes); err != nil {
		return common.ClientError("jira_get_create_issue_types", "", err)
	}
	return result.OK("jira", "jira_get_create_issue_types", observability.Redact(issueTypes))
}

// GetCreateFields returns paged native create metadata fields for one project and issue type.
func GetCreateFields(ctx context.Context, svc *common.Service, input GetCreateFieldsInput) result.Envelope {
	projectID, invalid := common.CleanPathSegment("jira_get_create_fields", "projectIdOrKey", input.ProjectIDOrKey)
	if invalid != nil {
		return *invalid
	}
	issueTypeID, invalid := common.CleanPathSegment("jira_get_create_fields", "issueTypeId", input.IssueTypeID)
	if invalid != nil {
		return *invalid
	}
	q := common.Query{}.Int("startAt", input.StartAt).Int("maxResults", input.MaxResults)
	var fields map[string]any
	path := "/issue/createmeta/" + projectID + "/issuetypes/" + issueTypeID
	if err := svc.Client().GetJSON(ctx, path, map[string][]string(q), &fields); err != nil {
		return common.ClientError("jira_get_create_fields", "", err)
	}
	return result.OK("jira", "jira_get_create_fields", observability.Redact(fields))
}

// ListIssueTransitions returns Jira's native transition list for one issue.
func ListIssueTransitions(ctx context.Context, svc *common.Service, input ListIssueTransitionsInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_list_issue_transitions", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	q := common.Query{}.Add("transitionId", input.TransitionID).CSV("expand", input.Expand)
	var transitions map[string]any
	if err := svc.Client().GetJSON(ctx, "/issue/"+issueID+"/transitions", map[string][]string(q), &transitions); err != nil {
		return common.ClientError("jira_list_issue_transitions", "", err)
	}
	return result.OK("jira", "jira_list_issue_transitions", observability.Redact(transitions))
}

// TransitionIssue performs one workflow transition using Jira's native transition payload.
func TransitionIssue(ctx context.Context, svc *common.Service, input TransitionIssueInput) result.Envelope {
	issueID, invalid := common.CleanPathSegment("jira_transition_issue", "issueIdOrKey", input.IssueIDOrKey)
	if invalid != nil {
		return *invalid
	}
	if len(input.Transition) == 0 {
		return common.ValidationError("jira_transition_issue", "transition is required")
	}
	body := issueBody(input.Fields, input.Update, input.Transition, input.HistoryMetadata)
	if err := svc.Client().PostJSON(ctx, "/issue/"+issueID+"/transitions", body, nil); err != nil {
		return common.ClientError("jira_transition_issue", "", err)
	}
	return common.MutationOK("jira_transition_issue")
}

func issueBody(fields, update, transition, historyMetadata map[string]any) map[string]any {
	body := map[string]any{}
	if len(fields) > 0 {
		body["fields"] = fields
	}
	if len(update) > 0 {
		body["update"] = update
	}
	if len(transition) > 0 {
		body["transition"] = transition
	}
	if len(historyMetadata) > 0 {
		body["historyMetadata"] = historyMetadata
	}
	return body
}

func addBoolQuery(q common.Query, key string, value bool) common.Query {
	if !value {
		return q
	}
	return q.Add(key, "true")
}

// Register binds issue, transition, and create-metadata handlers in the central Jira 10.7 roster.
func Register(svc *common.Service, server *mcp.Server, defs []*mcp.Tool) {
	common.AddTool(server, defs, "jira_get_issue", func(ctx context.Context, input GetIssueInput) result.Envelope {
		return GetIssue(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_create_issue", func(ctx context.Context, input CreateIssueInput) result.Envelope {
		return CreateIssue(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_bulk_create_issues", func(ctx context.Context, input BulkCreateIssuesInput) result.Envelope {
		return BulkCreateIssues(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_update_issue_fields", func(ctx context.Context, input UpdateIssueInput) result.Envelope {
		return UpdateIssueFields(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_delete_issue", func(ctx context.Context, input DeleteIssueInput) result.Envelope {
		return DeleteIssue(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_assign_issue", func(ctx context.Context, input AssignIssueInput) result.Envelope {
		return AssignIssue(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_archive_issue", func(ctx context.Context, input ArchiveIssueInput) result.Envelope {
		return ArchiveIssue(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_restore_issue", func(ctx context.Context, input RestoreIssueInput) result.Envelope {
		return RestoreIssue(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_get_issue_editmeta", func(ctx context.Context, input GetIssueEditMetaInput) result.Envelope {
		return GetIssueEditMeta(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_get_create_issue_types", func(ctx context.Context, input GetCreateIssueTypesInput) result.Envelope {
		return GetCreateIssueTypes(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_get_create_fields", func(ctx context.Context, input GetCreateFieldsInput) result.Envelope {
		return GetCreateFields(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_list_issue_transitions", func(ctx context.Context, input ListIssueTransitionsInput) result.Envelope {
		return ListIssueTransitions(ctx, svc, input)
	})
	common.AddTool(server, defs, "jira_transition_issue", func(ctx context.Context, input TransitionIssueInput) result.Envelope {
		return TransitionIssue(ctx, svc, input)
	})
}
