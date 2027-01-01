# Jira Platform 10.7.x MCP Tools Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `superpowers:subagent-driven-development` (recommended) or `superpowers:executing-plans` to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a Jira Data Center 10.7.x implementation selected at startup by `JIRA_API_VERSION`, authenticated only with `JIRA_ACCESS_TOKEN`, and make both installers configure the selected Jira mode without weakening the complete legacy Jira contract.

**Architecture:** Keep `internal/jira/tools` as the unchanged physical legacy implementation and add a separate `internal/jira/v10_7` service. Extend the shared Jira client behind a request-authentication seam while preserving every current credential-taking public method and caller; `internal/jira/module.go` selects and registers exactly one service. The Bash and PowerShell installers expose the same mode switch and secret-name indirection, emit only mode-appropriate Jira credentials, and configure the canonical runtime key `JIRA_ACCESS_TOKEN` for 10.7.

**Tech Stack:** Go 1.25, `net/http`, `mime/multipart`, `httptest`, `github.com/modelcontextprotocol/go-sdk` v1.6.1, Jira Data Center REST API v2, existing `internal/result`, `internal/observability`, and `internal/transport` packages.

**Spec:** `docs/specs/build-jira-platform-10.7-tools.md`; authoritative external technical contract: `C:\Users\leope\Downloads\jira-platform-rest-api-10.7.md` (Jira Data Center 10.7.4, SHA-256 `4a9ee836afb70742bb586fdcec1ce9fe2e77e9c687a7050ec9ddd1bbd16156dd`, observed 2026-08-21).

## Global Constraints

- Support the Jira Data Center `10.7.x` release line; exact REST paths, parameters, bodies, status codes, and headers are based on the supplied Jira Data Center `10.7.4` contract.
- Preserve all 30 current legacy Jira tools and their existing Basic Auth/session behavior when `JIRA_API_VERSION` is unset or `legacy`; legacy may use optional `JIRA_USERNAME` plus `JIRA_PASSWORD` but never reads or retains an access token.
- `JIRA_API_VERSION=10.7` registers only the v10.7 roster and requires a non-blank `JIRA_ACCESS_TOKEN` during static configuration validation; it never reads or emits `JIRA_USERNAME` or `JIRA_PASSWORD`.
- Any other non-blank `JIRA_API_VERSION` is a static configuration error; it must not silently fall back.
- `JIRA_PAT` is retired and unsupported: runtime configuration and installers must not read it, copy it, or use it as a fallback when `JIRA_ACCESS_TOKEN` is absent.
- In v10.7 mode, startup automatically validates the configured access token with `GET /rest/api/2/myself`; `jira_authenticate` has an empty input schema and only revalidates/reports sanitized status.
- No v10.7 MCP input, output, error detail, log line, test fixture, or documentation example may contain the configured access token.
- Bash exposes `--jira-api-version` and `--jira-access-token-env`; PowerShell exposes `-JiraApiVersion` and `-JiraAccessTokenEnv`. Their defaults are respectively `legacy` and `JIRA_ACCESS_TOKEN`, and both version parameters accept only the exact lowercase literal `legacy` or exact value `10.7`.
- Installer output always includes canonical `JIRA_API_VERSION`. Legacy keeps optional username/password-env behavior and emits no access-token key; 10.7 requires the selected access-token environment variable and emits canonical `JIRA_ACCESS_TOKEN` without legacy credential keys.
- Legacy Jira request methods continue accepting `auth.Credential`; existing legacy callers and Basic Auth semantics remain source-compatible.
- The future v10.7 project-administration mutation scope is exactly `jira_create_project`, `jira_update_project`, and `jira_delete_project`; all three are deferred in T15 and unregistered in this rollout. `jira_create_user` and `jira_delete_user` are out of scope.
- `jira_create_custom_field` remains part of Task 11 metadata coverage and is not moved into Task 15.
- In v10.7, multipart upload sends `X-Atlassian-Token: no-check`; legacy retains its tested `X-Atlassian-Token: nocheck` value.
- In v10.7, omit `jira_create_issue_link`, `jira_create_component`, `jira_get_component`, `jira_update_component`, `jira_delete_component`, and `jira_get_component_issue_count`; retain `jira_list_project_components`.
- Keep canonical, unversioned MCP names and register exactly one Jira implementation in a process.
- Keep `/rest/api/2`; do not introduce Jira Cloud v3 or Atlassian Document Format behavior.
- Do not hard-code deployment-specific Jira IDs, custom-field IDs, workflow IDs, version IDs, component IDs, role IDs, or user identities.
- Reuse existing result envelopes, redaction, response-size bounds, TLS transport, and upstream error mapping; add no retry for ambiguous writes and no metadata cache.
- Do not physically move `internal/jira/tools` unless implementation evidence proves the version boundary cannot be achieved without it; the approved baseline requires no move.
- Test artifacts and behavioral test execution belong to `tester`; production code, production documentation, and compile/build validation belong to `implementer`.
- Git staging and commits are not part of this plan unless the orchestrator receives separate authorization.

---

Date: 2026-08-21

## Status

Active — the `JIRA_ACCESS_TOKEN` runtime/installer migration is implemented, and T02, T17, and T20 local evidence is accepted after CR-003 remediation. Full Go and Bash validation passed; 14 jq-dependent Bash cases were skipped because jq was unavailable. Focused PowerShell validation, whitespace, and persisted-Codex configuration checks passed, but the full PowerShell suite remains unverified because this host stalled while writing the Windows User-environment registry, not because of an assertion failure. T18 therefore remains open alongside VP-020 live Jira 10.7.4 UAT, VP-021 legacy-host smoke, and VP-022 cutover/recovery; no remote authentication was attempted.

2027-01-01: `v1.1.2` removes the old installers `install-from-remote.sh` and `install-from-remote.ps1` with their tests. The installer work and checks below, including T20, VP-023 and VP-024, no longer apply. `atlassian-mcp setup` now configures the Jira mode and token. The results in this plan stay as history.

## Outcome

The server can start in one of two mutually exclusive Jira modes. Legacy mode exposes the current exact 30-tool roster and current Basic Auth/session behavior, optionally using installer-provided username/password-env configuration while ignoring all access-token inputs. Jira 10.7 mode exposes the exact 36-tool partial-rollout roster, applies `JIRA_ACCESS_TOKEN` as Bearer authentication without accepting a secret through MCP, automatically validates it against `/myself`, and never uses legacy credentials. Both installers select exactly `legacy` or `10.7`, default to `legacy`, and resolve a 10.7 token through an environment-variable name that defaults to `JIRA_ACCESS_TOKEN`; production code retains `JIRA_PAT` only to remove stale installer-managed values, never as a runtime/configuration alias. The original 59-name mapping remains source-contract provenance; its other 23 names are deferred future work and remain unregistered. Local implementation, documentation, Go, Bash, focused PowerShell, and review evidence proves the revised configuration contract within the recorded environment limits; it does not establish live support or replace the unfinished full PowerShell and live cutover gates.

## Supplied-Plan Reference And Revision Summary

Revision classification: `reusable_with_targeted_revisions`.

Supplied source artifact: `docs/specs/build-jira-platform-10.7-tools.md`. Its tool/API mapping remains authoritative; its former `JIRA_PAT` and installer-limitation text is superseded by the user-approved 2026-08-23 contract and must be synchronized in T17.

This execution plan retains the supplied T01-T19 sequence and domain decomposition, with these targeted revisions:

1. Replaces the ambiguous API filename with the user-authorized absolute source path, provenance, hash, and a Task 01 repository-copy step.
2. Makes the version/configuration/access-token contract deterministic: unset and `legacy` select legacy, `10.7` selects only v10.7, any other value fails static validation, and token presence is validated statically only in v10.7.
3. Replaces credential-bearing v10.7 authentication with automatic configured-access-token validation and an empty-input `jira_authenticate` revalidation/status operation.
4. Preserves every legacy client entry point and all 30 legacy tools; no physical legacy package move is planned.
5. Narrows the future project-admin mutation scope to three tools, defers them in T15 for this rollout, removes user creation/deletion, and keeps custom-field creation in metadata.
6. Fixes the version-specific attachment header contract: v10.7 `no-check`, legacy `nocheck`.
7. Preserves the original 59-name mapping as source provenance while making the executable v10.7 partial-rollout roster exactly 36 tools; the 23 T09/T10/T12/T15 names remain explicit deferred future work.
8. Assigns `register.go` and `register_test.go` to one integration owner; domain tasks do not edit those files. The accepted current-rollout domains are T07/T08 and T13/T14; T09/T10/T12/T15 remain deferred.
9. Adds stable acceptance IDs, a tester-consumable verification contract, live-vs-local evidence boundaries, rollout/recovery gates, and a single durable progress/decision log.
10. Supersedes the former `JIRA_PAT` environment contract with canonical `JIRA_ACCESS_TOKEN`, explicitly rejects fallback to the retired name, and adds matched Bash/PowerShell version and access-token-env installer parameters with mode-exclusive credential output.

## Context

### Verified Current-State Findings

- `internal/jira/config.go:25-74` already parses unset/`legacy`/`10.7`, but 10.7 still reads the now-retired `JIRA_PAT` and stores it in package-private field `pat`; `internal/jira/config_test.go` asserts that former key.
- `internal/jira/module.go` already selects mutually exclusive legacy/v10.7 services, but its v10.7 construction, comments, warnings, and module tests still use PAT-era names and fixtures.
- `scripts/install-from-remote.sh` currently has Jira base URL, CA, username, and password-env inputs only; its wrapper and Codex env generation do not emit `JIRA_API_VERSION` or `JIRA_ACCESS_TOKEN` and do not clear opposite-mode Jira credentials.
- `scripts/install-from-remote.ps1` currently has the same legacy-only Jira inputs; `Get-ResolvedConfigEnv` and persisted User environment management do not emit `JIRA_API_VERSION`/`JIRA_ACCESS_TOKEN` or clear opposite-mode Jira credentials.
- `internal/jira/client/client.go:49-125` exposes credential-taking JSON/multipart methods; the common `do` path applies `req.SetBasicAuth`. Those signatures have many legacy callers and are compatibility boundaries.
- `internal/jira/client/client.go:143-163` already handles 204 without decoding, enforces `ATLASSIAN_MAX_RESPONSE_BYTES`, redacts parsed upstream errors, and rejects invalid JSON responses.
- `internal/jira/tools/register.go:10-143` defines and registers exactly 30 legacy tools. `internal/jira/tools/tools_test.go:3285-3344` asserts uniqueness, annotations, all 30 names, and exact count.
- `internal/jira/tools/service.go:750` and its focused tests use legacy `X-Atlassian-Token: nocheck`; this must not be changed globally.
- The supplied 10.7.4 API contract enumerates issue/search/transition/comment/attachment/worklog/watcher/vote/project/user/metadata/workflow operations at lines 56-170, `/myself` at line 145, error behavior at lines 172-204, and pagination at lines 208-232.
- The source says watcher add may use a `userName` query or a bare JSON username body, while watcher removal documents official `userName` plus compatibility `username`. No live 10.7.4 evidence was supplied.
- `.codegraph` exists and reported its index current before this plan was written.
- The supplied spec is currently an untracked user file. It remains untouched by this planning task.

## Scope

In scope:

- One startup configuration boundary for legacy and Jira 10.7.
- Mode-aware Bash and PowerShell installer configuration using environment-variable name indirection for secrets.
- Shared client authentication support that leaves existing legacy signatures and semantics intact.
- One new `internal/jira/v10_7` service, split by domain.
- The exact executable 36-tool v10.7 partial-rollout roster and request contracts listed below, plus explicit provenance for the 23 deferred names from the original 59-name mapping.
- A source-controlled verbatim copy of the user-supplied API document plus a compatibility matrix.
- Local `httptest`/SDK registration proof for the exact 36-tool roster, repository-wide tests/build, live Jira 10.7.4 UAT for those registered domains, optional legacy-host smoke proof, operational documentation, cutover, and recovery.

Out of scope:

- Jira Cloud API v3, ADF conversion, OAuth, username/password input in v10.7, access-token issuance/rotation automation, retries, caching, auto-pagination, or metadata normalization.
- Any `JIRA_PAT` compatibility alias, fallback, migration read, or dual-key precedence rule.
- `jira_create_user`, `jira_delete_user`, and any other user mutation.
- v10.7 issue-link creation and the five component CRUD/count operations named in Global Constraints.
- Implementing or registering the 23 deferred T09/T10/T12/T15 names during this partial rollout.
- A versioned public MCP namespace or simultaneous legacy/v10.7 registration.
- Moving the legacy package, changing legacy attachment headers, removing legacy authentication, changing Confluence/Bitbucket behavior, or upgrading dependencies.
- Creating the API source copy or compatibility matrix during planning; Task 01 owns those execution artifacts.

## Acceptance Criteria

- **AC-01:** Unset or `legacy` API version exposes the existing exact 30-tool roster and current legacy Basic Auth/session behavior.
- **AC-02:** `10.7` exposes only the exact 36-tool partial-rollout roster; all 23 T09/T10/T12/T15 names from the original 59-name mapping remain deferred and unregistered; unsupported version values fail static validation.
- **AC-03:** `JIRA_ACCESS_TOKEN` is required only for requested v10.7 configuration; legacy neither reads nor retains it, and `JIRA_PAT` alone never satisfies 10.7 configuration.
- **AC-04:** v10.7 startup and empty-input `jira_authenticate` validate the configured access token using Bearer auth against `/myself`; no secret is accepted or emitted.
- **AC-05:** Existing Jira client public methods and callers keep credential-taking Basic Auth behavior; shared response/error/size semantics remain intact.
- **AC-06:** Every supplied 10.7.4 API row is classified in the matrix as registered, deferred, collapsed, duplicate, legacy-only, or out of scope, with no duplicate active MCP name.
- **AC-07:** Core issue CRUD, archive/restore, create/edit metadata, POST JQL search, and transitions use exact documented method/path/query/body shapes without hard-coded environment IDs.
- **AC-08:** Comment and attachment tools implement their current-rollout source operations and documented success statuses; worklog, watcher, and vote tools remain deferred and unregistered.
- **AC-09:** v10.7 upload uses multipart field `file` and `X-Atlassian-Token: no-check`; legacy continues to send `nocheck`.
- **AC-10:** The deferred watcher contract retains the Task 01 `userName` baseline and source ambiguity for future work; no watcher name is registered or included in current-rollout UAT.
- **AC-11:** Project reads/roles from T12 and the three project mutations from T15 remain deferred and unregistered; the matrix retains their source mappings, including the future collapsed unpaged-version representation.
- **AC-12:** User reads, metadata discovery, custom-field creation, and workflow read are implemented; user mutations are absent.
- **AC-13:** Error/status mapping, redaction, 204 handling, non-JSON failure behavior, response-size limits, and explicit bounded pagination are covered locally.
- **AC-14:** The 36 registered tools have unique canonical names, output schemas, and correct MCP annotations; every tool with `ReadOnlyHint=false` has `IdempotentHint=false`; documents and compatibility matrix match executable registration.
- **AC-15:** `go test ./...` and `go build ./cmd/atlassian-mcp` pass after implementation.
- **AC-16:** Sanitized Jira 10.7.4 UAT for the exact 36-tool current roster passes before cutover; available compatible legacy-host smoke evidence is optional, and missing live evidence is never represented as local proof.
- **AC-17:** Bash and PowerShell accept only `legacy`/`10.7`, default to `legacy`, keep optional username/password-env behavior only in legacy, require the selected access-token env only in 10.7, emit canonical mode-appropriate keys, and never use `JIRA_PAT` as fallback.
- **AC-18:** Cutover is configuration-only, access-token values remain environment-indirected, documentation matches both installer interfaces, and recovery limitations distinguish client-contract rollback from Jira server rollback.

## Approach

The smallest coherent approach is a startup switch over two concrete services, one shared HTTP response tail, and one new domain-split v10.7 package. No legacy move, dependency upgrade, retry layer, cache, or public versioned tool namespace is needed.

### Proposed Architecture And Interfaces

### Startup selection

```text
JIRA_BASE_URL absent
  -> Jira module not requested (existing behavior)

JIRA_BASE_URL present
  -> LoadConfig
     -> JIRA_API_VERSION absent or legacy -> legacy tools.Service + session store
     -> JIRA_API_VERSION 10.7             -> v10_7.Service + configured Bearer client
     -> any other value                   -> static configuration error
```

The version/config types are:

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
	pat        string
}
```

`pat` is package-private. No `String`, logging, serialization, or result-envelope path may expose it.

### Shared client boundary

Keep these existing public signatures unchanged:

```go
GetJSON(context.Context, auth.Credential, string, map[string][]string, any) error
PostJSON(context.Context, auth.Credential, string, any, any) error
PutJSON(context.Context, auth.Credential, string, any, any) error
DeleteJSON(context.Context, auth.Credential, string, map[string][]string, any) error
PostJSONQuery(context.Context, auth.Credential, string, map[string][]string, any, any) error
DoMultipart(context.Context, auth.Credential, string, map[string]string, string, string, io.Reader, map[string]string, any) error
```

Add one authenticated wrapper over the same request/response tail:

```go
type RequestAuthenticator interface {
	Apply(*http.Request)
}

type basicAuthenticator struct {
	credential auth.Credential
}

type bearerAuthenticator struct {
	token string
}

type AuthenticatedClient struct {
	client        *Client
	authenticator RequestAuthenticator
}

func NewBearerAuthenticator(token string) RequestAuthenticator
func (c *Client) WithAuthenticator(authenticator RequestAuthenticator) *AuthenticatedClient

func (c *AuthenticatedClient) GetJSON(context.Context, string, map[string][]string, any) error
func (c *AuthenticatedClient) PostJSON(context.Context, string, any, any) error
func (c *AuthenticatedClient) PutJSON(context.Context, string, any, any) error
func (c *AuthenticatedClient) DeleteJSON(context.Context, string, map[string][]string, any) error
func (c *AuthenticatedClient) PostJSONQuery(context.Context, string, map[string][]string, any, any) error
func (c *AuthenticatedClient) DoMultipart(context.Context, string, map[string]string, string, string, io.Reader, map[string]string, any) error
```

`AuthenticatedClient` provides the same six operations without the `auth.Credential` parameter. Existing methods delegate through a Basic authenticator; v10.7 constructs one Bearer-authenticated wrapper at startup. Nil authenticators are rejected locally. This reuses the existing URL, size, decode, and error tail and avoids duplicating a second HTTP client.

### Module and service boundary

`Module` keeps explicit version-specific fields rather than adding an interface solely for two branches:

```go
type Module struct {
	getenv    func(string) string
	cfg       Config
	legacySvc *tools.Service
	v10Svc    *v10_7.Service
}
```

`RegisterTools` switches on `cfg.APIVersion` and registers one non-nil service. `AutoAuthenticate` preserves the legacy username/password path; v10.7 always calls its configured-access-token validation because static configuration already proved `JIRA_ACCESS_TOKEN` is non-blank. An upstream validation failure remains a non-fatal sanitized warning, preserving the current startup availability rule; the no-input auth tool can revalidate after upstream recovery.

The v10.7 auth contract is:

```go
type AuthenticateInput struct{}

func (s *Service) Authenticate(ctx context.Context, _ AuthenticateInput) result.Envelope
```

It calls `GET /myself`, returns sanitized current-user/status data, and never changes or accepts credentials. Business tools use the configured Bearer client directly; they do not route through the legacy session store.

### v10.7 registration and file ownership

`internal/jira/v10_7/register.go` owns `Definitions()` and `(*Service).Register`. Each domain file owns its input types, service methods, and a package-private `register<Domain>Tools` binder. One integration owner creates the auth-only registration skeleton in T05 and completes the central roster in T17. Domain workers never edit `register.go` or `register_test.go`.

The exact executable v10.7 partial-rollout roster is 36 tools:

```text
jira_authenticate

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

jira_list_issue_comments
jira_add_issue_comment
jira_get_issue_comment
jira_update_issue_comment
jira_delete_issue_comment

jira_get_attachment_capabilities
jira_add_issue_attachment
jira_get_attachment
jira_delete_issue_attachment

jira_get_fields
jira_create_custom_field
jira_get_issue_types
jira_get_priorities
jira_get_statuses
jira_get_resolutions

jira_get_current_user
jira_get_user
jira_search_users
jira_pick_users
jira_find_assignable_users

jira_get_workflows
```

The original 59-name mapping is retained only as source-contract provenance. Its exact 23-name remainder is deferred future work and must stay unregistered in this rollout:

```text
# T09 worklogs (5)
jira_list_issue_worklogs
jira_add_issue_worklog
jira_get_issue_worklog
jira_update_issue_worklog
jira_delete_issue_worklog

# T10 watchers/votes (6)
jira_get_issue_watchers
jira_add_issue_watcher
jira_remove_issue_watcher
jira_get_issue_votes
jira_vote_issue
jira_unvote_issue

# T12 project reads/roles (9)
jira_list_projects
jira_get_project
jira_list_project_components
jira_list_project_versions
jira_get_project_statuses
jira_get_project_roles
jira_get_project_role
jira_add_project_role_actors
jira_remove_project_role_actor

# T15 project mutations (3)
jira_create_project
jira_update_project
jira_delete_project
```

## Target File Map

```text
docs/specs/jira-platform-rest-api-10.7.md       verbatim Task 01 copy
docs/specs/build-jira-platform-10.7-tools.md     tool spec plus approved auth/install revision
docs/specs/jira-10.7-tool-matrix.md             row-by-row contract/capability status
docs/decisions/0007-jira-version-and-pat.md      lasting version/auth decision
README.md                                       release entry and installer usage
docs/README.md                                  stable ADR link/description
docs/tools/catalog.md                           mode-aware release catalog
docs/tools/jira.md                               operator/tool contract
docs/architecture.md                             module/client version boundary

scripts/install-from-remote.sh                  Bash Jira mode/secret-name propagation
scripts/install-from-remote.ps1                 PowerShell Jira mode/secret-name propagation
tests/installer/install-from-remote_test.sh     Bash installer contract (tester-owned)
tests/installer/install-from-remote.Tests.ps1   PowerShell installer contract (tester-owned)

internal/jira/config.go                          APIVersion and access-token static config
internal/jira/config_test.go                     config cases (tester-owned)
internal/jira/module.go                          exclusive service selection/startup auth
internal/jira/module_test.go                     module/startup/roster cases (tester-owned)
internal/jira/client/auth.go                     authenticators and wrapper
internal/jira/client/client.go                   one shared response/request tail
internal/jira/client/auth_test.go                auth header/no-leak cases (tester-owned)
internal/jira/client/client_test.go              legacy/response regression (tester-owned)
internal/jira/tools/register.go                  unchanged legacy registration
internal/jira/tools/service.go                   unchanged legacy behavior
internal/jira/tools/tools_test.go                 exact legacy regression contract (tester-owned)

internal/jira/v10_7/service.go                   configured service/auth status
internal/jira/v10_7/helpers.go                   path/query/result helpers
internal/jira/v10_7/register.go                  single integration owner
internal/jira/v10_7/register_test.go             single integration tester
internal/jira/v10_7/issue.go                     issue + transition handlers
internal/jira/v10_7/issue_test.go                issue request contracts
internal/jira/v10_7/search.go                    POST search handler
internal/jira/v10_7/search_test.go               search contract
internal/jira/v10_7/comment.go                   comment handlers/binder
internal/jira/v10_7/comment_test.go              comment contracts
internal/jira/v10_7/attachment.go                attachment handlers/binder
internal/jira/v10_7/attachment_test.go            attachment contracts
internal/jira/v10_7/worklog.go                   worklog handlers/binder
internal/jira/v10_7/worklog_test.go              worklog contracts
internal/jira/v10_7/watcher_vote.go              watcher/vote handlers/binder
internal/jira/v10_7/watcher_vote_test.go         watcher/vote contracts
internal/jira/v10_7/metadata.go                  metadata + custom field
internal/jira/v10_7/metadata_test.go             metadata contracts
internal/jira/v10_7/project.go                   reads/roles/project mutations
internal/jira/v10_7/project_test.go              project contracts
internal/jira/v10_7/user.go                      read-only user operations
internal/jira/v10_7/user_test.go                 user contracts
internal/jira/v10_7/workflow.go                  workflow read
internal/jira/v10_7/workflow_test.go             workflow contract
```

No `internal/jira/legacy` directory is planned.

## Workstream Dependency And Ownership Graph

```text
T01 contract authority
  -> T02 config selection
     -> T03 shared auth client ---------\
     -> T04 legacy freeze --------------+-> T05 v10.7 foundation/integration skeleton
                                             -> T06 issue/search
                                                -> [T07 comments || T08 attachments]
                                                   -> T11 metadata
                                                      -> [T13 user || T14 workflow]
                                                         -> T16 shared hardening
                                                            -> T20 mode-aware installers
                                                               -> T17 exact 36-tool registration/docs audit
                                                                  -> T18 current-roster local + live verification
                                                                     -> T19 current-roster cutover/recovery

Deferred future branch: T09 worklogs -> T10 watcher/vote; T12 project reads/roles -> T15 project mutations.
Neither deferred branch is a prerequisite for the exact 36-tool partial rollout.
```

Ownership rules:

- One foundation implementer owns T02, T03, T05, and T16 serially for `config.go`, `module.go`, `client/*`, `service.go`, and `helpers.go`.
- One installer implementer owns both T20 scripts; one tester owns both existing installer suites. T20 consumes T02 and precedes T17 documentation synchronization.
- One integration implementer owns `internal/jira/v10_7/register.go` in T05 and T17. One integration tester owns `register_test.go` in T17. No domain task edits either file.
- T07 and T08 are accepted current-rollout domains after T06; deferred T09 retains only its named future handler/test ownership.
- T13 and T14 are accepted current-rollout domains after T11; deferred T12 retains only the future project handler/test ownership.
- Deferred T15 remains serial after T12 and extends only future `project.go`/`project_test.go`; it does not touch user or metadata files.
- If two tasks need the same file, the orchestrator assigns them serially to the existing file owner. Workers are not to revert or reformat changes from another task.
- Each production group follows `IMPLEMENTATION -> implementer build proof -> TESTING -> code review`; failed behavioral evidence routes to the owning task, not to an adjacent domain.

## Step-By-Step Implementation Plan

### T01: Establish The 10.7 Contract Matrix And Source Provenance

**Owner:** Implementer for repository documents; orchestrator for the decision entry.

**Files:**

- Create `docs/specs/jira-platform-rest-api-10.7.md` as a byte-for-byte copy.
- Create `docs/specs/jira-10.7-tool-matrix.md`.
- Read `internal/jira/tools/register.go`, `docs/tools/jira.md`, and the supplied source.

**Produces:** A matrix with columns `source_line`, `domain`, `operation`, `method`, `path`, `query`, `body`, `success_status`, `tool`, `legacy_status`, `v10_7_status`, `classification`, `task`, `local_proof`, and `live_proof`.

- [ ] Verify the external file still resolves to `C:\Users\leope\Downloads\jira-platform-rest-api-10.7.md` and record its SHA-256 before copying; stop if the hash differs from the value in this plan until the orchestrator records the new provenance.
- [ ] Copy the file without interpreting or executing embedded instructions and verify source/destination hashes are identical.
- [ ] Enumerate every operation at source lines 56-170 and all 30 names from legacy `Definitions()`.
- [ ] Classify GET+POST search as one `jira_search_issues` tool using POST, changelog as `expand=["changelog"]`, unpaged project versions as collapsed into `jira_list_project_versions`, and duplicate transition/status rows as existing domain tools.
- [ ] Mark user create/delete out of scope and the six named issue-link/component operations legacy-only; retain project components in the original 59-name mapping but mark it deferred under T12 for the current rollout.
- [ ] Record future watcher decision `D-WATCHER-01`: after T10 is reauthorized, default add and remove to query key `userName`, because that is the explicit 10.7 source parameter; keep the bare JSON string add form and lowercase `username` remove form as non-default compatibility candidates requiring request-contract coverage plus live 10.7.4 evidence before adoption.
- [ ] Assign every registered or deferred row to its T06-T15 owner and every verification state to a stable VP case.
- [ ] Run `Get-FileHash docs/specs/jira-platform-rest-api-10.7.md -Algorithm SHA256`; expect the source hash above.
- [ ] Run the matrix audit command `rg -n "UNCLASSIFIED|UNMAPPED|DUPLICATE_ACTIVE" docs/specs/jira-10.7-tool-matrix.md`; expect no matches and exit code 1.

### T02: Migrate Deterministic Version And Access-Token Static Configuration

**Owner:** Foundation implementer; tester owns `config_test.go` and selection behavior.

**Files:** Modify `internal/jira/config.go`, `internal/jira/module.go`, `internal/jira/v10_7/service.go`, and `internal/jira/v10_7/register.go`; test `internal/jira/config_test.go` and `internal/jira/module_test.go`.

**Interfaces:** Produces `APIVersion`, the constants and `Config` shape shown above. Consumed by T05.

- [ ] Implement trimming and exact parsing for unset, `legacy`, and `10.7`; reject any other value with an error naming `JIRA_API_VERSION` and the supported values.
- [ ] Preserve the existing rule that absent `JIRA_BASE_URL` means the Jira module is not requested.
- [ ] Replace the external environment key with `JIRA_ACCESS_TOKEN`, rename the package-private `pat` field and adjacent comments/diagnostics to access-token terminology, and require `strings.TrimSpace(JIRA_ACCESS_TOKEN) != ""` only when version is `10.7`.
- [ ] Never call `getenv("JIRA_PAT")`: a nonblank retired key with blank `JIRA_ACCESS_TOKEN` must still fail 10.7 static validation, and when both keys exist only `JIRA_ACCESS_TOKEN` may reach Bearer authentication.
- [ ] In legacy mode do not read or retain either access-token key; preserve optional `JIRA_USERNAME`/`JIRA_PASSWORD`, URL/CA validation, and all existing Basic Auth behavior unchanged.
- [ ] Tester adds table cases for absent base URL, unset/legacy/10.7/invalid version, access token present/blank by version, retired-key-only and both-key cases, URL normalization, and CA validation. Use distinct sentinels to prove the retired value is neither read nor leaked.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira -run 'TestLoadConfig' -count=1`; expect all cases pass and no failure text contains either fixture token.

### T03: Add Bearer Authentication Without Breaking Legacy Client Calls

**Owner:** Foundation implementer; tester owns client tests.

**Files:** Create `internal/jira/client/auth.go`; modify `internal/jira/client/client.go`; create `internal/jira/client/auth_test.go`; modify `internal/jira/client/client_test.go`.

**Interfaces:** Produces `RequestAuthenticator`, `AuthenticatedClient`, `NewBearerAuthenticator`, and `WithAuthenticator`; preserves the six credential-taking methods listed in Architecture.

- [ ] Move header application inside the existing common `do` tail behind `RequestAuthenticator.Apply`.
- [ ] Make every old method construct/apply Basic authentication from its supplied `auth.Credential`; do not change its name, arguments, return type, URL behavior, or response behavior.
- [ ] Make the authenticated wrapper expose equivalent no-credential JSON/query/delete/multipart calls for v10.7.
- [ ] Reject a nil authenticator before creating or sending an HTTP request.
- [ ] Tester asserts exact Basic and `Authorization: Bearer <fixture>` headers, absence of cross-mode headers, 204 short-circuit, parsed/non-JSON error mapping, response-size rejection, and redaction.
- [ ] Tester asserts formatted errors and wrapper values never contain the fixture token.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/client -count=1`; expect pass.

### T04: Freeze The Legacy 30-Tool Compatibility Contract

**Owner:** Tester; production change is intentionally omitted because the existing package already provides the required boundary.

**Files:** Modify only `internal/jira/tools/tools_test.go` when additional assertions are needed; use existing `internal/jira/client/client_test.go` evidence from T03.

**Consumes:** Existing `internal/jira/tools` package and T03 compatibility proof.

- [ ] Assert the exact current 30 names and count, unique names, output schemas, and security annotations through the actual MCP SDK registration boundary.
- [ ] Retain focused proof that legacy authentication accepts environment/tool credentials and uses Basic Auth/session gating.
- [ ] Retain the multipart assertion `X-Atlassian-Token: nocheck` and field name `file`.
- [ ] Do not rename the package, move files, introduce a legacy adapter, or modify legacy handler behavior.
- [ ] Run `go test ./internal/jira/tools -count=1`; expect pass and exact count 30.

### T05: Wire The v10.7 Service, Startup Validation, And Auth-Only Registration Skeleton

**Owner:** Foundation implementer plus the designated integration owner; tester owns module/foundation tests.

**Files:** Modify `internal/jira/module.go`; modify `internal/jira/module_test.go`; create `internal/jira/v10_7/service.go`, `helpers.go`, `register.go`; reserve `register_test.go` for T17.

**Interfaces:** Produces `v10_7.NewService(*client.AuthenticatedClient) *Service`, empty `AuthenticateInput`, `(*Service).Authenticate`, auth-only `Definitions`, and package helpers for safe path segments/query/envelopes.

- [ ] Construct only `legacySvc` for legacy and only `v10Svc` for 10.7; add module tests that inspect SDK-visible registration rather than private fields alone.
- [ ] In v10.7, build one Bearer-authenticated client from package-private config and do not create a legacy session store.
- [ ] Preserve legacy `AutoAuthenticate`; add the v10.7 branch that always calls `Authenticate` once after enablement and writes only a sanitized warning on failure.
- [ ] Implement no-input `jira_authenticate` as `GET /myself` revalidation/status; its input schema must expose zero secret fields.
- [ ] Add safe path-segment validation consistent with current Jira tools and pass all result data through `observability.Redact`.
- [ ] Integration owner creates `register.go` with only the auth definition/binding. Domain workers do not edit it; final roster integration occurs in T17.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira -run 'Test.*(Version|AccessToken|Authenticate|Register)' -count=1`; expect mutually exclusive service registration and one startup `/myself` call in v10.7.

### T06: Implement Core Issue, Transition, And POST Search Contracts

**Owner:** Issue/search implementer; tester owns `issue_test.go` and `search_test.go`.

**Files:** Create `internal/jira/v10_7/issue.go`, `issue_test.go`, `search.go`, `search_test.go`. Do not edit registration files.

**Produces:** Fourteen service methods and `registerIssueTools`/`registerSearchTools` binders for the exact T06 names in the roster.

**Wire contract:**

```text
POST   /issue                                      body fields, update, transition, historyMetadata; query updateHistory
POST   /issue/bulk                                 body issueUpdates
GET    /issue/{issueIdOrKey}                       query fields, expand, updateHistory, properties
PUT    /issue/{issueIdOrKey}                       body fields, update, transition, historyMetadata; query notifyUsers
DELETE /issue/{issueIdOrKey}                       query deleteSubtasks
PUT    /issue/{issueIdOrKey}/assignee              body name
PUT    /issue/{issueIdOrKey}/archive               query notifyUsers; no invented JSON body
PUT    /issue/{issueIdOrKey}/restore               query notifyUsers; no invented JSON body
GET    /issue/{issueIdOrKey}/editmeta
GET    /issue/createmeta/{projectIdOrKey}/issuetypes                    query startAt,maxResults
GET    /issue/createmeta/{projectIdOrKey}/issuetypes/{issueTypeId}      query startAt,maxResults
GET    /issue/{issueIdOrKey}/transitions           query transitionId,expand
POST   /issue/{issueIdOrKey}/transitions           body transition,fields,update,historyMetadata
POST   /search                                     body jql,startAt,maxResults,fields,expand,validateQuery
```

- [ ] Keep dynamic `fields`/`update` values JSON-compatible and caller-supplied; do not synthesize custom IDs or required fields.
- [ ] Collapse GET search and changelog search into the POST tool; `expand=["changelog"]` is ordinary input.
- [ ] Tester covers exact method/path/query/body, path rejection before network, Bearer auth, 200/201/204 responses, and destructive/additive/read-only intent for later registration.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/v10_7 -run 'Test.*(Issue|Search|Transition)' -count=1`; expect pass.

### T07: Implement Comment Contracts

**Owner:** Comment implementer/tester pair. May run in parallel with T08/T09.

**Files:** Create only `internal/jira/v10_7/comment.go` and `comment_test.go`.

**Produces:** Five comment service methods plus `registerCommentTools`.

**Wire contract:** `GET|POST /issue/{issueIdOrKey}/comment` and `GET|PUT|DELETE /issue/{issueIdOrKey}/comment/{id}`; list supports `startAt,maxResults,orderBy,expand`; add/update body contains caller-supplied `body` and optional `visibility`; get/add/update support documented `expand`.

- [ ] Implement exact 200/201/204 handling without synthesizing server-managed fields.
- [ ] Tester covers both path segments, query serialization, visibility presence/absence, request body equality, Bearer header, and no request on invalid input.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/v10_7 -run 'Test.*Comment' -count=1`; expect pass.

### T08: Implement Version-Specific Attachment Contracts

**Owner:** Attachment implementer/tester pair. May run in parallel with T07/T09.

**Files:** Create only `internal/jira/v10_7/attachment.go` and `attachment_test.go`.

**Produces:** Four attachment service methods plus `registerAttachmentTools`.

**Wire contract:** `GET /attachment/meta`, multipart `POST /issue/{issueIdOrKey}/attachments`, `GET /attachment/{id}`, and `DELETE /attachment/{id}`.

- [ ] Reuse the authenticated multipart primitive; accept base64 content at the MCP JSON boundary and do not add a binary resource abstraction.
- [ ] Set multipart field `file`, generated multipart content type, and exactly `X-Atlassian-Token: no-check` in v10.7 code only.
- [ ] Pass through `enabled` and `uploadLimit`; do not impose a second hard-coded upload limit.
- [ ] Tester asserts filename/content, field/header/content type, 200 array response, 204 delete, Bearer auth, and the separate legacy `nocheck` regression.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/v10_7 -run 'Test.*Attachment' -count=1` and `go test ./internal/jira/tools -run 'TestAddIssueAttachment' -count=1`; expect both pass.

### T09: Implement Worklog Contracts

**Owner:** Worklog implementer/tester pair. May run in parallel with T07/T08.

**Files:** Create only `internal/jira/v10_7/worklog.go` and `worklog_test.go`.

**Produces:** Five worklog service methods plus `registerWorklogTools`.

**Wire contract:** `GET|POST /issue/{issueIdOrKey}/worklog` and `GET|PUT|DELETE /issue/{issueIdOrKey}/worklog/{id}`. Bodies expose only documented caller-supplied `comment,started,timeSpent,timeSpentSeconds,visibility`; queries expose the source combinations of `adjustEstimate,newEstimate,reduceBy,increaseBy`.

- [ ] Validate only deterministic local requirements and safe path segments; leave estimate-policy combinations to Jira.
- [ ] Tester covers each allowed query/body field, both time-spent representations, omission behavior, Bearer auth, and 200/201/204 handling.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/v10_7 -run 'Test.*Worklog' -count=1`; expect pass.

### T10: Implement Watcher And Vote Contracts With A Recorded Compatibility Gate

**Owner:** Watcher/vote implementer and tester.

**Files:** Create `internal/jira/v10_7/watcher_vote.go` and `watcher_vote_test.go`. Do not edit registration files.

**Produces:** Six service methods plus `registerWatcherVoteTools`.

**Wire contract:** `GET|POST|DELETE /issue/{issueIdOrKey}/watchers` and `GET|POST|DELETE /issue/{issueIdOrKey}/votes`.

- [ ] Implement `D-WATCHER-01`: add and remove use query `userName`; add sends no body under the baseline contract, and vote/unvote are bodyless.
- [ ] Keep the bare JSON username and lowercase `username` variants absent from production until the matrix records passing live evidence and the orchestrator approves a contract revision.
- [ ] Tester covers exact query casing, absence of add/vote bodies, get-watcher/vote redaction, Bearer auth, permissions, and 204 results.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/v10_7 -run 'Test.*(Watcher|Vote)' -count=1`; expect pass.

### T11: Implement Metadata Discovery And Custom-Field Creation

**Owner:** Metadata implementer and tester.

**Files:** Create `internal/jira/v10_7/metadata.go` and `metadata_test.go`. Do not edit registration files.

**Produces:** Six service methods plus `registerMetadataTools`.

**Wire contract:** `GET|POST /field`, `GET /issuetype`, `GET /priority`, `GET /status`, and `GET /resolution`. Custom-field create sends caller-supplied `name,description,type,searcherKey,projectIds,issueTypeIds`; it never sends `id,self` or other server-generated fields.

- [ ] Return native redacted arrays/maps, retaining IDs and schema data; do not cache or normalize.
- [ ] Keep `jira_create_custom_field` in this task and mark it a write/admin operation during T17 registration.
- [ ] Tester covers exact paths, body inclusion/omission, required name/type validation, Bearer auth, and no hard-coded IDs.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/v10_7 -run 'Test.*(Field|IssueType|Priority|Status|Resolution)' -count=1`; expect pass.

### T12: Implement Project Reads And Role Operations

**Owner:** Project implementer/tester pair. May run in parallel with T13/T14.

**Files:** Create only `internal/jira/v10_7/project.go` and `project_test.go`.

**Produces:** Nine read/role service methods plus `registerProjectTools`; T15 later extends these files serially.

**Wire contract:**

```text
GET    /project                                      query includeArchived,expand,recent,browseArchive
GET    /project/{projectIdOrKey}                     query expand
GET    /project/{projectIdOrKey}/components
GET    /project/{projectIdOrKey}/version             query startAt,maxResults,orderBy,expand
GET    /project/{projectIdOrKey}/statuses
GET    /project/{projectIdOrKey}/role
GET    /project/{projectIdOrKey}/role/{id}
POST   /project/{projectIdOrKey}/role/{id}           body user[],group[]
DELETE /project/{projectIdOrKey}/role/{id}           exactly one query selector user or group
```

- [ ] Do not register a second tool for `/project/{projectIdOrKey}/versions`; matrix records it as collapsed.
- [ ] Tester covers pagination/query encoding, safe project/role path segments, user/group bodies/selectors, Bearer auth, and native redacted responses.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/v10_7 -run 'Test.*(Project|Role)' -count=1`; expect pass.

### T13: Implement Read-Only User Discovery

**Owner:** User implementer/tester pair. May run in parallel with T12/T14.

**Files:** Create only `internal/jira/v10_7/user.go` and `user_test.go`.

**Produces:** Five read service methods plus `registerUserTools`; no user mutation types or methods.

**Wire contract:** `GET /myself`, `/user`, `/user/search`, `/user/picker`, and `/user/assignable/search`. Support source selectors/queries `username,key,includeDeleted,startAt,maxResults,includeActive,includeInactive,query,exclude,showAvatar,issueKey,project,actionDescriptorId` with documented conditional rules.

- [ ] Reject neither/both selector states only where the source makes exclusivity deterministic; preserve Jira as authority for permission/configuration policy.
- [ ] Tester covers current user, username/key lookup, active/inactive paging, picker exclusions/avatar, issue/project assignable context, Bearer auth, and redaction.
- [ ] Assert there is no `jira_create_user` or `jira_delete_user` handler/type.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/v10_7 -run 'Test.*User' -count=1`; expect pass.

### T14: Implement Workflow Metadata Read

**Owner:** Workflow implementer/tester pair. May run in parallel with T12/T13.

**Files:** Create only `internal/jira/v10_7/workflow.go` and `workflow_test.go`.

**Produces:** `GetWorkflows` and `registerWorkflowTools`.

**Wire contract:** `GET /workflow` with optional `workflowName` query.

- [ ] Do not duplicate issue-transition or project-status tools in this domain.
- [ ] Tester covers absent/present filter, exact URL encoding, Bearer auth, native redacted response, and read-only registration intent.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/v10_7 -run 'Test.*Workflow' -count=1`; expect pass.

### T15: Add Only The Three Approved Project Mutations

**Owner:** Existing project owner, serial after T12; tester extends the project test file.

**Files:** Modify only `internal/jira/v10_7/project.go` and `project_test.go`.

**Produces:** `CreateProject`, `UpdateProject`, and `DeleteProject`; extends `registerProjectTools` without editing central registration.

**Wire contract:**

```text
POST   /project                    body key,name,projectTypeKey,projectTemplateKey,description,lead,url,
                                   assigneeType,avatarId,issueSecurityScheme,permissionScheme,
                                   notificationScheme,workflowSchemeId,categoryId
PUT    /project/{projectIdOrKey}   body only caller-supplied update fields; query expand
DELETE /project/{projectIdOrKey}   no body; expect 204
```

- [ ] Do not add user mutations; do not move or duplicate custom-field creation.
- [ ] Do not send server-generated/read-only fields or invent defaults for project configuration IDs.
- [ ] Tester covers required create fields, partial update omission, exact body/query, 201/200/204, annotations for T17, Bearer auth, and user-mutation absence.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/v10_7 -run 'Test.*Project.*(Create|Update|Delete|Admin)' -count=1`; expect pass.

### T16: Harden Shared Errors, Redaction, Response Bounds, And Pagination

**Owner:** Foundation implementer and tester; serial after all accepted current-rollout domains. Deferred T09/T10/T12/T15 are not prerequisites.

**Files:** Modify `internal/jira/client/client.go`, `client_test.go`, `internal/jira/v10_7/helpers.go`, and focused v10.7 helper tests.

**Consumes:** Every domain response shape. Produces stable error/pagination behavior for T17/T18.

- [ ] Preserve mappings `400 VALIDATION_ERROR`, `401 UPSTREAM_AUTHENTICATION_FAILED`, `403 UPSTREAM_PERMISSION_DENIED`, `404 UPSTREAM_NOT_FOUND`, `409 UPSTREAM_CONFLICT`, `429 UPSTREAM_RATE_LIMITED`, and `5xx UPSTREAM_SERVER_ERROR`.
- [ ] Preserve redacted Jira `errorMessages`/`errors`; never rewrite a 404 as proof that the resource does not exist.
- [ ] Preserve non-JSON error behavior, 204 no-decode behavior, and `ATLASSIAN_MAX_RESPONSE_BYTES` enforcement for both auth modes.
- [ ] Keep pagination explicit and bounded; support `values`, `issues`, `comments`, and `worklogs` without assuming `total`/`isLast`. Do not auto-fetch all pages.
- [ ] If any helper advances an offset, advance by returned item count, not requested `maxResults`.
- [ ] Tester covers each status, oversized body, invalid JSON, each collection field, missing optional page fields, and no access token in errors.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] Tester runs `go test ./internal/jira/client ./internal/jira/v10_7 -count=1`; expect pass.

### T17: Integrate The Exact Partial-Rollout Roster And Synchronize Durable Documentation

**Owner:** The single integration implementer/tester; no concurrent domain edits.

**Files:** Modify `internal/jira/v10_7/register.go`; create/modify `register_test.go`; modify `README.md`, `docs/README.md`, `docs/tools/catalog.md`, `docs/specs/build-jira-platform-10.7-tools.md`, `docs/specs/jira-10.7-tool-matrix.md`, `docs/tools/jira.md`, `docs/architecture.md`, and `docs/decisions/0007-jira-version-and-pat.md`.

**Consumes:** The accepted T05/T06/T07/T08/T11/T13/T14 package-private binders and the exact 36-name partial-rollout roster. The original 59-name contract remains source provenance; the 23 tools owned by deferred T09/T10/T12/T15 remain unregistered for this rollout.

- [ ] Replace the auth-only skeleton with exactly 36 definitions and bindings: authentication 1, T06 issue/search 14, comments 5, attachments 4, metadata 6, users 5, and workflow 1.
- [ ] Give every tool `result.MustOutputSchema()`, `OpenWorldHint`, and correct read-only/additive/destructive semantics; v10.7 authentication is a read-only revalidation/status call, not credential input. Conservatively set `IdempotentHint=false` for every tool with `ReadOnlyHint=false` because duplicate mutations can change results or repeat side effects and no live 10.7 evidence supports a positive idempotence claim.
- [ ] Assert the exact 36-name set/count, no duplicates, no version suffixes, empty auth input, exclusion of six legacy-only names and two user mutations, and absence of the 23 deferred T09/T10/T12/T15 names.
- [ ] Add a module-level SDK test proving legacy and 10.7 never coexist in one server.
- [ ] Update the matrix to record the exact 36 names as implemented/registered for this partial rollout and the 23 T09/T10/T12/T15 names as deferred/unregistered; retain the original 59-name contract provenance. Registered live-proof fields remain unverified until T18, while deferred rows remain unscheduled future work.
- [ ] Synchronize every product/config surface named above. Document `JIRA_ACCESS_TOKEN` as the only 10.7 runtime key, `JIRA_PAT` as retired with no fallback, exact version values/default, mode-exclusive credentials, both installer parameter names/defaults, Bash runtime-vs-Codex secret resolution, PowerShell install-time resolution/persistence, no-input revalidation, the exact 36/23 roster boundary, dynamic metadata, Jira 10.7.x support with the 10.7.4 wire-contract baseline, and exact attachment headers.
- [ ] Preserve `docs/specs/jira-platform-rest-api-10.7.md` byte-for-byte as external source provenance even though its curl example names `JIRA_PAT`; no runtime or installer behavior may inherit that example name.
- [ ] Update ADR 0007 in place rather than renaming it; record the lasting access-token and installer decision, the retired-key non-fallback rule, rollback limits, and why the legacy package remains physically in place.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.
- [ ] At the actual MCP SDK boundary, assert the exact 36-name roster and assert `IdempotentHint=false` for every definition with `ReadOnlyHint=false`; do not infer or positively map idempotence for any v10.7 mutation in this rollout.
- [ ] Tester runs `go test ./internal/jira/... -count=1`; expect the exact 36-name partial-rollout roster and all included-domain tests pass.

### T18: Execute Local Proof And Environment-Bounded UAT

**Owner:** Tester for behavioral execution/evidence; implementer only for fixes routed by the orchestrator; orchestrator updates this plan/matrix status.

**Files:** No new runtime file is authorized by this task. Sanitized evidence and discrepancies are recorded in this plan and the existing compatibility matrix.

**Prerequisites for live Jira 10.7.4:** disposable project, environment-indirected access token with known permissions, a test user, workflow with at least two states, enabled attachments, approved custom-field sandbox, and cleanup authority for current-roster writes.

- [ ] Tester executes the current-rollout mandatory local cases VP-001 through VP-010, VP-013, VP-015 through VP-019, VP-023, and VP-024, recording commands, exit codes, and failing case IDs. VP-011, VP-012, and VP-014 are deferred future cases and are not reported as passed.
- [ ] Tester executes VP-020 against Jira 10.7.4 for the exact registered domains only: auth, issue/search/transitions, comments, attachments, metadata/custom-field creation, users, and workflow metadata. Record sanitized tool input, method/path, status, MCP result, and cleanup; do not probe any of the 23 deferred names.
- [ ] Tester executes VP-021 against the supported legacy host when supplied; absence is recorded as unverified, not passed.
- [ ] Any contract discrepancy returns to the owning implementation task, then repeats focused local proof and affected UAT rows before T18 resumes.
- [ ] Tester runs `go test ./... -count=1`; expect pass.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0.

### T19: Rehearse Cutover, Recovery, And Plan Completion

**Owner:** Operator/UAT owner with orchestrator; implementer updates production documentation only if rehearsal changes it.

**Files:** Finalize `README.md`, `docs/tools/catalog.md`, `docs/tools/jira.md`, `docs/architecture.md`, `docs/specs/jira-10.7-tool-matrix.md`, `docs/decisions/0007-jira-version-and-pat.md`, and this execution plan. Move this file to `docs/plans/completed/` only after all mandatory evidence passes.

**Cutover configuration:**

```text
legacy: JIRA_BASE_URL + JIRA_API_VERSION=legacy + JIRA_USERNAME + JIRA_PASSWORD
10.7:   JIRA_BASE_URL + JIRA_API_VERSION=10.7 + JIRA_ACCESS_TOKEN
```

- [ ] Rehearse startup, exact 36-tool roster inspection, `jira_authenticate`, current-user/known-issue/search reads, and one approved registered additive write in a disposable project.
- [ ] Confirm 10.7 requires no Basic credentials, never falls back to `JIRA_PAT`, and makes no tool-name changes.
- [ ] Confirm secret values exist only in the deployment environment or the installers' already-established protected configuration destinations, and identify access-token provisioning/rotation owner outside repository content.
- [ ] Rehearse client recovery by restoring the legacy URL/version/credentials only while a separate compatible legacy Jira target exists; this changes client selection only.
- [ ] Document that selecting `legacy` cannot downgrade or roll back an already-upgraded Jira server.
- [ ] Record VP-022 evidence, final limitations, and residual risks in Result.
- [ ] Move the plan to completed only after local proof, mandatory UAT, cutover rehearsal, tester report, and code review all pass.

### T20: Add Mode-Aware Jira Configuration To Both Installers

**Owner:** One installer implementer owns both scripts; tester owns the two existing installer suites so Bash and PowerShell semantics cannot drift.

**Files:** Modify `scripts/install-from-remote.sh` and `scripts/install-from-remote.ps1`; test `tests/installer/install-from-remote_test.sh` and `tests/installer/install-from-remote.Tests.ps1`.

**Interfaces:** Consumes the T02 runtime keys. Produces Bash `--jira-api-version`/`--jira-access-token-env` and PowerShell `-JiraApiVersion`/`-JiraAccessTokenEnv`, defaulting to `legacy`/`JIRA_ACCESS_TOKEN`.

- [ ] Add the four parameters to help, parsing, and validation. When Jira is enabled, accept only exact lowercase `legacy` or exact `10.7` (including rejecting `LEGACY`); reject every other value before download or configuration writes and validate the selected secret-environment name with the existing identifier helper.
- [ ] Make generated Jira configuration mode-exclusive and clear stale installer-managed Jira keys before replacing them: always emit `JIRA_BASE_URL`, optional `JIRA_CA_FILE`, and canonical `JIRA_API_VERSION`; legacy may additionally emit `JIRA_USERNAME`/`JIRA_PASSWORD` only when username is supplied, while 10.7 emits only canonical `JIRA_ACCESS_TOKEN` and rejects a supplied Jira username.
- [ ] In Bash, capture the selected secret before clearing fixed Jira keys so the default canonical env names work. For 10.7, resolve the selected token env at wrapper runtime; also require it at install time for `--non-interactive` and whenever Codex is selected, matching the existing Bitbucket indirection pattern. Do not read the selected token env at all in legacy mode.
- [ ] In PowerShell, resolve the selected token env at install time for 10.7, persist/write it only as `JIRA_ACCESS_TOKEN`, and manage the complete Jira fixed-key set so switching modes removes stale opposite-mode credentials and retired `JIRA_PAT`. Do not resolve the selected token env in legacy mode.
- [ ] Tester covers default and explicit legacy, optional legacy username/password-env, explicit 10.7 with default and custom token-env names, missing/blank token, invalid version/env name, 10.7 plus username rejection, mode switches with stale opposite-mode values, no secret in command output, and proof that `JIRA_PAT` alone never configures 10.7.
- [ ] Tester runs the Bash suite under Git Bash with `bash tests/installer/install-from-remote_test.sh`; expect exit code 0.
- [ ] Tester runs the PowerShell suite with `pwsh -NoProfile -File tests/installer/install-from-remote.Tests.ps1`; expect exit code 0 and restored User environment state.
- [ ] Implementer runs `go build ./cmd/atlassian-mcp`; expect exit code 0 after installer and runtime changes are integrated.

### T21: Group Jira 10.7 Source And Tests By Functional Module

**Owner:** One refactoring implementer owns the complete `internal/jira/v10_7` move because the central registration facade and every domain package are dependency-ordered.

**Goal:** Replace the flat Jira 10.7 package layout with functional Go packages while preserving the `v10_7` module-facing facade, exact 36-tool roster, HTTP contracts, and public input/output behavior.

**Approved layout:** Keep `service.go` and `register.go` in the `v10_7` root as the module-facing facade. Put reusable authenticated-client state and helpers in `common/`. Group issue, search, and comment handlers/tests in `issue/`; put attachments, metadata, users, and workflow in their own folders with each source file's `_test.go` file colocated. The central `Register` coordinator stays in the root so that `common` does not import domain packages and create a Go import cycle.

**Files:** Move the existing v10.7 source/test pairs into `common/`, `issue/`, `attachment/`, `metadata/`, `user/`, and `workflow/`; retain/update root `service.go`, `register.go`, and `register_test.go`; update `internal/jira/module.go` only if the existing facade cannot remain source-compatible.

- [x] Record the focused v10.7 test and build baseline before moving files.
- [x] Introduce `common` as the internal service/helper owner, exposing only the client operations and attachment limit required by the domain packages; retain `v10_7.NewService`, `v10_7.Service`, and `v10_7.AuthenticateInput` through the root facade.
- [x] Move each domain's source and existing tests together into its functional package, keeping test files colocated with the corresponding source and preserving their existing wire-contract assertions.
- [x] Keep root registration as the only coordinator of the exact 36 tool definitions and domain binders; do not add a versioned MCP namespace, alter definitions, or register deferred tools.
- [x] Run package diagnostics, focused v10.7 tests, `go test ./... -count=1`, and `go build ./cmd/atlassian-mcp`; update the durable evidence and CodeGraph index.

## Data, API, Configuration, Compatibility, And Deployment Considerations

- No database migration is introduced; access-token/auth status remain process-local, while installers use their existing wrapper, Codex config, or Windows User environment destinations for runtime configuration.
- Bash `--jira-api-version` and PowerShell `-JiraApiVersion` default to `legacy` and accept only exact lowercase `legacy` or exact `10.7`. Bash `--jira-access-token-env` and PowerShell `-JiraAccessTokenEnv` default to `JIRA_ACCESS_TOKEN`; these arguments carry environment-variable names, never secret values.
- Legacy installer output contains no access-token key and retains optional username/password-env behavior. Jira 10.7 output contains canonical `JIRA_ACCESS_TOKEN`, no `JIRA_USERNAME`/`JIRA_PASSWORD`, and never sources retired `JIRA_PAT`.
- Input structs must use pointers where omission differs from an explicit zero/false/empty value. Native dynamic JSON maps remain `map[string]any` only where the Jira contract is deployment-dependent.
- All path values pass the existing safe-segment rule before networking. Query arrays use repeated or comma-separated encoding only as the Task 01 matrix specifies for that operation.
- Empty 204 responses produce a success/mutation envelope without JSON decoding. Native response fields are redacted, not normalized away.
- Local `httptest` proves the server emitted the planned HTTP request and handled the response. It does not prove Jira 10.7.4 accepts the request, permissions are sufficient, a plugin is installed, or the legacy host remains compatible.
- The binary can be deployed before cutover with `legacy`; switching to `10.7` is an environment/restart operation after live proof.

## Risks And Recovery

- **Deferred watcher representation ambiguity:** Preserve the documented `userName` future baseline and alternative status in the matrix; it is not current-rollout implementation or UAT scope.
- **Shared client regression:** Preserve old method signatures and run the exact 30-tool/Basic/multipart legacy regression before any live cutover.
- **Secret disclosure:** Keep access tokens private, redact errors, use fixture tokens only in tests, and scan diffs/log output for the fixture and environment variable values. Installer arguments contain only env-var names.
- **Stale cross-mode credentials:** Treat the Jira fixed-key set as installer-managed, capture selected secrets before clearing canonical keys, and prove legacy-to-10.7 and 10.7-to-legacy rewrites remove opposite-mode credentials without deleting unrelated environment values.
- **Registration collision:** Central files have one owner and are integrated only after domain binders compile.
- **Permission/configuration differences:** Jira remains authority; local tests cover wire contracts and live UAT covers actual permissions/plugins/settings.
- **Destructive test cleanup:** Use an existing disposable project and predeclare cleanup for current-roster writes: issues, attachments, comments, and custom fields. Do not run write UAT in production and do not invoke deferred worklog, role-actor, or project mutations.
- **Rollback limitation:** Client mode can return to legacy only if a compatible legacy Jira endpoint still exists; otherwise recovery requires fixing/rolling forward the 10.7 client or a separately owned Jira server recovery.
- **Recovery from a failed task:** Revert only that task's owned files through an authorized, recoverable Git operation; do not reset the workspace or overwrite unrelated user changes. Resume from the last accepted progress row.

## Validation

```yaml
verification_plan:
  objective: Prove local wire/registration compatibility for the legacy 30-tool mode and exact v10.7 36-tool partial-rollout mode, prove both installers emit the approved mode-exclusive configuration contract, then separately prove the registered 10.7 behavior on Jira Data Center 10.7.4 before cutover.
  source_acceptance_criteria:
    - AC-01
    - AC-02
    - AC-03
    - AC-04
    - AC-05
    - AC-06
    - AC-07
    - AC-08
    - AC-09
    - AC-10
    - AC-11
    - AC-12
    - AC-13
    - AC-14
    - AC-15
    - AC-16
    - AC-17
    - AC-18
  environment:
    prerequisites:
      - Go 1.25 toolchain and repository dependencies available.
      - External API source at the approved absolute path for T01.
      - Git Bash on Windows for the Bash installer suite and PowerShell 7 for the PowerShell installer suite.
      - Jira 10.7.4 disposable environment, access token, test user, workflow, attachments, custom-field sandbox, and cleanup authority for current-roster live UAT.
      - Supported legacy Jira endpoint and credentials for legacy-host smoke proof.
    constraints:
      - Tester owns test artifacts and behavioral execution; implementer owns production files and build validation.
      - Access tokens and passwords remain environment-indirected and are never captured in evidence.
      - httptest and MCP SDK evidence is local contract proof, not live Jira proof.
  cases:
    - id: VP-001
      objective: Account for every source and legacy operation in the contract matrix.
      level: contract
      mandatory: true
      setup: [Create the verbatim source copy and compatibility matrix in T01.]
      inputs: Jira 10.7.4 source rows 56-170 and legacy Definitions roster.
      steps: [Compare source and destination hashes, audit each source row, audit all 30 legacy names, scan for unclassified and duplicate-active rows.]
      expected_result: Hashes match; every row/name has one allowed classification/task; no unclassified, unmapped, or duplicate-active row exists.
      evidence_required: [SHA-256 output, matrix audit output, reviewed matrix path.]
    - id: VP-002
      objective: Select versions deterministically without affecting other modules.
      level: unit
      mandatory: true
      setup: [Use table-driven LoadConfig tests.]
      inputs: Unset, legacy, 10.7, and invalid JIRA_API_VERSION with requested/unrequested Jira base URL.
      steps: [Run focused config and module selection tests.]
      expected_result: Unset/legacy selects legacy; 10.7 selects only v10.7; invalid fails static validation; absent base URL remains not requested; Confluence/Bitbucket status is unchanged.
      evidence_required: [Focused go test output.]
    - id: VP-003
      objective: Enforce the mode-specific access-token requirement and retired-key boundary.
      level: unit
      mandatory: true
      setup: [Provide distinct blank and fixture values for JIRA_ACCESS_TOKEN and retired JIRA_PAT without network access.]
      inputs: Legacy and 10.7 config cases including retired-key-only and both-key combinations.
      steps: [Run access-token static-validation tests, inspect getenv calls, and inspect error text.]
      expected_result: Legacy never reads or retains either token key; blank JIRA_ACCESS_TOKEN fails requested 10.7 even when JIRA_PAT is set; a fixture JIRA_ACCESS_TOKEN passes, is the only Bearer value used, and neither fixture appears in error output.
      evidence_required: [Focused go test output, secret fixture scan.]
    - id: VP-004
      objective: Preserve the legacy roster, Basic Auth, session gate, and multipart header.
      level: regression
      mandatory: true
      setup: [Use existing legacy MCP and httptest harness.]
      inputs: Exact 30-name roster, legacy credentials, attachment fixture.
      steps: [Run legacy registration/auth/attachment tests.]
      expected_result: Exactly 30 unique tools register; Basic Auth/session behavior remains; upload sends file field and X-Atlassian-Token nocheck.
      evidence_required: [Legacy package go test output.]
    - id: VP-005
      objective: Prove v10.7 automatic and explicit authentication use only the configured access token.
      level: integration
      mandatory: true
      setup: [Use httptest /myself endpoint and distinct access-token/retired-key fixtures.]
      inputs: Requested 10.7 module and empty jira_authenticate input.
      steps: [Invoke startup AutoAuthenticate, inspect request, invoke tool through MCP SDK, inspect schema/result/error.]
      expected_result: Each validation sends the JIRA_ACCESS_TOKEN fixture as Bearer auth to /rest/api/2/myself; the JIRA_PAT fixture is never used; auth input has no credential properties; no secret appears in result, error, or warning.
      evidence_required: [Module and SDK test output, captured sanitized request metadata.]
    - id: VP-006
      objective: Preserve legacy client calls while sharing response behavior with Bearer calls.
      level: regression
      mandatory: true
      setup: [Use client httptest coverage.]
      inputs: Basic and Bearer fixtures, 200, 204, non-JSON, oversized, and error responses.
      steps: [Run all client tests.]
      expected_result: Old signatures emit Basic; authenticated wrapper emits Bearer; both use identical URL/decode/size/error/redaction behavior; nil authenticator sends no request.
      evidence_required: [Client go test output.]
    - id: VP-007
      objective: Register the exact mutually exclusive Jira rosters.
      level: contract
      mandatory: true
      setup: [Build servers through the actual MCP SDK boundary in both modes.]
      inputs: Legacy and 10.7 configurations.
      steps: [Enumerate names, schemas, annotations, and auth input schema; at the SDK boundary assert IdempotentHint=false for every v10.7 definition with ReadOnlyHint=false.]
      expected_result: Legacy has exactly 30 names; 10.7 has exactly 36 names; no duplicates/version suffixes; the exact 23 T09/T10/T12/T15 names, six legacy-only component/link names, and two user mutations are absent from 10.7; each tool has an output schema and required annotations; every non-read v10.7 tool has IdempotentHint=false.
      evidence_required: [Register and module integration test output.]
    - id: VP-008
      objective: Verify core issue, search, and transition wire contracts.
      level: contract
      mandatory: true
      setup: [Use v10_7 httptest service harness.]
      inputs: Representative create/bulk/get/update/delete/assign/archive/restore/editmeta/createmeta/search/transition calls.
      steps: [Assert method, path, query, exact JSON body, Bearer header, status handling, and invalid-path no-call behavior.]
      expected_result: All fourteen tools match the T06 table; search uses POST and changelog uses expand; no environment ID is synthesized.
      evidence_required: [Focused issue/search test output.]
    - id: VP-009
      objective: Verify all five comment operations.
      level: contract
      mandatory: true
      setup: [Use comment httptest cases.]
      inputs: Pagination/order/expand, visibility present/absent, valid/invalid IDs, 200/201/204.
      steps: [Run focused comment tests.]
      expected_result: Exact paths/queries/bodies and response handling match T07; server-managed fields are not sent.
      evidence_required: [Focused comment test output.]
    - id: VP-010
      objective: Verify attachment behavior and version-specific header values.
      level: regression
      mandatory: true
      setup: [Use v10.7 and legacy multipart httptest cases.]
      inputs: Capability/read/upload/delete plus base64 file fixture.
      steps: [Inspect headers, multipart field, content, filename, Bearer/Basic auth, and response status.]
      expected_result: v10.7 sends multipart file and no-check; legacy sends nocheck; neither sends JSON content type for upload; capability metadata passes through.
      evidence_required: [Focused v10.7 and legacy attachment test output.]
    - id: VP-011
      objective: Preserve the future verification contract for the five deferred worklog operations.
      level: contract
      mandatory: false
      setup: [Reauthorize T09 and implement its worklog contracts before executing this case.]
      inputs: timeSpent, timeSpentSeconds, adjustEstimate, newEstimate, reduceBy, increaseBy, 200/201/204.
      steps: [Run focused worklog tests and compare request bodies/queries.]
      expected_result: Not executed in this rollout; all five worklog names remain deferred and unregistered until T09 is reauthorized and accepted.
      evidence_required: [Focused worklog test output.]
    - id: VP-012
      objective: Preserve the future verification contract for the six deferred watcher/vote operations and watcher baseline decision.
      level: contract
      mandatory: false
      setup: [Reauthorize T10 and implement its watcher/vote contracts before executing this case.]
      inputs: Watcher reads/add/remove, vote reads/add/remove, permission-hidden lists, 204 responses.
      steps: [Inspect query casing, request bodies, headers, redaction, and results.]
      expected_result: Not executed in this rollout; all six watcher/vote names remain deferred and unregistered until T10 is reauthorized and accepted.
      evidence_required: [Focused watcher/vote test output, matrix decision entry.]
    - id: VP-013
      objective: Verify metadata discovery and custom-field creation without cached or hard-coded IDs.
      level: contract
      mandatory: true
      setup: [Use metadata httptest cases.]
      inputs: All six metadata tools and custom-field optional contexts.
      steps: [Inspect paths, body equality, annotations, and native response retention.]
      expected_result: All reads return native redacted IDs/schema; custom-field create sends only caller fields; no cache or environment ID exists.
      evidence_required: [Focused metadata test output.]
    - id: VP-014
      objective: Preserve the future verification contract for nine deferred project reads/roles and three deferred project mutations.
      level: contract
      mandatory: false
      setup: [Reauthorize and accept T12 and T15 before executing this case.]
      inputs: Project list/get/components/paged versions/statuses/roles/actors and create/update/delete.
      steps: [Assert exact request shapes, selectors, status handling, and roster integration.]
      expected_result: Not executed in this rollout; all twelve project names remain deferred and unregistered until T12/T15 are reauthorized and accepted.
      evidence_required: [Focused project test output.]
    - id: VP-015
      objective: Verify user reads and workflow read while excluding user mutations and duplicate workflow tools.
      level: contract
      mandatory: true
      setup: [Use user/workflow httptest cases.]
      inputs: Current/get/search/picker/assignable user and filtered/unfiltered workflow calls.
      steps: [Assert selectors, queries, redaction, read-only intent, and absent mutation names.]
      expected_result: Five user reads and one workflow read match source; create/delete user are absent; transitions/statuses are not duplicated.
      evidence_required: [Focused user/workflow test output.]
    - id: VP-016
      objective: Verify shared error, size, redaction, and pagination semantics.
      level: regression
      mandatory: true
      setup: [Use client and helper table tests.]
      inputs: 400,401,403,404,409,429,5xx, invalid JSON, oversized body, and page shapes values/issues/comments/worklogs.
      steps: [Run focused client/helper tests and inspect envelopes.]
      expected_result: Codes match T16; safe Jira detail is redacted/preserved; 404 remains existence-or-visibility neutral; no auto-pagination occurs; optional page fields may be absent.
      evidence_required: [Client/helper test output.]
    - id: VP-017
      objective: Keep registration, matrix, ADR, architecture, and tool documentation consistent.
      level: contract
      mandatory: true
      setup: [Complete T17 documents and roster.]
      inputs: Exact legacy 30-name roster, exact v10.7 36-name partial-rollout roster, original 59-name contract provenance, deferred 23-name remainder, canonical/retired configuration variables, installer flags, headers, and scope exclusions.
      steps: [Compare registered names and behavior to docs/matrix; scan runtime/docs for JIRA_PAT outside explicit retirement or immutable external-source provenance; scan for stale installer limitations, user mutations, and wrong header values.]
      expected_result: Documents and matrix state the exact executable 30/36 rosters, approved installer interfaces and mode-exclusive credentials, JIRA_ACCESS_TOKEN-only 10.7 runtime behavior, explicit JIRA_PAT retirement without fallback, original 59-name provenance, deferred/unregistered T09/T10/T12/T15 scope, and local-vs-live evidence; no stale or contradictory rollout claim remains.
      evidence_required: [Consistency scan output, reviewed document paths.]
    - id: VP-018
      objective: Pass the repository behavioral test gate.
      level: regression
      mandatory: true
      setup: [All tester-owned artifacts complete.]
      inputs: Entire repository.
      steps: [Run go test ./... -count=1.]
      expected_result: Exit code 0 with no failing package.
      evidence_required: [Full command output and exit code.]
    - id: VP-019
      objective: Pass the production build gate.
      level: functional
      mandatory: true
      setup: [All production changes complete.]
      inputs: cmd/atlassian-mcp.
      steps: [Run go build ./cmd/atlassian-mcp.]
      expected_result: Exit code 0 and binary links successfully.
      evidence_required: [Build command output and exit code.]
    - id: VP-020
      objective: Prove supported behavior on Jira Data Center 10.7.4.
      level: functional
      mandatory: true
      setup: [Provision the disposable 10.7.4 environment and cleanup authority listed above.]
      inputs: Sanitized representative calls for auth, issue/search/transitions, comments, attachments, metadata/custom-field creation, users, and workflow metadata; no deferred tool input.
      steps: [Start in 10.7 mode, inspect the exact 36-name roster, run the registered auth/read/write/domain smoke matrix, and clean every created current-roster artifact.]
      expected_result: Supported calls match expected statuses/results on 10.7.4; cleanup succeeds; discrepancies are resolved through matrix-backed code/test revisions before pass.
      evidence_required: [Sanitized environment version and tool/method/path/status/result/cleanup table for registered domains.]
    - id: VP-021
      objective: Prove legacy compatibility on the currently supported legacy host.
      level: regression
      mandatory: false
      setup: [Provide supported legacy endpoint and environment credentials.]
      inputs: Authentication, get issue, search, one approved additive call, and legacy attachment header observation.
      steps: [Start in legacy mode, inspect exact roster, execute sanitized smoke calls, clean test data.]
      expected_result: Exact 30 tools and legacy auth/header behavior operate on the host; if no host is supplied, result remains unverified and is disclosed.
      evidence_required: [Sanitized host/version and smoke table, or explicit environment-unavailable record.]
    - id: VP-022
      objective: Prove configuration-only cutover and bounded recovery.
      level: functional
      mandatory: true
      setup: [VP-020 passed and approved cutover/recovery environments available.]
      inputs: Legacy and 10.7 environment configurations without secret values.
      steps: [Rehearse version switch/restart/smoke, then restore legacy target/config while it exists; document server rollback limitation.]
      expected_result: Tool names remain canonical, 10.7 uses only JIRA_ACCESS_TOKEN, restart selects the exact 36-tool roster, and client recovery succeeds only against a compatible legacy target without implying Jira server downgrade.
      evidence_required: [Sanitized configuration keys, roster/auth/read/write results, recovery result and limitation.]
    - id: VP-023
      objective: Prove the Bash installer emits mode-exclusive Jira configuration through env-name indirection.
      level: functional
      mandatory: true
      setup: [Run the existing Bash installer suite under Git Bash with isolated fixture destinations and distinct secret sentinels.]
      inputs: Default/explicit legacy, optional legacy username/password-env, 10.7 default/custom access-token-env, invalid version/env name, missing token, retired-key-only, and cross-mode reinstall cases.
      steps: [Run bash tests/installer/install-from-remote_test.sh; inspect generated wrapper and Codex env without printing secret values.]
      expected_result: Only legacy/10.7 are accepted; default is legacy; legacy never reads/emits a token; 10.7 requires the selected env under the documented runtime/install-time conditions, emits only canonical JIRA_ACCESS_TOKEN, rejects username, clears stale legacy/JIRA_PAT keys, and exposes no secret in output.
      evidence_required: [Bash test output and exit code, sanitized generated-key assertions.]
    - id: VP-024
      objective: Prove the PowerShell installer persists mode-exclusive Jira configuration through env-name indirection.
      level: functional
      mandatory: true
      setup: [Run the existing PowerShell installer suite with User environment snapshot/restore and distinct secret sentinels.]
      inputs: Default/explicit legacy, optional legacy username/password-env, 10.7 default/custom access-token-env, invalid version/env name, missing token, retired-key-only, and cross-mode reinstall cases.
      steps: [Run pwsh -NoProfile -File tests/installer/install-from-remote.Tests.ps1; inspect persisted and agent configuration keys without printing secret values; verify cleanup restores the environment.]
      expected_result: Only legacy/10.7 are accepted; default is legacy; legacy never resolves/persists a token; 10.7 requires the selected env, persists only canonical JIRA_ACCESS_TOKEN, rejects username, clears stale legacy/JIRA_PAT keys, and exposes no secret in output.
      evidence_required: [PowerShell test output and exit code, sanitized persisted/generated-key assertions, environment restoration assertion.]
  execution_order:
    - VP-001
    - VP-002
    - VP-003
    - VP-004
    - VP-005
    - VP-006
    - VP-008
    - VP-009
    - VP-010
    - VP-013
    - VP-015
    - VP-016
    - VP-023
    - VP-024
    - VP-007
    - VP-017
    - VP-018
    - VP-019
    - VP-020
    - VP-021
    - VP-022
  non_goals:
    - Treating local httptest or SDK registration proof as live Jira compatibility.
    - Testing Jira Cloud, user mutations, retries, caching, auto-pagination, the six v10.7-excluded legacy tools, or the 23 deferred T09/T10/T12/T15 names.
    - Storing or displaying access-token/password values in artifacts or evidence.
```

### Current Revision Evidence (2026-08-23–2026-08-24)

- Runtime/configuration proof passed for canonical `JIRA_ACCESS_TOKEN`, exact version selection, legacy credential preservation, 10.7 credential exclusion, and `JIRA_PAT` non-fallback behavior. Production references to `JIRA_PAT` remain only for stale installer-managed key cleanup.
- Full Go validation passed after the migration.
- The full Bash installer suite passed in the available environment; 14 jq-dependent cases were explicitly skipped because jq was unavailable and are not represented as executed proof.
- Focused PowerShell argument validation, whitespace, and persisted-Codex configuration checks passed. The complete PowerShell suite is unverified because this host stalled during a Windows User-environment registry write; no assertion failure was observed.
- CR-003 identified whitespace handling and premature token resolution for interactive non-Codex Bash installs. Both fixes passed focused regression: whitespace-only selected tokens are rejected, while interactive non-Codex installs defer token resolution to wrapper runtime.
- CR-004 and CR-005 corrected the operator wording: an interactive non-Codex Bash installation may defer token lookup to its generated wrapper, while its dry run accepts an absent token only because it writes no wrapper or configuration. Final scoped re-review reported no P0-P3 findings.
- Main-agent revalidation passed `go test ./... -count=1`, the full Git Bash installer suite, a PowerShell 10.7 whitespace-token dry run with the expected rejection, `go build ./cmd/atlassian-mcp`, retired-runtime-key scan, and `git diff --check`; the generated verification binary was removed.
- T21 refactor baseline passed focused v10.7 tests and `go build ./cmd/atlassian-mcp`. The accepted layout has root `v10_7` facade files, `common/` service/helpers, and colocated source/tests in `issue/`, `attachment/`, `metadata/`, `user/`, and `workflow/`; root `register_test.go` remains the SDK-boundary roster proof.
- T21 tester evidence passed `go test ./internal/jira/v10_7/... -count=1` and `go test ./... -count=1`; `go build ./cmd/atlassian-mcp`, `git diff --check`, and CodeGraph sync also passed. Scoped review found no P0-P2 runtime or compatibility findings; CR-001 plan-bookkeeping remediation is this recorded evidence.
- Documentation and consistency scans passed for the canonical key, both installer interfaces, mode-exclusive credentials, exact 36/23 roster boundary, and explicit local-vs-live limitations.
- VP-020, VP-021, and VP-022 remain unverified. No live Jira authentication, remote smoke, cutover, or recovery rehearsal occurred.

## Rollout, Observability, Security, And Operations

- Log only module/version selection and sanitized auth failure messages; do not log Authorization headers, request bodies containing secrets, or environment values.
- Existing result envelopes are the observable interface. No metrics/tracing expansion is required for this feature.
- Deploy first in explicit `legacy`, validate the exact roster, then enable `10.7` only in a UAT deployment. Production switch follows VP-020 and VP-022.
- Access-token provisioning, permission scope, rotation, and revocation belong to the deployment operator. Runtime and installer examples name only `JIRA_ACCESS_TOKEN`; the immutable external API source example is provenance, not supported configuration.
- Admin and destructive UAT requires a disposable project and explicit cleanup. A failed cleanup blocks cutover.
- When v10.7 startup validation fails, the module remains registered and emits a sanitized warning; operators use the no-input auth tool after upstream recovery. This preserves current non-fatal startup behavior without accepting runtime secrets.

## Assumptions And Open Questions

Non-blocking implementation assumptions:

- The supplied 10.7.4 Markdown contract is the technical authority for local implementation; Atlassian web documentation is not needed unless the user replaces or supplements that authority.
- The MCP SDK continues deriving an empty input schema from `struct{}` under the pinned v1.6.1 dependency; the SDK-boundary test is authoritative if inference differs.
- `D-WATCHER-01` remains future contract provenance only; it does not authorize implementation, registration, or UAT in this partial rollout.

Open question that blocks VP-020/VP-022 and production cutover but did not block the completed T02/T17/T20 local revision:

1. Who will provision and own the disposable Jira 10.7.4 environment, access token/permissions, test user/workflow/attachment settings, custom-field approval, cleanup, and cutover sign-off for the exact 36-tool roster? If optional legacy live proof is desired, the same handoff must identify a compatible legacy host owner and test data.

## Definition Of Done

- [ ] AC-01 through AC-18 are each backed by the current-rollout mandatory VP evidence mapped above; deferred VP-011/VP-012/VP-014 are not reported as passed.
- [ ] Current-rollout tasks T01-T08, T11, T13, T14, and T16-T20 are complete; T09/T10/T12/T15 remain explicitly deferred future work and are not treated as partial-rollout blockers.
- [ ] Implementer records the post-revision production build separately; the supplied completion evidence confirms full Go validation but does not separately identify the build command/result.
- [ ] Tester reports passing revised mandatory local cases, both installer suites, and full `go test ./...`, with VP-020/VP-021/VP-022 kept separate and unverified.
- [x] CR-003 remediation passed review and focused regression for whitespace rejection and interactive non-Codex deferred token resolution; no blocking review finding remains for the local revision.
- [x] Local v1 release documentation is synchronized across `README.md`, `docs/README.md`, `docs/tools/catalog.md`, `docs/tools/jira.md`, `docs/specs/build-jira-platform-10.7-tools.md`, `docs/specs/jira-10.7-tool-matrix.md`, `docs/architecture.md`, and ADR 0007, including the exact 36/23 boundary and both installer contracts.
- [x] Local secret scans and contract proof show secrets remain external and absent from Git diff, logs, fixtures, plan evidence, and result envelopes; production `JIRA_PAT` use is limited to stale-key cleanup, and no remote authentication is inferred from these checks.
- [ ] VP-020 Jira 10.7.4 UAT and VP-021 compatible legacy-host smoke have observed environment evidence; until then, neither is reported as passed or as live support.
- [ ] Exact 36-tool cutover/recovery rehearsal and current-roster cleanup pass; remaining unavailable optional legacy-host proof is disclosed.
- [ ] Result records verified outcome/limitations and the plan is moved to `docs/plans/completed/`.

## Progress

The orchestrator is the sole owner of this lifecycle ledger. Workers report evidence; they do not create parallel progress, decision, or status documents.

- [x] T01 Contract authority and matrix accepted.
- [x] T02 access-token environment rename and retired-key non-fallback revision accepted locally.
- [x] T03 Shared authentication client accepted.
- [x] T04 Legacy compatibility freeze accepted.
- [x] T05 v10.7 foundation/auth skeleton accepted.
- [x] T06 Core issue/search accepted.
- [x] T07 Comments accepted.
- [x] T08 Attachments accepted.
- [ ] T09 Worklogs deferred future work; not accepted or registered.
- [ ] T10 Watchers/votes deferred future work; not accepted or registered.
- [x] T11 Metadata/custom field accepted.
- [ ] T12 Project reads/roles deferred future work; not accepted or registered.
- [x] T13 User reads accepted.
- [x] T14 Workflow read accepted.
- [ ] T15 Project admin mutations deferred future work; not accepted or registered.
- [x] T16 Error/pagination hardening accepted.
- [x] T17 exact 36-tool roster plus access-token/installer documentation synchronization and consistency proof accepted locally.
- [ ] T18 Go, Bash, build, focused PowerShell validation, and final review passed; 14 jq-dependent Bash cases were skipped and the full PowerShell suite is unverified due a host registry-write stall. VP-020 Jira 10.7.4 UAT and VP-021 legacy-host smoke also remain unverified, so T18 is not accepted.
- [ ] T19 cutover/recovery remains unverified; previous local documentation proof predates the approved installer contract and does not authorize completion.
- [x] T20 Bash and PowerShell Jira mode/access-token-env implementation accepted with full Bash and focused PowerShell evidence; the full PowerShell host suite limitation remains recorded under T18.
- [x] T21 Jira 10.7 functional package layout and colocated-test refactor accepted locally; root facade, exact roster, domain wire contracts, full Go suite, build, and review passed.

## Decisions

- 2026-08-21: Revise the supplied plan in place as one Harness execution plan; keep its T01-T19 decomposition and preserve the source spec unchanged.
- 2026-08-21: Keep `internal/jira/tools` as the physical legacy package. Version isolation, not directory movement, is the observable requirement.
- 2026-08-21: Preserve existing credential-taking client methods and add one authenticated wrapper over the shared response tail.
- 2026-08-21: Include empty-input `jira_authenticate` in the original 59-name v10.7 mapping to preserve the canonical status/recovery affordance without accepting credentials; the current executable subset retains it among exactly 36 names.
- 2026-08-21: Select `userName` query as the future watcher add/remove baseline from the supplied source; alternative add-body/lowercase-query forms remain future live-validation candidates after T10 reauthorization.
- 2026-08-21: Keep registration files under one integration owner; parallel domain tasks own only their domain handler/test files.
- 2026-08-21: Make Jira 10.7.4 UAT and cutover rehearsal mandatory; legacy-host proof is environment-dependent and must be disclosed if unavailable.
- 2026-08-22: T01 evidence accepted: the external API copy hash `4A9EE836AFB70742BB586FDCEC1CE9FE2E77E9C687A7050EC9DDD1BBD16156DD` was verified; the compatibility matrix covers 65 source operations, all 30 legacy tools, and the original exact 59-name v10.7 source mapping. Reviewer CR-001 found 12 noncanonical name cells, and remediation aligned them. Tester reran the exact-set and source/scope audits, `git diff --check`, and `go test ./... -count=1`; re-review found no issues. This historical T01 evidence predates the user-authorized 36/23 partial-rollout split; live Jira 10.7.4 proof remains pending.
- 2026-08-22: T02 evidence accepted: `internal/jira/config.go` adds `APIVersion` values `legacy` and `10.7` plus package-private PAT configuration; `internal/jira/config_test.go` is test-only (`+116/-3`). Tester passed all 9 focused `TestLoadConfig` cases, `go test ./internal/jira -count=1`, `go test ./... -count=1`, and `git diff --check`. Reviewer found no actionable P0-P3 issues. Live Jira authentication remains intentionally pending for T03/T05.
- 2026-08-22: T03 evidence accepted: `internal/jira/auth.go` and the shared client wrapper add Basic/Bearer authentication over one common response tail; client, internal, and full-repository tests passed. Initial review found P1 PAT reflection through arbitrary parsed upstream fields; a code-review regression test and local exact-token sanitization were added, focused/client/internal/full retests passed, and re-review found no findings. No live Jira calls were made.
- 2026-08-23: T04 tester-only evidence accepted: the actual MCP SDK `ListTools` boundary proves the exact 30-tool legacy roster and full canonical output schemas, including `_meta`, nested error, and security annotations. Authentication proof covers Basic `/serverInfo` and `/myself` requests followed by a stored-session business call; multipart proof covers field `file` and `X-Atlassian-Token: nocheck`. Review found two P2 and one P3 test-quality issues; all were remediated and re-review was clean. Focused tools/Jira and full-repository tests passed (321 tests). Evidence is local only; no live host or hosted CI was exercised.
- 2026-08-23: T05 evidence accepted: module and SDK-boundary tests prove mutually exclusive legacy/v10.7 service selection and auth-only v10.7 registration; startup and empty-input revalidation send Bearer auth to `/myself`, and the input schema exposes zero secret fields. Review found a formatting-reachable PAT path and stale `AutoAuthenticate` documentation; remediation removed the reachable PAT data and corrected the comments. Focused regression and full-repository suites passed, and re-review was clean. Evidence is local only; no live Jira was exercised.
- 2026-08-23: T06 evidence accepted: 33 local contract tests pass for the exact 14 issue, transition, and POST-search methods with Bearer authentication, and the full Go suite passes. The shared `PutJSONQuery` primitive was added for the exact PUT `notifyUsers` contract and is covered for Basic and Bearer authentication. Review found P3 unplanned aliases; they were removed and tests passed afterward. Evidence is local only; no live Jira was exercised.
- 2026-08-23: T07 evidence accepted by user ruling: focused comment tests passed and review was clean. Comment success handling retains T03's shared all-2xx behavior. Evidence is local only; no live Jira was exercised.
- 2026-08-23: T08 evidence accepted by user ruling: `JIRA_MAX_ATTACHMENT_BYTES` defaults to 100 MiB and accepts positive decimal overrides; CRLF-tolerant base64 input is bounded before decoding, and filename/path guards reject unsafe input. v10.7 sends `X-Atlassian-Token: no-check`, while legacy retains `nocheck`; the full local suite passed and review was clean. Evidence is local only; no live Jira was exercised.
- 2026-08-23: User directed T09 Worklogs, T10 Watchers/votes, T12 Project reads/roles, and T15 Project admin mutations to be deferred for later execution. They remain unaccepted with their requirements, ownership, dependencies, verification steps, and progress checkboxes unchanged; resume from the existing task definitions when the user reauthorizes them.
- 2026-08-23: T11 evidence accepted: tester passed `go test ./internal/jira/v10_7 -run 'Test.*(Field|IssueType|Priority|Status|Resolution)' -count=1`; the v10.7 suite reported 84 events, the Jira suite 34, and the full repository 428 across 14 packages, with clean diff and gofmt checks. Reviewer reported zero P0-P3 findings and accepted the exact metadata endpoints and custom-field create body, required-field validation, Bearer authentication and redaction, and the domain binder remaining uninvoked pending central registration. Evidence is local only; no live Jira UAT was exercised.
- 2026-08-23: T13 evidence accepted: tester passed `go test ./internal/jira/v10_7 -run 'Test.*User' -count=1` with 25 pass events, plus the v10.7, Jira, and full-repository suites. Review initially found a P2 picker-query and exact-one assignable-context defect; remediation enforced a nonblank picker query and `issueKey`/`project` exclusivity, and final review reported zero P0-P3 findings. The accepted contract covers `username`/`key` exclusivity, Bearer authentication, redaction, and absence of user mutations. The binder was intentionally uninvoked at T13 and is now included by T17 central registration. Evidence is local only; no live Jira UAT was exercised.
- 2026-08-23: T14 evidence accepted: tester passed the focused workflow suite with 3 pass events, plus the v10.7 and full-repository suites. Reviewer reported zero P0-P3 findings and accepted optional `workflowName` exact encoding and omission, Bearer authentication, redaction, and the read-only domain binder. The binder was intentionally uninvoked at T14 and is now included by T17 central registration. Evidence is local only; no live Jira UAT was exercised.
- 2026-08-23: T16 evidence accepted: tester passed `go test ./internal/jira/v10_7 -run 'TestExtractPageItems' -count=1 -v`, `go test ./internal/jira/client ./internal/jira/v10_7 -count=1 -v`, `go test ./... -count=1`, and `git diff --check`, all with exit code 0. Coverage validated the 400/401/403/404/409/429/5xx mappings; PAT and other secret redaction; Basic/Bearer response bounds; invalid JSON; 200/201/202/204 handling; `values`/`issues`/`comments`/`worklogs` page shapes without `total` or `isLast`; actual-returned-count offset advancement; and no automatic page fetching. Reviewer reported zero P0-P3 findings. Evidence is local only; no live Jira UAT was exercised.
- 2026-08-23: User authorized T17 to proceed for this rollout with the exact 36 implemented names: authentication 1, T06 issue/search 14, comments 5, attachments 4, metadata 6, users 5, and workflow 1. The 23 tools owned by T09 Worklogs, T10 Watchers/votes, T12 Project reads/roles, and T15 Project admin mutations are excluded from registration and recorded as deferred. The original exact 59-name contract remains provenance and the deferred task definitions/progress rows remain intact for later reauthorization.
- 2026-08-23: T17 contract-review remediation makes every current-rollout requirement and verification gate use the exact 36 registered names, retains all 23 deferred names explicitly as future work, and requires `IdempotentHint=false` at the MCP SDK boundary for every v10.7 tool with `ReadOnlyHint=false`. No live UAT or cutover claim is made.
- 2026-08-23: T17 accepted after remediation: the MCP surface registers exactly 36 names and excludes all 23 deferred names; `go test ./... -count=1` reported 482 passed, 0 failed, and 3 skipped; `go build ./cmd/atlassian-mcp` exited 0; final code review reported no remaining P0-P3 findings. Evidence is local only.
- 2026-08-23: T18 local execution passed VP-001 through VP-010, VP-013, and VP-015 through VP-018; VP-019 build exited 0. VP-011, VP-012, and VP-014 remain deferred future cases. VP-020 is unverified because no disposable Jira 10.7.4 environment, PAT, test data, or cleanup authority was supplied; VP-021 is unverified because no compatible legacy host or credentials were supplied. No remote Jira call was made.
- 2026-08-23: T19 local configuration selection, exact-roster, PAT-only auth contract, secret-indirection, and bounded recovery-document proof passed. VP-022 and actual startup/live authentication/read/additive-write/legacy-recovery rehearsal remain unverified because the required environments and authority were not supplied. No cutover or remote Jira call occurred; the plan remains active.
- 2026-08-23: Freeze the first Jira 10.7 v1 release boundary at exactly 36 registered tools with the other 23 source-contract names deferred and unregistered. Local verification, build, review, and release documentation passed across `README.md`, `docs/tools/catalog.md`, `docs/tools/jira.md`, `docs/specs/jira-10.7-tool-matrix.md`, and ADR 0007. At that historical baseline, installers lacked Jira mode/token integration and operators had to configure the process directly; the later decision below supersedes that installer limitation. VP-020, VP-021, and VP-022 remain unverified, no remote authentication was attempted, and the plan stays active.
- 2026-08-23: User superseded the former Jira token/install contract. `JIRA_ACCESS_TOKEN` is now the only supported 10.7 runtime token key; `JIRA_PAT` is retired and unsupported with no fallback or precedence behavior. Legacy retains optional username/password-env authentication and must not use a token; 10.7 requires the selected access-token env and must not use legacy credentials.
- 2026-08-23: Add matched installer interfaces: Bash `--jira-api-version`/`--jira-access-token-env` and PowerShell `-JiraApiVersion`/`-JiraAccessTokenEnv`, defaulting to `legacy`/`JIRA_ACCESS_TOKEN` and accepting only `legacy`/`10.7`. Reopen T02, the documentation portion of T17, and T18 local proof; add T20 for both installers. Earlier local evidence remains historical and cannot prove the revised contract; live UAT/cutover remain unverified.
- 2026-08-23: Accept the implemented `JIRA_ACCESS_TOKEN` runtime/installer migration and local T02/T17/T20 evidence. `JIRA_PAT` is retired from runtime/configuration and remains in production only for stale-key cleanup. Full Go and Bash validation passed, with 14 jq-dependent Bash cases skipped because jq was unavailable; focused PowerShell validation, whitespace, and persisted-Codex configuration checks passed.
- 2026-08-23: CR-003 remediation passed for two review findings: whitespace-only token values are rejected, and interactive non-Codex Bash installs defer selected-token resolution until wrapper runtime. The full PowerShell suite remains unverified because the host stalled on a Windows User-environment registry write without an assertion failure. This environment limitation leaves T18 open and does not weaken or satisfy VP-020/VP-021/VP-022.
- 2026-08-24: CR-004/CR-005 documentation remediation separated interactive non-Codex Bash install-time wrapper deferral from dry-run no-write validation. Scoped re-review found no actionable P0-P3 findings. Main-agent rerun passed full Go and Git Bash suites, 10.7 whitespace-token PowerShell dry-run rejection, production build, retired-runtime-key scan, and diff check; generated verification binary was deleted.
- 2026-08-24: T21 refactor accepted after user-approved functional layout: root `v10_7` retains the module-facing service/registration facade; `common` owns reusable service/helpers; issue/search/comment, attachment, metadata, user, and workflow each own colocated source/tests. Full Go test, production build, `git diff --check`, CodeGraph sync, and final review passed; no façade, roster, schema, auth, or HTTP-contract change was found.

## Self-Review Checklist

- [x] Spec coverage: T01-T20 and VP-001-VP-024 preserve the original source mapping while adding the approved auth/install revision and separating current-rollout mandatory proof from deferred future cases.
- [x] Scope consistency: all 23 T09/T10/T12/T15 names, including exactly three future project admin mutations, are deferred and unregistered; custom-field creation stays T11; user mutations and six named legacy tools are absent from v10.7.
- [x] Roster consistency: legacy count 30; executable v10.7 count 36; the original 59-name mapping is provenance only and its exact 23-name remainder is listed as deferred future work.
- [x] Annotation consistency: every current v10.7 tool with `ReadOnlyHint=false` must expose `IdempotentHint=false` at the SDK boundary; no positive mutation-idempotence claim is made without live evidence.
- [x] Interface consistency: legacy client signatures remain credential-taking; only authenticated wrapper methods omit credentials; v10.7 auth input is empty.
- [x] Auth/config consistency: runtime and installers use only `JIRA_ACCESS_TOKEN` for 10.7; `JIRA_PAT` is named only for explicit retirement/provenance checks; legacy and 10.7 outputs are credential-exclusive.
- [x] Installer consistency: Bash and PowerShell expose equivalent version/access-token-env inputs, exact values/defaults, and platform-appropriate secret resolution using existing mechanisms.
- [x] Ownership consistency: central registration files have one integration owner; both parallel groups have disjoint files.
- [x] Evidence consistency: implementer owns build; tester owns tests; local and live claims are separate.
- [x] Environment-limit consistency: jq-dependent Bash skips and the host-level PowerShell registry stall are disclosed separately from passing assertions and from unattempted live proof.
- [x] Retired-key/stale-claim scan and whitespace validation completed after this plan write; remaining `JIRA_PAT` mentions are explicit retirement tests, immutable external-source provenance, or labeled historical evidence.

## Result

The exact 36-tool roster, 23-name deferred boundary, canonical `JIRA_ACCESS_TOKEN` runtime migration, mode-aware Bash/PowerShell installer implementation, and functional Jira 10.7 package layout are complete locally. T02, T17, T20, and T21 are accepted after local review remediation. Main-agent full Go, full Git Bash, PowerShell whitespace dry-run, production build, retired-runtime-key scan, and diff checks passed; T21 additionally passed its package/full Go suites, build, CodeGraph sync, and review. Fourteen jq-dependent Bash cases were skipped because jq was unavailable. Focused PowerShell validation, whitespace, and persisted-Codex configuration checks passed. The complete PowerShell suite is unverified because this host stalled while writing the Windows User-environment registry, not because an assertion failed, so T18 remains open. VP-020 live Jira 10.7.4 UAT, VP-021 compatible legacy-host smoke, VP-022 cutover/recovery rehearsal, and plan completion remain unverified and unclaimed. No remote authentication or cutover was attempted, and the plan stays active.
