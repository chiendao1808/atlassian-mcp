# Jira Platform 10.7.x MCP Tools Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `superpowers:subagent-driven-development` (recommended) or `superpowers:executing-plans` to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a Jira Data Center 10.7.x implementation to `atlassian-mcp` while preserving the current legacy Jira implementation, allowing the MCP server to select the Jira contract at startup and expose the same canonical Jira MCP tool names against the selected version.

**Architecture:** Keep shared Jira module/config/HTTP transport concerns centralized, but introduce an explicit Jira API-version boundary. Preserve the current Jira Server 6.4.14 behavior as the legacy implementation and add a dedicated Jira Data Center 10.7.x tool/service implementation. Select exactly one implementation at startup through `JIRA_API_VERSION`; legacy remains the compatibility default until production cutover. Jira 10.7.x uses access-token Bearer authentication, while the legacy implementation keeps the current Basic Auth/session behavior.

**Tech Stack:** Go, Model Context Protocol Go SDK, Jira Data Center REST API v2 (`/rest/api/2`), Jira Data Center 10.7 REST reference `v10007`, Go `net/http`, existing shared result/redaction/transport packages.

**Primary API Source:** `jira-platform-rest-api-10.7(1).md` — target Jira Data Center 10.7.4, compatible with Jira Data Center 10.7.0–10.7.4, REST reference `v10007`.

**Repository Context:**
- `internal/jira/config.go`
- `internal/jira/module.go`
- `internal/jira/client/client.go`
- `internal/jira/tools/register.go`
- `internal/jira/tools/service.go`
- `internal/jira/tools/tools_test.go`
- `internal/auth/credential.go`
- `internal/auth/session_store.go`
- `docs/tools/jira.md`
- `docs/architecture.md`
- `docs/WORKFLOW.md`

**Intended repository destination:** `docs/plans/active/build-jira-platform-10.7-tools.md`

## Global Constraints

- Target Jira Data Center version line: **10.7.0–10.7.4**.
- Validation target before cutover: **Jira Data Center 10.7.4**.
- REST source-of-truth: **Atlassian Jira Data Center REST API `v10007`**.
- Jira Platform namespace remains **`/rest/api/2`**; this is not Jira Cloud API v3/ADF.
- Preserve the existing Jira legacy tool behavior and contracts until an explicit removal/migration is separately approved.
- `JIRA_API_VERSION=legacy` remains the initial/default compatibility mode.
- `JIRA_API_VERSION=10.7` selects the new Jira Data Center 10.7.x implementation.
- Do not register both legacy and 10.7 variants of the same MCP tool name in the same server process.
- Do not create versioned public MCP names such as `jira_v10_get_issue`; callers continue using canonical names such as `jira_get_issue`.
- Jira 10.7 authentication uses Personal Access Token/Bearer authentication.
- Do not hard-code `project.id`, `issuetype.id`, `status.id`, `transition.id`, `priority.id`, `resolution.id`, `customfield_XXXXX`, `versionId`, `componentId`, or `projectRoleId`.
- Runtime metadata discovery is preferred over introducing metadata caching in this implementation.
- Maintain the shared result envelope, redaction policy, response-size limits, TLS behavior, and upstream error mapping conventions already used by the repository.
- Do not introduce retries for ambiguous Jira write operations unless separately specified.
- Split new Jira 10.7 code by functional domain; do not expand the current ~66 KB `service.go` / ~121 KB `tools_test.go` pattern into a larger monolith.
- Every task must leave independently reviewable, testable behavior.
- Final repository gates are `go test ./...` and `go build ./cmd/atlassian-mcp`.

---

## Target File Structure

The implementation should converge on the following ownership boundaries:

```text
internal/jira/
├── config.go                     # common Jira configuration + selected API version
├── config_test.go
├── module.go                     # version selection and selected service wiring
├── module_test.go
│
├── client/
│   ├── client.go                 # shared HTTP request/response transport
│   ├── auth.go                   # request authenticator abstraction
│   ├── auth_test.go
│   └── client_test.go
│
├── legacy/
│   ├── register.go               # legacy tool registration
│   ├── service.go                # existing legacy behavior
│   └── tools_test.go
│
└── v10_7/
    ├── service.go                # shared v10.7 service dependencies
    ├── helpers.go                # common validation/query/read-back helpers
    ├── register.go               # complete v10.7 MCP tool roster
    ├── register_test.go
    │
    ├── issue.go
    ├── issue_test.go
    ├── search.go
    ├── search_test.go
    ├── comment.go
    ├── comment_test.go
    ├── attachment.go
    ├── attachment_test.go
    ├── worklog.go
    ├── worklog_test.go
    ├── watcher_vote.go
    ├── watcher_vote_test.go
    ├── project.go
    ├── project_test.go
    ├── user.go
    ├── user_test.go
    ├── metadata.go
    ├── metadata_test.go
    ├── workflow.go
    └── workflow_test.go

docs/
├── specs/
│   └── jira-platform-rest-api-10.7.md
├── tools/
│   └── jira.md
└── plans/
    └── active/
        └── build-jira-platform-10.7-tools.md
```

If moving the current `internal/jira/tools` package into `internal/jira/legacy` creates an unnecessarily large review, keep the physical legacy package in place and introduce an adapter/interface boundary instead. The observable requirement is version isolation, not directory renaming.

---

## Task Dependency Graph

```text
T01 Contract Matrix
        │
        ▼
T02 Version Config Boundary
        │
        ├───────────────┐
        ▼               ▼
T03 Auth Strategy     T04 Legacy Isolation
        │               │
        └───────┬───────┘
                ▼
        T05 v10.7 Foundation
                │
                ▼
        T06 Core Issue/Search
                │
        ┌───────┼───────────────┐
        ▼       ▼               ▼
 T07 Comment  T08 Attachment  T09 Worklog
        │       │               │
        └───────┼───────────────┘
                ▼
        T10 Watcher/Vote
                │
                ▼
        T11 Metadata Discovery
                │
        ┌───────┼───────────────┐
        ▼       ▼               ▼
 T12 Project  T13 User      T14 Workflow
        │       │               │
        └───────┼───────────────┘
                ▼
        T15 Admin Mutations
                │
                ▼
        T16 Error/Pagination Hardening
                │
                ▼
        T17 Full Docs + Roster Audit
                │
                ▼
        T18 Jira 10.7.4 Integration/UAT
                │
                ▼
        T19 Cutover/Recovery Readiness
```

---

### Task 01: Create the Jira 10.7 Contract and Tool Compatibility Matrix

**Purpose:** Establish one authoritative mapping from the supplied Jira 10.7 API document to MCP capabilities before implementation begins.

**Files:**
- Create: `docs/specs/jira-platform-rest-api-10.7.md`
- Create: `docs/specs/jira-10.7-tool-matrix.md`
- Reference: current legacy Jira docs/specs under `docs/specs/`
- Reference: `docs/tools/jira.md`

**Consumes:**
- Supplied `jira-platform-rest-api-10.7(1).md`.
- Existing Jira legacy roster in `internal/jira/tools/register.go`.

**Produces:**
- A source-controlled copy of the 10.7 Platform REST reference.
- A row-by-row implementation matrix used by Tasks 06–17.

**Matrix columns:**

```text
Domain
API operation
HTTP method
REST path
Canonical MCP tool
Legacy MCP tool
Classification
Request delta
Response delta
Authentication delta
Required MCP annotation
Implementation task
Validation status
```

**Allowed classifications:**

```text
EXISTING_COMPATIBLE
EXISTING_CHANGED
NEW_10_7
COLLAPSED_REPRESENTATION
DUPLICATE_OPERATION
LEGACY_ONLY_REQUIRES_V10007_CHECK
OUT_OF_SCOPE
```

**Required normalization decisions:**
- `GET /search` and `POST /search` map to one canonical `jira_search_issues`; MCP uses POST.
- Search-with-changelog is not a separate MCP tool; it is `jira_search_issues` with `expand=["changelog"]`.
- Workflow metadata duplicate entries for issue transitions/project statuses map to their existing canonical domain tools.
- Paged project versions are the canonical MCP representation; do not expose separate paged and unpaged MCP tools without a later requirement.
- Existing issue-link/component operations that are not covered by the supplied Platform 10.7 document remain legacy-only until explicitly verified against Atlassian `v10007`.

- [ ] Copy the supplied 10.7 API reference into `docs/specs/jira-platform-rest-api-10.7.md` without changing the API contract.
- [ ] Enumerate every API row from the supplied reference.
- [ ] Enumerate every current Jira MCP definition from `internal/jira/tools/register.go`.
- [ ] Map each API operation to exactly one matrix classification.
- [ ] Record all request/response/auth differences for existing tools.
- [ ] Confirm every new implementation task below references one or more matrix rows.
- [ ] Review the matrix for unmapped operations and duplicate MCP names.
- [ ] Commit the source reference and compatibility matrix.

**Acceptance Criteria:**
- Every Jira Platform 10.7 API row is classified.
- Every existing Jira MCP tool is classified.
- No canonical MCP name has two active 10.7 implementations.
- Legacy-only operations are explicitly visible rather than silently dropped.

---

### Task 02: Add the Jira API Version Configuration Boundary

**Purpose:** Allow startup-time selection of the legacy or Jira 10.7 implementation without changing public MCP tool names.

**Files:**
- Modify: `internal/jira/config.go`
- Modify: `internal/jira/config_test.go`
- Modify: `internal/jira/module.go`
- Modify: `internal/jira/module_test.go`
- Modify later documentation references in `docs/architecture.md`

**Produces:**

```go
type APIVersion string

const (
    APIVersionLegacy APIVersion = "legacy"
    APIVersion10_7   APIVersion = "10.7"
)

type Config struct {
    BaseURL    *url.URL
    CAFile     string
    APIVersion APIVersion
}
```

Configuration contract:

```text
JIRA_API_VERSION unset   -> legacy
JIRA_API_VERSION=legacy  -> legacy
JIRA_API_VERSION=10.7    -> Jira Data Center 10.7.x
other value               -> static configuration error
```

- [ ] Add failing config tests for unset/default, `legacy`, `10.7`, and unsupported values.
- [ ] Run focused config tests and verify the new cases fail before implementation.
- [ ] Add `APIVersion` parsing to `LoadConfig`.
- [ ] Preserve existing `JIRA_BASE_URL` and `JIRA_CA_FILE` validation exactly.
- [ ] Add module tests proving exactly one Jira implementation is selected for each supported version.
- [ ] Run `go test ./internal/jira/...`.
- [ ] Commit the version configuration boundary.

**Acceptance Criteria:**
- Existing environments with no `JIRA_API_VERSION` still select legacy behavior.
- `10.7` can be selected explicitly.
- Unsupported version values fail module static validation.
- Version selection does not alter Confluence or Bitbucket configuration.

---

### Task 03: Generalize Jira Request Authentication for Basic and Bearer Modes

**Purpose:** Remove Basic Auth from the low-level Jira HTTP path so legacy and Jira 10.7 can share transport without sharing authentication semantics.

**Files:**
- Create: `internal/jira/client/auth.go`
- Create: `internal/jira/client/auth_test.go`
- Modify: `internal/jira/client/client.go`
- Modify: `internal/jira/client/client_test.go`
- Avoid changing shared `internal/auth/credential.go` semantics unless required by an independently reviewed compatibility decision.

**Interfaces:**

```go
type RequestAuthenticator interface {
    Apply(*http.Request)
}

type BasicAuthenticator struct {
    Username string
    Password string
}

type BearerAuthenticator struct {
    Token string
}
```

Client entry points must accept or own a `RequestAuthenticator` instead of calling `req.SetBasicAuth(...)` unconditionally.

**Expected headers:**

```text
legacy:
Authorization: Basic <base64(username:password)>

10.7:
Authorization: Bearer <access-token>
Accept: application/json
Content-Type: application/json        # only when JSON body exists
```

- [ ] Add failing unit tests that assert exact Authorization headers for Basic and Bearer strategies.
- [ ] Add a test proving the bearer token is not placed in URLs, result envelopes, or error details.
- [ ] Implement `RequestAuthenticator`, `BasicAuthenticator`, and `BearerAuthenticator`.
- [ ] Refactor the shared Jira client request path to apply the provided authenticator.
- [ ] Keep existing response-size limiting, 204 handling, redaction/error mapping, multipart handling, and no-retry behavior intact.
- [ ] Run `go test ./internal/jira/client/...`.
- [ ] Commit shared Jira auth strategy support.

**Acceptance Criteria:**
- Basic Auth behavior remains byte-equivalent at the HTTP header level for legacy calls.
- Jira 10.7 requests can use a Bearer access token without storing it in `auth.Credential`.
- No authentication secret is surfaced in errors or MCP output.

---

### Task 04: Isolate the Existing Jira Legacy Implementation

**Purpose:** Freeze the existing Jira behavior behind a stable legacy service/registration boundary before adding the new implementation.

**Files:**
- Preferred create/move: `internal/jira/legacy/*`
- Or minimally adapt existing: `internal/jira/tools/*`
- Modify: `internal/jira/module.go`
- Test: legacy tool roster and request contract tests.

**Interface required by module wiring:**

```go
type ToolService interface {
    Register(*mcp.Server)
}
```

If `AutoAuthenticate` must remain version-specific, expose it through a separate optional interface rather than adding 10.7-specific policy to the legacy service.

- [ ] Add a characterization test that records the complete current legacy Jira MCP tool-name roster.
- [ ] Add/retain focused tests for current legacy Basic Auth startup/authentication behavior.
- [ ] Introduce the smallest package/interface boundary that lets `module.go` select legacy without depending on future `v10_7` concrete types.
- [ ] Do not change legacy tool names, schemas, annotations, request shapes, response envelopes, or authentication behavior in this task.
- [ ] Run all Jira legacy tests.
- [ ] Commit legacy isolation.

**Acceptance Criteria:**
- Legacy mode produces the same public Jira tool roster as before.
- Legacy tests pass without accepting Jira 10.7 behavior changes.
- Future v10.7 code can be added without editing legacy handler bodies.

---

### Task 05: Create the Jira 10.7 Service Foundation and Registration Skeleton

**Purpose:** Establish the independent Jira 10.7 service package, access-token configuration, common helpers, and registration mechanism before domain tools are ported.

**Files:**
- Create: `internal/jira/v10_7/service.go`
- Create: `internal/jira/v10_7/helpers.go`
- Create: `internal/jira/v10_7/register.go`
- Create: `internal/jira/v10_7/register_test.go`
- Modify: `internal/jira/config.go`
- Modify: `internal/jira/module.go`

**Jira 10.7 configuration:**

```text
JIRA_BASE_URL=https://jira.example.com
JIRA_API_VERSION=10.7
JIRA_ACCESS_TOKEN=<access-token>
```

`JIRA_ACCESS_TOKEN` is required only when the selected version is `10.7`; do not make it a global requirement for legacy mode.

**Service foundation should own/reuse:**
- shared Jira HTTP client;
- Bearer authenticator;
- path-segment validation;
- query-building helpers;
- result envelope wrapping;
- response redaction;
- helpers for 200/201/204 success forms.

- [ ] Add failing configuration/module tests for missing `JIRA_ACCESS_TOKEN` in `10.7` mode and ignored access-token requirement in legacy mode.
- [ ] Add an initially small v10.7 registration test proving the package can register tools independently of legacy.
- [ ] Implement v10.7 service construction with Bearer auth.
- [ ] Wire `module.go` to instantiate `v10_7.Service` only for `JIRA_API_VERSION=10.7`.
- [ ] Verify no v10.7 tool is registered in legacy mode and no legacy tool is registered in 10.7 mode.
- [ ] Run `go test ./internal/jira/...`.
- [ ] Commit the v10.7 foundation.

**Acceptance Criteria:**
- Version selection and access-token validation happen at startup.
- v10.7 code has no dependency on legacy service concrete types.
- Shared transport remains reusable.

---

### Task 06: Implement Jira 10.7 Core Issue and JQL Search Tools

**Purpose:** Deliver a usable Jira 10.7 baseline by porting the highest-value issue/search operations and adding new issue metadata/archive operations.

**Files:**
- Create: `internal/jira/v10_7/issue.go`
- Create: `internal/jira/v10_7/issue_test.go`
- Create: `internal/jira/v10_7/search.go`
- Create: `internal/jira/v10_7/search_test.go`
- Modify: `internal/jira/v10_7/register.go`
- Modify: `internal/jira/v10_7/register_test.go`

**Canonical tools:**

```text
jira_get_issue
jira_create_issue
jira_bulk_create_issues
jira_update_issue_fields
jira_delete_issue
jira_assign_issue
jira_archive_issue
jira_restore_issue
jira_get_issue_editmeta
jira_get_create_issue_types
jira_get_create_fields
jira_list_issue_transitions
jira_transition_issue
jira_search_issues
```

**Required REST mappings:**

```text
POST   /issue
POST   /issue/bulk
GET    /issue/{issueIdOrKey}
PUT    /issue/{issueIdOrKey}
DELETE /issue/{issueIdOrKey}
PUT    /issue/{issueIdOrKey}/assignee
PUT    /issue/{issueIdOrKey}/archive
PUT    /issue/{issueIdOrKey}/restore
GET    /issue/{issueIdOrKey}/editmeta
GET    /issue/createmeta/{projectIdOrKey}/issuetypes
GET    /issue/createmeta/{projectIdOrKey}/issuetypes/{issueTypeId}
GET    /issue/{issueIdOrKey}/transitions
POST   /issue/{issueIdOrKey}/transitions
POST   /search
```

**Search contract:**
- MCP exposes POST search only.
- Support `jql`, `startAt`, `maxResults`, `fields`, `expand`, `validateQuery`.
- Changelog search is `expand=["changelog"]`, not a separate tool.

**Dynamic fields rule:**
- Keep `fields`/`update` as native JSON-compatible maps where Jira schema is project/config dependent.
- Do not hard-code required custom fields.
- Provide discovery tools (`createmeta`, `editmeta`) before requiring callers to build dynamic issue payloads.

- [ ] Write failing request-contract tests for every tool above.
- [ ] Assert exact method/path/query/body and Bearer header.
- [ ] Assert 204 operations return successful mutation envelopes without attempting JSON unmarshal.
- [ ] Implement read-only issue metadata helpers and search.
- [ ] Implement issue writes with MCP safety annotations matching destructive/additive semantics.
- [ ] Add schema/registration tests for all Task 06 tools.
- [ ] Run focused `v10_7` issue/search tests.
- [ ] Commit core issue/search support.

**Acceptance Criteria:**
- Core issue CRUD, transitions, archive/restore, create/edit metadata, and JQL search are functional under v10.7 mode.
- Search-with-changelog works through `expand`.
- No issue/project/transition IDs are hard-coded.

---

### Task 07: Implement Jira 10.7 Comment Tools

**Files:**
- Create: `internal/jira/v10_7/comment.go`
- Create: `internal/jira/v10_7/comment_test.go`
- Modify: `internal/jira/v10_7/register.go`

**Tools:**

```text
jira_list_issue_comments
jira_add_issue_comment
jira_get_issue_comment
jira_update_issue_comment
jira_delete_issue_comment
```

**REST mappings:**

```text
GET    /issue/{issueIdOrKey}/comment
POST   /issue/{issueIdOrKey}/comment
GET    /issue/{issueIdOrKey}/comment/{id}
PUT    /issue/{issueIdOrKey}/comment/{id}
DELETE /issue/{issueIdOrKey}/comment/{id}
```

- [ ] Add tests for pagination/order/expand on list.
- [ ] Add tests for body + optional visibility on create/update.
- [ ] Add path validation tests for both issue key and comment ID.
- [ ] Add 200/201/204 response-shape tests.
- [ ] Implement handlers and registration.
- [ ] Run comment tests.
- [ ] Commit comment support.

**Acceptance Criteria:**
- All five documented comment operations are represented.
- Visibility and server-managed fields are not incorrectly synthesized.

---

### Task 08: Implement Jira 10.7 Attachment Tools

**Files:**
- Create: `internal/jira/v10_7/attachment.go`
- Create: `internal/jira/v10_7/attachment_test.go`
- Modify: `internal/jira/v10_7/register.go`
- Reuse/adjust: `internal/jira/client/client.go` multipart primitive only if required.

**Tools:**

```text
jira_get_attachment_capabilities
jira_add_issue_attachment
jira_get_attachment
jira_delete_issue_attachment
```

**REST mappings:**

```text
GET    /attachment/meta
POST   /issue/{issueIdOrKey}/attachments
GET    /attachment/{id}
DELETE /attachment/{id}
```

Upload requirements:

```text
Content-Type: multipart/form-data
X-Atlassian-Token: no-check
multipart field name: file
```

MCP JSON input can continue representing file content as base64 unless a separately approved binary-resource design is introduced.

- [ ] Add multipart request tests that inspect field name, filename, content, and `X-Atlassian-Token`.
- [ ] Add capability/get/delete request-contract tests.
- [ ] Implement attachment handlers.
- [ ] Verify upload-limit metadata is passed through rather than enforced with a conflicting hard-coded MCP limit.
- [ ] Run attachment tests.
- [ ] Commit attachment support.

**Acceptance Criteria:**
- Attachment metadata, upload, get, and delete match Jira 10.7 request shapes.
- Multipart upload never sends JSON `Content-Type`.

---

### Task 09: Implement Jira 10.7 Worklog Tools

**Files:**
- Create: `internal/jira/v10_7/worklog.go`
- Create: `internal/jira/v10_7/worklog_test.go`
- Modify: `internal/jira/v10_7/register.go`

**Tools:**

```text
jira_list_issue_worklogs
jira_add_issue_worklog
jira_get_issue_worklog
jira_update_issue_worklog
jira_delete_issue_worklog
```

**REST mappings:**

```text
GET    /issue/{issueIdOrKey}/worklog
POST   /issue/{issueIdOrKey}/worklog
GET    /issue/{issueIdOrKey}/worklog/{id}
PUT    /issue/{issueIdOrKey}/worklog/{id}
DELETE /issue/{issueIdOrKey}/worklog/{id}
```

Support documented estimate query parameters:

```text
adjustEstimate
newEstimate
reduceBy
increaseBy
```

Do not invent cross-field rules beyond the Jira 10.7 API contract; validate only clearly invalid local inputs and pass Jira policy validation upstream.

- [ ] Add exact body/query tests for add/update/delete.
- [ ] Test both `timeSpent` and `timeSpentSeconds` representations if both are exposed by the MCP input.
- [ ] Add 201/200/204 success tests.
- [ ] Implement handlers.
- [ ] Run worklog tests.
- [ ] Commit worklog support.

---

### Task 10: Implement Jira 10.7 Watcher and Vote Tools

**Files:**
- Create: `internal/jira/v10_7/watcher_vote.go`
- Create: `internal/jira/v10_7/watcher_vote_test.go`
- Modify: `internal/jira/v10_7/register.go`

**Tools:**

```text
jira_get_issue_watchers
jira_add_issue_watcher
jira_remove_issue_watcher
jira_get_issue_votes
jira_vote_issue
jira_unvote_issue
```

**Important wire shapes:**
- Add watcher supports Jira's username representation; preserve the exact v10007-compatible body/query form selected in the compatibility matrix.
- Remove watcher uses the documented `userName`/compatibility parameter decision captured by Task 01.
- Vote/unvote are bodyless writes returning 204.

- [ ] Add request-contract tests for watcher body/query serialization.
- [ ] Add watcher permission/redaction response tests.
- [ ] Add get-votes request/response test.
- [ ] Add vote/unvote 204 tests.
- [ ] Implement handlers and registration.
- [ ] Run watcher/vote tests.
- [ ] Commit watcher/vote support.

---

### Task 11: Implement Jira 10.7 Field and Issue Metadata Discovery

**Purpose:** Give agents enough runtime discovery capability to build safe dynamic Jira requests without hard-coded environment IDs.

**Files:**
- Create: `internal/jira/v10_7/metadata.go`
- Create: `internal/jira/v10_7/metadata_test.go`
- Modify: `internal/jira/v10_7/register.go`

**Tools:**

```text
jira_get_fields
jira_create_custom_field
jira_get_issue_types
jira_get_priorities
jira_get_statuses
jira_get_resolutions
```

**REST mappings:**

```text
GET  /field
POST /field
GET  /issuetype
GET  /priority
GET  /status
GET  /resolution
```

- [ ] Add request/response contract tests for each metadata endpoint.
- [ ] Ensure metadata arrays/maps are returned as Jira supplies them; do not normalize away IDs or schema fields.
- [ ] Mark `jira_create_custom_field` as a high-risk/admin write.
- [ ] Do not add metadata caching.
- [ ] Implement handlers and registration.
- [ ] Run metadata tests.
- [ ] Commit metadata discovery support.

**Acceptance Criteria:**
- Agents can discover field IDs, issue-type IDs, priorities, statuses, and resolutions at runtime.
- No environment-specific IDs are compiled into the MCP server.

---

### Task 12: Implement Jira 10.7 Project Read and Role Tools

**Files:**
- Create: `internal/jira/v10_7/project.go`
- Create: `internal/jira/v10_7/project_test.go`
- Modify: `internal/jira/v10_7/register.go`

**Read/role tools:**

```text
jira_list_projects
jira_get_project
jira_list_project_components
jira_list_project_versions
jira_get_project_statuses
jira_get_project_roles
jira_get_project_role
jira_add_project_role_actors
jira_remove_project_role_actor
```

**Canonical version endpoint:**

```text
GET /project/{projectIdOrKey}/version
```

Expose pagination parameters:

```text
startAt
maxResults
orderBy
expand
```

Do not add a second MCP tool solely for `/project/{projectIdOrKey}/versions` unless the compatibility matrix identifies a required semantic not representable by the paged operation.

- [ ] Add request-contract tests for project list/get/components/versions/statuses/roles.
- [ ] Add tests for adding role actors with user/group arrays.
- [ ] Add tests for removing either one user or one group through query parameters.
- [ ] Implement read and role handlers.
- [ ] Run project tests.
- [ ] Commit project read/role support.

---

### Task 13: Implement Jira 10.7 User Read and Discovery Tools

**Files:**
- Create: `internal/jira/v10_7/user.go`
- Create: `internal/jira/v10_7/user_test.go`
- Modify: `internal/jira/v10_7/register.go`

**Tools:**

```text
jira_get_current_user
jira_get_user
jira_search_users
jira_pick_users
jira_find_assignable_users
```

**REST mappings:**

```text
GET /myself
GET /user
GET /user/search
GET /user/picker
GET /user/assignable/search
```

- [ ] Add username/key conditional-selector tests for `jira_get_user`.
- [ ] Add pagination and active/inactive filter tests for user search.
- [ ] Add picker query/exclude/showAvatar tests.
- [ ] Add assignable-user issue/project-context tests.
- [ ] Implement handlers.
- [ ] Verify user responses are processed through existing redaction policy.
- [ ] Run user tests.
- [ ] Commit user discovery support.

---

### Task 14: Implement Jira 10.7 Workflow Metadata Tool

**Files:**
- Create: `internal/jira/v10_7/workflow.go`
- Create: `internal/jira/v10_7/workflow_test.go`
- Modify: `internal/jira/v10_7/register.go`

**Tool:**

```text
jira_get_workflows
```

**REST mapping:**

```text
GET /workflow
```

Optional query:

```text
workflowName
```

Do not duplicate:
- issue transition listing;
- project status listing.

Those remain owned by the issue/project domain tools.

- [ ] Add request-contract tests for unfiltered and workflowName-filtered reads.
- [ ] Implement handler and read-only annotation.
- [ ] Run workflow tests.
- [ ] Commit workflow metadata support.

---

### Task 15: Implement Jira 10.7 High-Risk Administrative Mutations

**Purpose:** Add destructive/admin capabilities only after the read/discovery surface is stable.

**Files:**
- Extend: `internal/jira/v10_7/project.go`
- Extend: `internal/jira/v10_7/project_test.go`
- Extend: `internal/jira/v10_7/user.go`
- Extend: `internal/jira/v10_7/user_test.go`
- Extend: `internal/jira/v10_7/metadata.go`
- Extend: `internal/jira/v10_7/metadata_test.go`
- Modify: `internal/jira/v10_7/register.go`

**Tools:**

```text
jira_create_project
jira_update_project
jira_delete_project

jira_create_user
jira_delete_user

jira_create_custom_field     # if not landed as part of Task 11
```

- [ ] Add MCP annotation tests proving destructive/admin operations are not marked read-only.
- [ ] Add exact create/update project body tests using only caller-supplied values.
- [ ] Add project delete 204 test.
- [ ] Add create/delete user tests, including username/key selector behavior for deletion.
- [ ] Add custom-field create tests for `name`, `description`, `type`, `searcherKey`, and supported context fields from the source contract.
- [ ] Ensure server-generated/read-only fields are not sent automatically.
- [ ] Run focused admin mutation tests.
- [ ] Commit administrative mutations.

**Acceptance Criteria:**
- Admin writes are explicit, annotated, and never triggered by read tools.
- Jira remains the final authority for permissions and configuration-dependent validation.

---

### Task 16: Harden Jira 10.7 Error Mapping, Pagination, and Common Response Semantics

**Files:**
- Modify: `internal/jira/client/client.go`
- Modify: `internal/jira/client/client_test.go`
- Modify: `internal/jira/v10_7/helpers.go`
- Add focused helper tests in the relevant v10.7 package.

**Error contract to preserve:**

```text
400 -> VALIDATION_ERROR
401 -> UPSTREAM_AUTHENTICATION_FAILED
403 -> UPSTREAM_PERMISSION_DENIED
404 -> UPSTREAM_NOT_FOUND
409 -> UPSTREAM_CONFLICT
429 -> UPSTREAM_RATE_LIMITED
5xx -> UPSTREAM_SERVER_ERROR
```

Preserve Jira error detail when safely redacted:

```json
{
  "errorMessages": ["..."],
  "errors": {
    "field": "message"
  }
}
```

Do not rewrite Jira 404 into an absolute "resource does not exist" message because Jira may hide resources due to permissions.

**Pagination contract:**
- Support Jira page fields without assuming all are present.
- Collection may be `values`, `issues`, `comments`, or `worklogs`.
- If helper-driven iteration is implemented, advance `startAt` by the number of items actually returned, not blindly by requested `maxResults`.
- Do not auto-fetch all pages unless a specific MCP tool contract requires it; bounded explicit pagination remains the default.

- [ ] Add/retain tests for every mapped HTTP status.
- [ ] Add test for non-JSON upstream error.
- [ ] Add test for response body exceeding `ATLASSIAN_MAX_RESPONSE_BYTES`.
- [ ] Add representative pagination tests for `values`, `issues`, `comments`, and `worklogs`.
- [ ] Harden helpers without changing legacy behavior.
- [ ] Run Jira client + v10.7 tests.
- [ ] Commit error/pagination hardening.

---

### Task 17: Complete the Jira 10.7 Tool Roster, Documentation, and Compatibility Audit

**Files:**
- Modify: `internal/jira/v10_7/register.go`
- Modify: `internal/jira/v10_7/register_test.go`
- Modify: `docs/tools/jira.md`
- Modify: `docs/architecture.md`
- Modify: `docs/specs/jira-10.7-tool-matrix.md`

**Roster audit requirements:**
- Every matrix row is one of:
  - implemented;
  - intentionally collapsed into another canonical tool;
  - duplicate representation;
  - legacy-only pending v10007 verification;
  - explicit out-of-scope.
- No silent omissions.
- No duplicate MCP names.
- Every registered tool has an OutputSchema and security annotations.

**Documentation must explain:**

```text
JIRA_API_VERSION
legacy authentication/config
10.7 access-token authentication/config
tool compatibility/cutover behavior
10.7-only tools
legacy-only tools
dynamic metadata discovery guidance
Jira 10.7.0–10.7.4 support statement
```

- [ ] Add a test for the exact final v10.7 tool roster.
- [ ] Add a test preventing duplicate tool names.
- [ ] Add a test asserting annotations for every tool.
- [ ] Update the compatibility matrix implementation/validation status.
- [ ] Update `docs/tools/jira.md` with 10.7 tool contracts.
- [ ] Update `docs/architecture.md` with the version-selection/auth boundary.
- [ ] Run documentation consistency review against registered names.
- [ ] Commit roster/docs audit.

**Acceptance Criteria:**
- The expected canonical Jira Platform 10.7 capability set is fully accounted for.
- Documentation matches executable registration, not an aspirational list.

---

### Task 18: Verify Legacy Regression and Jira 10.7.4 Integration Behavior

**Purpose:** Prove both compatibility modes before production cutover.

**Local repository proof:**

```bash
go test ./...
go build ./cmd/atlassian-mcp
```

**Jira 10.7.4 UAT prerequisites:**
- disposable/non-production Jira project;
- Access token with known permission scope;
- test users/groups;
- test workflow with at least two transitions;
- attachment enabled;
- time tracking enabled where worklog tests require it.

**Minimum 10.7.4 smoke matrix:**

```text
Authentication/current user
Get/search issue
Create/update/delete issue
Archive/restore issue
Create/edit metadata discovery
Transition list + execute
Comment CRUD
Attachment meta/upload/get/delete
Worklog CRUD
Watcher add/remove
Vote/unvote
Project list/get/components/versions/statuses
Project roles read/add/remove actor
User get/search/picker/assignable
Field/issue metadata reads
Workflow read
Selected admin mutation in disposable environment
```

**For every smoke call capture:**

```text
tool name
input
HTTP method/path
HTTP status
MCP success/error
sanitized response evidence
cleanup action
```

- [ ] Run `go test ./...`.
- [ ] Run `go build ./cmd/atlassian-mcp`.
- [ ] Run a legacy-mode regression smoke test against the current supported legacy environment when available.
- [ ] Run the Jira 10.7.4 smoke matrix.
- [ ] Record any API-document-vs-server discrepancy in `docs/specs/jira-10.7-tool-matrix.md`.
- [ ] Fix contract mismatches only with direct v10007/10.7.4 evidence.
- [ ] Repeat focused tests after fixes.
- [ ] Re-run repository-wide tests/build.
- [ ] Commit verified compatibility corrections.

**Acceptance Criteria:**
- All repository tests/build pass.
- Legacy mode remains operational.
- Core and administrative Jira 10.7.4 flows have observable evidence.
- Any unverified tool is explicitly marked rather than assumed complete.

---

### Task 19: Prepare Production Cutover and Recovery

**Purpose:** Make the Jira upgrade switch a configuration operation rather than a new code deployment.

**Expected pre-cutover runtime configuration:**

```text
JIRA_BASE_URL=<current-jira>
JIRA_API_VERSION=legacy
JIRA_USERNAME=<legacy-user>
JIRA_PASSWORD=<legacy-password>
```

**Expected post-upgrade runtime configuration:**

```text
JIRA_BASE_URL=<jira-10.7-url>
JIRA_API_VERSION=10.7
JIRA_ACCESS_TOKEN=<jira-10.7-access-token>
```

**Cutover checks:**
- server starts without static Jira configuration error;
- final v10.7 roster is visible;
- `jira_get_current_user` succeeds;
- `jira_get_issue` succeeds on a known issue;
- one safe read-only search succeeds;
- one approved non-destructive/additive test write succeeds in the test project;
- no Basic Auth credentials are required in 10.7 mode.

**Recovery procedure:**
- If infrastructure still provides the legacy Jira target during the rollback window, restore legacy `JIRA_BASE_URL`, set `JIRA_API_VERSION=legacy`, restore legacy credentials, and restart the MCP process.
- If Jira itself has already been irreversibly upgraded and no legacy target exists, do not claim `JIRA_API_VERSION=legacy` is a server rollback mechanism; it only selects the legacy client contract.

- [ ] Add cutover configuration examples to operational documentation.
- [ ] Document access-token provisioning/rotation ownership without storing token values in repository files.
- [ ] Document the difference between MCP client rollback and Jira server rollback.
- [ ] Perform final configuration-only cutover rehearsal.
- [ ] Record the verified result in this execution plan.
- [ ] After successful production verification, move the execution plan from `docs/plans/active/` to `docs/plans/completed/`.

**Acceptance Criteria:**
- Production Jira version switching requires no MCP tool-name changes.
- Secrets are external configuration only.
- Recovery limitations are explicit.

---

## Legacy-Only / Verification Queue

The current repository contains Jira operations that are not covered by the supplied Jira Platform 10.7 document. Do not silently port them into v10.7.

Initial queue:

```text
jira_create_issue_link

jira_create_component
jira_get_component
jira_update_component
jira_delete_component
jira_get_component_issue_count
```

For each queued tool:

- [ ] Verify the exact operation exists in Atlassian Jira Data Center REST `v10007`.
- [ ] Verify method, path, query/body schema, response schema, authentication, permissions, and status codes.
- [ ] If verified and required, create a separate tracked task/plan to add it to v10.7.
- [ ] If not verified, keep it legacy-only and document that status.

---

## Per-Tool Definition of Done

Every Jira 10.7 MCP tool must satisfy all applicable checks below:

- [ ] Tool name is canonical and unique.
- [ ] Correct `ReadOnlyHint`.
- [ ] Correct `DestructiveHint`.
- [ ] Correct `IdempotentHint` where semantics are clear.
- [ ] `OpenWorldHint` follows repository convention.
- [ ] Input schema identifies required vs optional fields.
- [ ] Path segments are validated before network calls.
- [ ] Conditional selector rules are validated when the source contract makes them explicit.
- [ ] HTTP method is exact.
- [ ] REST path is exact.
- [ ] Query encoding is exact.
- [ ] JSON body is exact.
- [ ] Multipart body/header behavior is exact where applicable.
- [ ] `Authorization: Bearer <access-token>` is applied in 10.7 mode.
- [ ] No secret appears in response/error/log test fixtures.
- [ ] 200 response is handled.
- [ ] 201 response is handled where applicable.
- [ ] 204 response is handled without JSON decoding.
- [ ] 400 error mapping is tested.
- [ ] 401 error mapping is tested where applicable.
- [ ] 403 error mapping is tested where applicable.
- [ ] 404 error mapping is tested where applicable.
- [ ] 409 error mapping is tested where applicable.
- [ ] 5xx error mapping is tested.
- [ ] Response data passes through repository redaction.
- [ ] Response-size limit behavior is inherited from the shared client.
- [ ] Documentation entry matches actual handler behavior.
- [ ] Compatibility-matrix row is updated to `VERIFIED` after executable proof.

---

## Milestone Tracking

### Milestone A — Versioned Foundation

- [ ] T01 Contract Matrix
- [ ] T02 Version Config Boundary
- [ ] T03 Auth Strategy
- [ ] T04 Legacy Isolation
- [ ] T05 v10.7 Foundation

**Exit condition:** Server can start in either legacy or 10.7 mode with the correct authentication strategy and isolated registration path.

### Milestone B — Jira 10.7 Core Usable

- [ ] T06 Core Issue/Search
- [ ] T07 Comment
- [ ] T08 Attachment
- [ ] T09 Worklog
- [ ] T10 Watcher/Vote

**Exit condition:** Normal issue-management workflows can run against Jira 10.7.

### Milestone C — Discovery and Administration Complete

- [ ] T11 Metadata Discovery
- [ ] T12 Project
- [ ] T13 User
- [ ] T14 Workflow
- [ ] T15 Admin Mutations

**Exit condition:** Platform 10.7 API coverage is functionally complete for the supplied source document.

### Milestone D — Release Ready

- [ ] T16 Error/Pagination Hardening
- [ ] T17 Roster/Docs Audit
- [ ] T18 Jira 10.7.4 Integration/UAT
- [ ] T19 Cutover/Recovery

**Exit condition:** Both compatibility modes are verified and production cutover is configuration-only.

---

## Final Definition of Done

The Jira Platform 10.7.x implementation is complete only when all of the following are true:

- [ ] `JIRA_API_VERSION=legacy` preserves the existing Jira legacy contract.
- [ ] `JIRA_API_VERSION=10.7` selects only the Jira 10.7 implementation.
- [ ] Jira 10.7 uses access-token Bearer authentication.
- [ ] Canonical MCP tool names do not contain version suffixes.
- [ ] Every supplied Jira Platform 10.7 API operation is accounted for in the compatibility matrix.
- [ ] Collapsed REST representations are documented.
- [ ] Legacy-only operations are explicitly documented.
- [ ] Runtime discovery exists for dynamic field/issue metadata.
- [ ] Environment-specific IDs are not hard-coded.
- [ ] All v10.7 tool request-contract tests pass.
- [ ] All legacy regression tests pass.
- [ ] `go test ./...` passes.
- [ ] `go build ./cmd/atlassian-mcp` passes.
- [ ] Jira Data Center 10.7.4 UAT/smoke verification passes for the supported tool set.
- [ ] `docs/tools/jira.md`, `docs/architecture.md`, and the compatibility matrix match executable behavior.
- [ ] Cutover and recovery procedures have been verified.
- [ ] The completed execution plan records final evidence and is moved to `docs/plans/completed/`.
