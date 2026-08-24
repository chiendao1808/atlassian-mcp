# ADR-0007: Jira Version Selection and 10.7 Access-Token Authentication

## Status

Accepted for the Jira 10.7 partial rollout.

## Context

The server already exposes canonical Jira MCP tool names for the legacy Jira Server implementation. Jira Data Center 10.7 support must keep those canonical names, select exactly one Jira implementation at startup, and avoid passing 10.7 credentials through MCP tool input.

The Jira 10.7 source contract is the 59-name mapping derived from the Jira Data Center 10.7.4 REST reference. The current executable rollout intentionally registers only 36 accepted names: auth, issues/search, comments, attachments, metadata, users, and workflow metadata. The remaining 23 worklog, watcher/vote, project read/role, and project administration names remain deferred and unregistered.

## Decision

`JIRA_API_VERSION` selects Jira behavior. A missing value defaults to `legacy`; accepted values are `legacy` and `10.7`. Any other value is a static configuration error and disables Jira registration without disabling other modules.

Legacy Jira keeps the existing Basic Auth session model. `jira_authenticate` accepts username/password input or falls back to `JIRA_USERNAME`/`JIRA_PASSWORD`, stores credentials only in process memory, and failed re-authentication leaves the previous credential active.

Jira 10.7 requires `JIRA_ACCESS_TOKEN` during static configuration. The token is installed into the Jira REST client as Bearer auth before tool registration; `jira_authenticate` has an empty input schema and only revalidates the configured token with `GET /myself`. Startup also performs the same token revalidation. A failed Jira 10.7 revalidation warns or returns an error, but it does not fall back to Basic Auth, another API version, or a previous token.

`JIRA_MAX_ATTACHMENT_BYTES` is a positive decimal byte count. A missing value defaults to `104857600`. Invalid, non-positive, or overflowing values are static configuration errors. Jira 10.7 attachment upload decodes one JSON-safe base64 payload, rejects oversized decoded content before allocation, sends multipart field `file`, and includes `X-Atlassian-Token: no-check`.

For the current 36-tool roster, every MCP definition with `ReadOnlyHint=false` uses `IdempotentHint=false`. Duplicate mutation calls may change results or repeat side effects, and no live Jira 10.7.4 evidence supports a positive idempotence claim.

The physical legacy package remains in `internal/jira/tools`. The startup service-selection boundary already isolates legacy and 10.7 registration, so relocating stable legacy code would add compatibility risk without changing observable behavior.

## Consequences

MCP clients keep using unversioned tool names. Operators opt into Jira 10.7 with `JIRA_API_VERSION=10.7` and `JIRA_ACCESS_TOKEN`; otherwise legacy Jira behavior remains the default.

The current 36-tool Jira 10.7 roster is local executable truth only. It does not claim live Jira 10.7.4 compatibility, hosted CI proof, or completion of the original 59-name contract. Deferred names must be implemented and accepted before registration.

Selecting `legacy` is a client recovery action only when `JIRA_BASE_URL` points to a separate compatible legacy Jira target and the corresponding legacy credentials are available. It cannot downgrade, restore, or otherwise roll back an already-upgraded Jira server; server recovery remains an operator-owned Jira procedure.
