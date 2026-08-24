# Jira Tools

The Jira module registers one canonical, unversioned Jira tool roster after valid `JIRA_BASE_URL` static configuration. `JIRA_API_VERSION` selects the implementation:

| Value | Authentication | Registered surface |
|---|---|---|
| unset or `legacy` | `jira_authenticate` accepts username/password or falls back to `JIRA_USERNAME`/`JIRA_PASSWORD`; credentials stay in process memory. | Legacy Jira Server `/rest/api/2` roster. |
| `10.7` | `JIRA_ACCESS_TOKEN` is required at startup; `jira_authenticate` has an empty input schema and revalidates the configured token with `GET /myself`. | Jira Data Center 10.7 partial rollout, exactly 36 tools. |

Static Jira 10.7 configuration:

| Variable | Default | Notes |
|---|---|---|
| `JIRA_API_VERSION` | `legacy` | Must be `legacy` or `10.7`. |
| `JIRA_ACCESS_TOKEN` | none | Required only when `JIRA_API_VERSION=10.7`; sent as Bearer auth and never accepted through tool input. |
| `JIRA_MAX_ATTACHMENT_BYTES` | `104857600` | Positive decimal byte ceiling for one decoded attachment upload. Invalid values disable Jira registration. |

The Bash and PowerShell installers configure `JIRA_API_VERSION` as `legacy` by default. Legacy installs may map optional `JIRA_USERNAME`/`JIRA_PASSWORD`; Jira 10.7 maps the variable named by `--jira-access-token-env` / `-JiraAccessTokenEnv` to `JIRA_ACCESS_TOKEN`. Bash requires a non-whitespace selected token only for non-interactive installs or Codex configuration. Interactive non-Codex Bash installs may defer token resolution to wrapper runtime; dry-runs may omit it because they validate arguments without writing a wrapper or config. PowerShell has no wrapper and resolves a non-whitespace token at install time. Do not put the token value in installer commands, URLs, logs, or docs.

Jira 10.7 registers these 36 canonical tools:

| Tool | Access | Notes |
|---|---|---|
| `jira_authenticate` | Read-only status | Empty input schema; validates the configured access token with `GET /myself` and returns redacted user data. |
| `jira_get_issue` | Read-only | Reads one issue by `issueIdOrKey`. |
| `jira_create_issue` | Additive write | Creates one issue from Jira native create fields. |
| `jira_bulk_create_issues` | Additive write | Creates multiple issues and preserves Jira's accepted bulk response, including row-level errors. |
| `jira_update_issue_fields` | Destructive write | Updates native issue `fields` and/or `update` operations. |
| `jira_delete_issue` | Destructive write | Deletes one issue. |
| `jira_assign_issue` | Destructive write | Assigns or unassigns one issue. |
| `jira_archive_issue` | Destructive write | Archives one issue. |
| `jira_restore_issue` | Destructive write | Restores one archived issue. |
| `jira_get_issue_editmeta` | Read-only | Reads edit metadata for one issue. |
| `jira_get_create_issue_types` | Read-only | Reads issue types available for create in one project. |
| `jira_get_create_fields` | Read-only | Reads create fields for one project issue type. |
| `jira_list_issue_transitions` | Read-only | Lists workflow transitions for one issue. |
| `jira_transition_issue` | Destructive write | Performs one workflow transition. |
| `jira_search_issues` | Read-only | Runs Jira POST `/search`; changelog search is represented with `expand=["changelog"]`. |
| `jira_list_issue_comments` | Read-only | Lists comments for one issue. |
| `jira_add_issue_comment` | Additive write | Adds one issue comment. |
| `jira_get_issue_comment` | Read-only | Reads one issue comment. |
| `jira_update_issue_comment` | Destructive write | Updates one issue comment. |
| `jira_delete_issue_comment` | Destructive write | Deletes one issue comment. |
| `jira_get_attachment_capabilities` | Read-only | Reads Jira attachment enabled/upload-limit metadata. |
| `jira_add_issue_attachment` | Additive write | Uploads one JSON-safe base64 file as multipart field `file`; sends `X-Atlassian-Token: no-check`; rejects decoded payloads above `JIRA_MAX_ATTACHMENT_BYTES`. |
| `jira_get_attachment` | Read-only | Reads one attachment metadata record. |
| `jira_delete_issue_attachment` | Destructive write | Deletes one attachment by global attachment ID. |
| `jira_get_fields` | Read-only | Reads Jira field metadata. |
| `jira_create_custom_field` | Destructive write | Creates one custom field. |
| `jira_get_issue_types` | Read-only | Reads issue type metadata. |
| `jira_get_priorities` | Read-only | Reads priority metadata. |
| `jira_get_statuses` | Read-only | Reads status metadata. |
| `jira_get_resolutions` | Read-only | Reads resolution metadata. |
| `jira_get_current_user` | Read-only | Reads the access-token-authenticated user. |
| `jira_get_user` | Read-only | Reads one user by username or key. |
| `jira_search_users` | Read-only | Searches users. |
| `jira_pick_users` | Read-only | Uses Jira user picker. |
| `jira_find_assignable_users` | Read-only | Finds assignable users for one issue or project context. |
| `jira_get_workflows` | Read-only | Reads workflow metadata. |

The original Jira 10.7 reference contract is 59 canonical names from the Jira Data Center 10.7.4 baseline in `docs/specs/jira-10.7-tool-matrix.md`. The remaining 23 names are deferred and unregistered in this rollout: worklogs (`jira_list_issue_worklogs`, `jira_add_issue_worklog`, `jira_get_issue_worklog`, `jira_update_issue_worklog`, `jira_delete_issue_worklog`), watchers/votes (`jira_get_issue_watchers`, `jira_add_issue_watcher`, `jira_remove_issue_watcher`, `jira_get_issue_votes`, `jira_vote_issue`, `jira_unvote_issue`), project reads/roles (`jira_list_projects`, `jira_get_project`, `jira_list_project_components`, `jira_list_project_versions`, `jira_get_project_statuses`, `jira_get_project_roles`, `jira_get_project_role`, `jira_add_project_role_actors`, `jira_remove_project_role_actor`), and project administration (`jira_create_project`, `jira_update_project`, `jira_delete_project`).

All tool results use the shared envelope: `success`, `service`, `tool`, `data`, `error`, and optional `meta`. Local build and SDK-boundary checks do not prove live Jira 10.7.4 compatibility; live proof remains a separate UAT gate.
