# OMP installer delivery

Execute in order. Requirement links follow the [changes](implementation-plan.md) and [verification obligations and cases](verification-plan.md); each stage owns only its listed files.

```json
{"planning_trace_version":1,"tasks":[
 {"id":"TASK-001","state":"PRE_IMPLEMENT_TESTING","role":"tester","dependencies":[],"paths":["tests/install-from-remote_test.sh","tests/install-from-remote.Tests.ps1"],"change_refs":[],"verification_refs":[],"pre_obligation_refs":["PRE-O-001","PRE-O-002","PRE-O-003","PRE-O-004","PRE-O-005","PRE-O-006","PRE-O-007"]},
 {"id":"TASK-002","state":"IMPLEMENTATION","role":"implementer","dependencies":["TASK-001"],"paths":["scripts/install-from-remote.sh","scripts/install-from-remote.ps1","README.md","docs/omp.md"],"change_refs":["CHG-001","CHG-002","CHG-003","CHG-004","CHG-007"],"verification_refs":[],"pre_obligation_refs":[]},
 {"id":"TASK-003","state":"TESTING","role":"tester","dependencies":["TASK-002"],"paths":["tests/install-from-remote_test.sh","tests/install-from-remote.Tests.ps1"],"change_refs":[],"verification_refs":["VP-001","VP-002","VP-003","VP-004","VP-005","VP-006","VP-007","VP-008"],"pre_obligation_refs":[]}
]}
```

- [ ] **TASK-001** — Isolate PowerShell first, review the redirect, then extend the focused cases and capture baseline failures against unchanged installers. Record missing docs by inspection. No production edits.
- [ ] **TASK-002** — After PRE, implement both adapters, preflight and preservation together. Update public guides in the same unit. Supply syntax evidence.
- [ ] **TASK-003** — Run the selected cases after implementation using isolated fixtures. Compare results with acceptance, check public guides and report CI-only gaps separately. Never relax a baseline to make production pass.
