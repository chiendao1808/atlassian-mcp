# Setup reorganization

Group setup by dialogue step. Keep unit tests beside the code. Separate whole-program and installer tests. The baseline is `3772f33b778430aff0142684099e989a5b5fe736` on main. Source: the accepted layout and the quick-update brief in `wf_quick_update-0c494efd13cfede21fa8b10937fe2f18`.

```json
{"planning_trace_version":1,"requirements":[
 {"id":"REQ-001","disposition":"change_required","acceptance":"Split setup into entry, session, settings, sign-in, probes, agents, finish, PATH and report files. Keep console and storage OS-neutral. Put tagged console.go, storage.go and system.go in each of internal/setup/platforms/linux and internal/setup/platforms/windows. Keep only two build selectors in platforms. Share PATH comparison in pathlist. Leave registration unchanged."},
 {"id":"REQ-002","disposition":"unchanged","acceptance":"Allow only the mechanical edits and wiring listed in the implementation plan. Keep bodies, comments, operation order, prompts, errors and chains, exit codes, command behavior, settings format, permissions, agent entries and release assets unchanged."},
 {"id":"REQ-003","disposition":"unchanged","acceptance":"Keep all five known defects unchanged, including current save and rollback behavior."},
 {"id":"REQ-004","disposition":"verification_only","acceptance":"Split setup tests by concern. Keep dialogue tests in setup and move TestAddToPath beside the Windows code. Retain every test, full subtest name, assertion and outcome: 39 shared setup tests, 6 Windows, 4 Linux and 7 CLI tests, plus their subtests."},
 {"id":"REQ-005","disposition":"verification_only","acceptance":"Run all whole-program tests in tests/cli against the actual command. Only main.go remains in cmd/atlassian-mcp."},
 {"id":"REQ-006","disposition":"change_required","acceptance":"All four installer tests run from tests/installer with their original names against unchanged scripts. Both CI quality jobs use the new paths everywhere."},
 {"id":"REQ-007","disposition":"unchanged","acceptance":"Keep scripts/, .goreleaser.yaml, docs/plans/completed/, .agents/plans/setup-command/ and .agents/plans/omp-installer/ untouched. Make one local commit after tests and review. Do not push."},
 {"id":"REQ-008","disposition":"regression_only","acceptance":"Production and tests compile and go test ./... passes on Windows and Linux amd64."},
 {"id":"REQ-009","disposition":"change_required","acceptance":"Live instructions and placement contracts describe the new paths. Preserve historical evidence, including release-amd64-artifacts.md baseline lines 629–723."},
 {"id":"REQ-010","disposition":"verification_only","acceptance":"Normal go test caching can reuse a passing tests/cli result on unchanged inputs. Editing, adding or removing a non-test Go file under cmd or internal, including editing main.go alone, or changing go.mod or go.sum must invalidate that result."}
]}
```

Test-only work belongs to TESTING, not production changes. No new dependencies, public APIs, data migration or release changes.

1. A later parallel save can overwrite an earlier save. This is accepted. Keep existing checks; add no conflict handling.
2. Encoded Jira and Confluence URL paths can differ between setup and clients.
3. Command lookup can misidentify the executable or its suffix.
4. A temporary PATH can hide a missing warning for a future shell.
5. Draft identity and release notes are not rechecked before publication.

Items 2–5 belong to later work. No open questions or blockers. Stop for review if moving code requires changing any of these behaviors.
