# Installer removal checklist

[Requirements](spec.md) link through the [changes](implementation-plan.md) and [verification cases and obligations](verification-plan.md). Only listed paths are writable in each managed stage.

```json
{"planning_trace_version":1,"tasks":[
 {"id":"TASK-001","state":"PRE_IMPLEMENT_TESTING","role":"tester","dependencies":[],"paths":["internal/setup/registration/agents_test.go"],"change_refs":[],"verification_refs":[],"pre_obligation_refs":["PRE-O-001","PRE-O-002","PRE-O-003","PRE-O-004","PRE-O-005","PRE-O-006","PRE-O-007"]},
 {"id":"TASK-002","state":"IMPLEMENTATION","role":"implementer","dependencies":["TASK-001"],"paths":["scripts/install-from-remote.sh","scripts/install-from-remote.ps1",".github/workflows/release.yml","README.md","docs/codex.md","docs/omp.md","docs/tools/jira.md","docs/decisions/0008-file-config-and-setup.md","docs/specs/SPECS.md","docs/plans/active/release-amd64-artifacts.md","docs/plans/active/build-jira-platform-10.7-tools.md",".goreleaser.yaml"],"change_refs":["CHG-001","CHG-002","CHG-003","CHG-004","CHG-005"],"verification_refs":[],"pre_obligation_refs":[]},
 {"id":"TASK-003","state":"TESTING","role":"tester","dependencies":["TASK-002"],"paths":["internal/setup/registration/agents_test.go","tests/installer/install-from-remote_test.sh","tests/installer/install-from-remote.Tests.ps1"],"change_refs":[],"verification_refs":["VP-001","VP-002","VP-003","VP-004","VP-005","VP-006","VP-007","VP-008","VP-009","VP-010"],"pre_obligation_refs":[]}
]}
```

- [ ] **TASK-001** Under a managed tester claim, extend and format only `TestUnrelatedContentIsPreserved` fixtures. Run the baseline, distinguish expected removal gaps from passing controls and report genuine control failures to the user. Keep both old suites intact.
- [ ] **TASK-002** Deliver the five changes together after PRE. Parse both changed YAML documents as configuration validation and report results; no production Go compile target changed. Do not edit or run tests.
- [ ] **TASK-003** Under a managed tester claim, retain PRE coverage and delete both obsolete suites. Execute all mandatory cases fresh against the resulting tree. Report per-case evidence and any blockers. No tag, push or publication; DEC-007 belongs to the orchestrator after workflow completion.
