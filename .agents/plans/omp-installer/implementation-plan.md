# OMP installer implementation plan

**Goal:** Deliver the [spec](spec.md) through existing Bash/jq and PowerShell JSON adapters. Today Claude remove/add/get runs before Cursor/Kiro validation; file rollback cannot undo it. Validate first rather than trying to undo external registrations. Follow [tasks](tasks.md) and the separate [verification plan](verification-plan.md).

```json
{"planning_trace_version":1,"change_map":[
 {"id":"CHG-001","action":"modify","paths":["scripts/install-from-remote.sh","scripts/install-from-remote.ps1"],"requirement_refs":["REQ-001","REQ-002","REQ-003","REQ-004","REQ-005","REQ-008","REQ-009"],"intent":"Extend usage, prompts, normalize_agents / Normalize-Agents, flags/reset, all, valid choices and final dispatch guard. Extend Bash early jq check. Resolve OMP via config_paths / Get-ConfigPaths; use Cursor-shaped wrapper/exe entry, not Kiro fields. After success only, check exact user-list membership for selected OMP, including no-op."},
 {"id":"CHG-002","action":"modify","paths":["scripts/install-from-remote.sh","scripts/install-from-remote.ps1"],"requirement_refs":["REQ-005","REQ-006","REQ-007","REQ-010"],"intent":"At configure_agents / Configure-Agents entry after paths, check all selected JSON merges before Codex or Claude. Use merge_mcp_json / Merge-McpJson with actual command and replace policy; discard preview, accept status 2 / null as no-op. Keep existing write order then append OMP via configure_json_agent or atomic PS writer with backup/rollback."},
 {"id":"CHG-003","action":"modify","paths":["README.md"],"requirement_refs":["REQ-012"],"intent":"Update current overview, merge text, scope table, links, examples and both option/restart sections. Distinguish both, all, Bash jq and both replace switches. Leave historical notes intact."},
 {"id":"CHG-004","action":"create","paths":["docs/omp.md"],"requirement_refs":["REQ-012"],"intent":"Follow docs/kiro.md brevity. Document scope and overrides, exact entry, wrapper vs Windows User environment/restart, no secrets, conflict/no-op, and manual enable command."},
 {"id":"CHG-007","action":"inspect","paths":[],"requirement_refs":["REQ-011"],"intent":"Consume tester baseline for both interfaces; only tester owns harness edits."}
]}
```

## Constraints and release

Share validation and actual merge semantics. Preserve existing structural rejections (including root arrays before PowerShell pipeline unrolling). For OMP compare JSON values independent of key order, with case-sensitive strings and exact keys/array types; avoid PowerShell's case-insensitive serialized comparison. Do not redefine legacy adapter equality. Use explicit UTF-8 reads and opt the three merged JSON writes into BOM-less .NET encoding inside `Write-FileAtomically`, retaining temp/ACL/backup behavior. Keep advisory reads separate from errors on selected targets. No concurrent-edit guarantee between check and write.

Ship installers and docs together after focused acceptance and CI. For unrelated write failures retain existing file restoration; inspect external Claude and install state separately. To withdraw, revert the delivery as a unit; never remove existing user settings automatically.

```yaml
preparation_targets: []
no_preparation_rationale: Existing CLI and fixture runners expose all behavior; tester adds isolation in PRE without a production scaffold or cleanup.
```

```yaml
execution_units:
  - unit_id: TASK-002
    state: IMPLEMENTATION
    role: implementer
    required: true
    dependencies: []
    change_ids: [CHG-001, CHG-002, CHG-003, CHG-004, CHG-007]
    paths: [scripts/install-from-remote.sh, scripts/install-from-remote.ps1, README.md, docs/omp.md]
```

## Knowledge declaration

```yaml
knowledge_bootstrap: false
knowledge_targets: []
knowledge_registry_changes: []
no_knowledge_rationale:
  - capability: unmapped
    code: legacy_deferred
    capture_class: legacy
    paths: [scripts/install-from-remote.sh, scripts/install-from-remote.ps1, tests/install-from-remote_test.sh, tests/install-from-remote.Tests.ps1]
    note: Existing installer agent registration has no registry entry. Capture is deferred because Git ignores .agents/domain and the harness cannot deliver it.
  - capability: unmapped
    code: no_capability
    capture_class: non_capability
    paths: [README.md, docs/omp.md]
    note: Public usage guides explain installer behavior without defining a separate capability.
```
