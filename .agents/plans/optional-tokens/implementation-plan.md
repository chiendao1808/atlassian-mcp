# Optional setup tokens implementation plan

Save product settings independently of token readiness. Follow the [spec and decisions](spec.md), [tasks](tasks.md) and separate [verification plan](verification-plan.md). Go 1.25, existing packages only. One implementer ships the interaction, validation exception, closing text and documentation together.

```json
{"planning_trace_version":1,"change_map":[
 {"id":"CHG-001","action":"modify","requirement_refs":["REQ-001","REQ-002","REQ-003","REQ-006","REQ-013"],"paths":["internal/setup/signin.go"],"intent":"In askToken, skip and credentialMenu implement DEC-001, DEC-002 and DEC-006. Preserve retrySecret, replacement, masking, environment offers and password behavior."},
 {"id":"CHG-002","action":"modify","requirement_refs":["REQ-004","REQ-005","REQ-006","REQ-011"],"paths":["internal/setup/session.go"],"intent":"Apply DEC-003 in validate and correct the skipped and validation comments. Preserve the original file and runtime validation rules."},
 {"id":"CHG-003","action":"modify","requirement_refs":["REQ-009","REQ-010","REQ-011","REQ-013"],"paths":["internal/setup/report.go"],"intent":"In printClosing and exampleRequest implement DEC-004 and DEC-005, including the empty selection."},
 {"id":"CHG-004","action":"modify","requirement_refs":["REQ-001","REQ-003","REQ-006","REQ-009","REQ-010","REQ-013"],"paths":["README.md","docs/tools/jira.md","docs/tools/bitbucket.md","docs/architecture.md"],"intent":"Publish DEC-007 and the rerun and restart instructions, including the difference between skipping and continuing without checking."}
]}
```

```yaml
preparation_targets: []
no_preparation_rationale: Existing dialogue, save validation, registration, file loading and CLI startup expose every observable outcome. No new PRE interface or outstanding scaffold needs preparation or cleanup.
```

```yaml
knowledge_bootstrap: false
knowledge_targets: []
knowledge_registry_changes: []
no_knowledge_rationale:
  - capability: unmapped
    code: legacy_deferred
    capture_class: legacy
    paths: [internal/setup/signin.go, internal/setup/session.go, internal/setup/report.go, README.md, docs/tools/jira.md, docs/tools/bitbucket.md, docs/architecture.md, internal/setup/signin_test.go, internal/setup/setup_test.go, internal/setup/harness_test.go, tests/cli/main_test.go]
    note: Setup predates this change and has no domain doc; the local Git-ignored registry cannot ship, so README.md and docs/ record the new rule now.
```

**Knowledge limitation for approval.** The pinned policy is v2 auto, not disabled as in earlier packages. Only harness capabilities are indexed. The orchestrator accepts deferral of legacy setup registration because `.gitignore:10` excludes the local `.agents/domain/` tree from the writer's ordinary `git add -A` snapshot. This is an exception to normal v2 capture for new behavior, not a claim that the change is mechanical. Disclose it at approval. Do not defer the product documentation or change the registry or ignore rules.

```yaml
execution_units:
  - unit_id: TASK-002
    state: IMPLEMENTATION
    role: implementer
    required: true
    dependencies: []
    change_ids: [CHG-001, CHG-002, CHG-003, CHG-004]
    paths: [internal/setup/signin.go, internal/setup/session.go, internal/setup/report.go, README.md, docs/tools/jira.md, docs/tools/bitbucket.md, docs/architecture.md]
```

## Boundaries and rollout

- Keep the distinction between initial, replacement and retry input. Reuse `product.secretName`, `setSecret` and `skipped`; do not probe after skipping. Preserve `handleRejected` invalidation and `bind` origin/version checks. `useFile` already loads raw fields and starts a new session; do not persist skip state.
- `ModuleErrors` hides faulty modules from `Lookup`. Filtering token errors alone would suppress CA checks. Apply both file checks and shared and product loaders to the same validation copy with only the blank-token exception; copy each affected pointee before substitution. Keep malformed URLs, unknown versions, incompatible credentials, missing project keys, invalid limits and unavailable CA files fatal. `finish` must still encode the original, register only after validation and preserve partial-failure handling. No edits to `finish.go`, `agents.go`, loaders, config, runtime or tool schemas.
- Use configured products and actual token presence, not sign-in success, for eligibility. Keep existing PATH, failure, numbering, old-variable and agent guidance. Preserve the password sign-in distinction. README: correct prerequisites, step 2, example availability, rerun, rejection help and template wording. Qualify startup requirements in both tool guides and architecture; retain required environment variables and token permissions.
- Release together after fresh verification. Revert code and documentation together if needed. Saved files remain version 1; older setup may require adding omitted tokens before resaving. No automatic restoration of rejected credentials.
