# Optional token checklist

[Requirements](spec.md) are linked through the [changes](implementation-plan.md) and [verification cases and obligations](verification-plan.md). Paths are exact stage write boundaries. Existing checks outside them are read-only.

```json
{"planning_trace_version":1,"tasks":[
 {"id":"TASK-001","state":"PRE_IMPLEMENT_TESTING","role":"tester","dependencies":[],"paths":["internal/setup/signin_test.go","internal/setup/setup_test.go","internal/setup/harness_test.go"],"change_refs":[],"verification_refs":[],"pre_obligation_refs":["PRE-O-001","PRE-O-002","PRE-O-003","PRE-O-004","PRE-O-005"]},
 {"id":"TASK-002","state":"IMPLEMENTATION","role":"implementer","dependencies":["TASK-001"],"paths":["internal/setup/signin.go","internal/setup/session.go","internal/setup/report.go","README.md","docs/tools/jira.md","docs/tools/bitbucket.md","docs/architecture.md"],"change_refs":["CHG-001","CHG-002","CHG-003","CHG-004"],"verification_refs":[],"pre_obligation_refs":[]},
 {"id":"TASK-003","state":"TESTING","role":"tester","dependencies":["TASK-002"],"paths":["internal/setup/signin_test.go","internal/setup/setup_test.go","internal/setup/harness_test.go","tests/cli/main_test.go"],"change_refs":[],"verification_refs":["VP-001","VP-002","VP-003","VP-004","VP-005","VP-006","VP-007","VP-008"],"pre_obligation_refs":[]}
]}
```

- [ ] **TASK-001** Extend the existing harness and dialogues for token omission, rejection, validation, rerun and closing. Record the behavior gaps and passing controls. Keep the tests. No production edits.
- [ ] **TASK-002** After PRE, deliver all four changes as one unit. Keep setup-only validation isolated and update all four docs. Format changed production Go files and compile `go build ./internal/setup ./cmd/atlassian-mcp`; report exit and documentation coverage. No test edits or test runs.
- [ ] **TASK-003** Extend the CLI startup test for the two missing runtime cases. Execute the selected verification plan fresh, including the PRE cases and documentation inspection. Report results per case without secret values. Repeat affected checks fresh after corrections; approval is required for scope or intent changes.
