# Repair checklist

Requirement links follow the [changes](implementation-plan.md), [PRE obligations and final cases](verification-plan.md). Each row lists the full writable scope for that stage.

```json
{"planning_trace_version":1,"tasks":[
 {"id":"TASK-001","state":"PRE_IMPLEMENT_TESTING","role":"tester","dependencies":[],"paths":["internal/setup/signin_test.go","internal/setup/finish_test.go"],"change_refs":[],"verification_refs":[],"pre_obligation_refs":["PRE-O-001","PRE-O-002","PRE-O-003"]},
 {"id":"TASK-002","state":"IMPLEMENTATION","role":"implementer","dependencies":["TASK-001"],"paths":["internal/config/url.go","internal/jira/config.go","internal/confluence/config.go","internal/bitbucket/config.go","internal/setup/probe.go","docs/specs/SPECS.md","internal/setup/path.go"],"change_refs":["CHG-001","CHG-002","CHG-003"],"verification_refs":[],"pre_obligation_refs":[]},
 {"id":"TASK-003","state":"TESTING","role":"tester","dependencies":["TASK-002"],"paths":["internal/setup/signin_test.go","internal/setup/finish_test.go","internal/config/url_test.go"],"change_refs":[],"verification_refs":["VP-001","VP-002","VP-003","VP-004","VP-005"],"pre_obligation_refs":[]},
 {"id":"TASK-004","state":"REMEDIATION","role":"implementer","dependencies":["TASK-003"],"paths":["internal/config/url.go","internal/jira/config.go","internal/confluence/config.go","internal/bitbucket/config.go","internal/setup/probe.go","docs/specs/SPECS.md","internal/setup/path.go"],"change_refs":["CHG-004"],"verification_refs":[],"pre_obligation_refs":[]}
]}
```

- [ ] **TASK-001** Extend the two setup tests against existing interfaces. Record failures and controls on each applicable OS. Keep the tests.
- [ ] **TASK-002** Create only `internal/config/url.go`; modify the other listed files. Build with `go build ./...` for windows/amd64 and linux/amd64. Record exits. No test edits or runs.
- [ ] **TASK-003** Create `internal/config/url_test.go` for the new contract. Extend or correct the setup tests as needed. Run all final cases fresh, including after corrections. Test-only review findings return here.
- [ ] **TASK-004** Conditional only: for accepted production or mixed review findings inside approved requirements, correct only affected paths, preserve the atomic URL change and repeat both builds. Return to TASK-003 and review, not PRE. Scope expansion requires approval.
