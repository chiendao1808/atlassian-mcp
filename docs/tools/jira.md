# Jira Tools

The Jira module registers one canonical, unversioned Jira tool roster when it has a valid Jira base URL. The settings come from one source: the settings file that `atlassian-mcp setup` writes, when the server starts with `--config`, or environment variables without it. The Jira version selects the implementation:

| Value | Authentication | Registered surface |
|---|---|---|
| unset (environment variables only) or `legacy` | `jira_authenticate` accepts username/password or falls back to the configured user name and password; credentials stay in process memory. | Legacy Jira Server `/rest/api/2` roster. |
| `10.7` | An access token is required at startup; `jira_authenticate` has an empty input schema and revalidates the configured token with `GET /myself`. | Jira Data Center 10.7 partial rollout, exactly 36 tools. |

Jira settings:

| Settings file | Environment variable | Default | Notes |
|---|---|---|---|
| `jira.url` | `JIRA_BASE_URL` | none | Enables Jira. |
| `jira.apiVersion` | `JIRA_API_VERSION` | `legacy` | Must be `legacy` or `10.7`. Required in the settings file. |
| `jira.token` | `JIRA_ACCESS_TOKEN` | none | Required for `10.7`; sent as Bearer auth and never accepted through tool input. |
| `jira.username`, `jira.password` | `JIRA_USERNAME`, `JIRA_PASSWORD` | none | Optional, `legacy` only. |
| `jira.caFile` | `JIRA_CA_FILE` | system | CA file when TLS verification is on. |
| `jira.maxAttachmentBytes` | `JIRA_MAX_ATTACHMENT_BYTES` | `104857600` | Positive byte ceiling for one decoded attachment upload, `10.7` only. Invalid values disable Jira registration. |

Run `atlassian-mcp setup` to enter these settings. It asks for the URL, the Jira version and the token, or for the user name and password with `legacy`, and checks them with your server. You can leave out the token and save the other settings, but the server then starts without the Jira 10.7 tools. To add the token, run setup again and reopen your agents. See the [README](../../README.md#setup). Setup does not ask for `jira.maxAttachmentBytes`; add it to the settings file yourself if you need it. Setup keeps a valid value.

The old installers `install-from-remote.sh` and `install-from-remote.ps1` were removed in `v1.1.2`. See [Move from the old installers](../../README.md#move-from-the-old-installers). Do not put a token in installer commands, URLs, logs or docs.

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
