# Remove old installers implementation plan

Retire the scripts and their CI dependencies together. Follow the [spec](spec.md), [tasks](tasks.md) and separate [verification plan](verification-plan.md). The current installers already ship alone; no packaging, binary or setup changes are needed.

```json
{"planning_trace_version":1,"change_map":[
 {"id":"CHG-001","action":"remove","requirement_refs":["REQ-001","REQ-005"],"paths":["scripts/install-from-remote.sh","scripts/install-from-remote.ps1"],"intent":"Remove both entry points, without touching tagged copies or installed files. Tester handles the two suite deletions separately."},
 {"id":"CHG-002","action":"modify","requirement_refs":["REQ-002","REQ-005"],"paths":[".github/workflows/release.yml"],"intent":"Limit the three script arrays to surviving files and remove old-only execution and setup per DEC-002."},
 {"id":"CHG-003","action":"modify","requirement_refs":["REQ-005","REQ-006","REQ-007","REQ-008"],"paths":["README.md","docs/codex.md","docs/omp.md","docs/tools/jira.md"],"intent":"Apply DEC-005, drop all old option help and the false safety guarantee, and insert the approved changelog immediately before v1.1.1."},
 {"id":"CHG-004","action":"modify","requirement_refs":["REQ-005","REQ-006","REQ-007"],"paths":["docs/decisions/0008-file-config-and-setup.md","docs/specs/SPECS.md","docs/plans/active/release-amd64-artifacts.md","docs/plans/active/build-jira-platform-10.7-tools.md"],"intent":"Apply DEC-006 to current instructions; identify v1.1.2 as the end of the transition."},
 {"id":"CHG-005","action":"modify","requirement_refs":["REQ-005","REQ-009"],"paths":[".goreleaser.yaml"],"intent":"Replace only release.header with the approved single line under the existing literal block. Keep draft mode and fixed extra_files."}
]}
```

```yaml
preparation_targets: []
no_preparation_rationale: The existing registration test harness, current installers, workflow and documentation expose all checks without scaffolding or cleanup.
```

```yaml
knowledge_bootstrap: false
knowledge_targets: []
knowledge_registry_changes: []
no_knowledge_rationale:
  - capability: unmapped
    code: legacy_deferred
    capture_class: legacy
    paths: [scripts/install-from-remote.sh, scripts/install-from-remote.ps1, .github/workflows/release.yml, README.md, docs/codex.md, docs/omp.md, docs/tools/jira.md, docs/decisions/0008-file-config-and-setup.md, docs/specs/SPECS.md, docs/plans/active/release-amd64-artifacts.md, docs/plans/active/build-jira-platform-10.7-tools.md, .goreleaser.yaml, internal/setup/registration/agents_test.go, tests/installer/install-from-remote_test.sh, tests/installer/install-from-remote.Tests.ps1]
    note: Retiring the legacy installers completes ADR-0008; no indexed capability matches and the Git-ignored domain registry cannot ship, so record removal and compatibility in product docs now.
```

The local index covers harness concerns only. Disclose this deferral at approval; do not edit `.agents/domain/` or ignore rules.

```yaml
execution_units:
  - unit_id: TASK-002
    state: IMPLEMENTATION
    role: implementer
    required: true
    dependencies: []
    change_ids: [CHG-001, CHG-002, CHG-003, CHG-004, CHG-005]
    paths: [scripts/install-from-remote.sh, scripts/install-from-remote.ps1, .github/workflows/release.yml, README.md, docs/codex.md, docs/omp.md, docs/tools/jira.md, docs/decisions/0008-file-config-and-setup.md, docs/specs/SPECS.md, docs/plans/active/release-amd64-artifacts.md, docs/plans/active/build-jira-platform-10.7-tools.md, .goreleaser.yaml]
```

## Edit boundaries (baseline lines)

- Workflow 55: retain `scripts/install.sh tests/installer/install_test.sh`; remove `Old Bash installer tests` (63–64). At 87 and 106 retain `scripts/install.ps1` and `tests/installer/install.Tests.ps1`. Rename 95 to `PowerShell analysis`; remove its env block including comment (97–99), Pester install (103) and invocation (112). Keep `powershell` for parsing and native suite, `pwsh` for PSScriptAnalyzer 1.24.0 per-file error gate, Bash runner, ShellCheck, jq, caches and all downstream jobs.
- ADR-0008: replace follow-up at 47 only. SPECS 22–27,31: remove old addresses and ref rule; 60,67,71: distinguish old Bash wrapper recognition, drop obsolete row and exception. Remove old paths and repair branches in both trees (361–362,380–381,1604–1605,1610–1611). At 812,944 label original plans as historical, removed in v1.1.2. Delete 1619,1938; drop old installer obligations at 1815,1822,1929; update 1960 to current PowerShell tests and 1982 to the saved-copy risk. Keep original section 11 and tasks 21–24 bodies. In each active plan date one note that the old checks no longer apply; keep evidence intact.
- Saved v1.1.0 scripts lack the later Codex guard. Commands fetching from main can fail silently through a Bash pipeline. Keep migration advice prominent; no compatibility wrapper. Hold the tag if any gate fails. Before release, recover by reverting the removal, CI, tests and guidance together; never move an issued tag.
