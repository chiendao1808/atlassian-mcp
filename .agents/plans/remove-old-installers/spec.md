# Retire the old installers in v1.1.2

Remove the deprecated download commands, not the ability to migrate existing installations. REQ numbers follow AC 1–10 in the removal brief. Baseline: `f7f6740`. No open questions.

```json
{"planning_trace_version":1,"requirements":[
 {"id":"REQ-001","disposition":"change_required","acceptance":"Neither install-from-remote script nor either dedicated suite exists in the release tree."},
 {"id":"REQ-002","disposition":"change_required","acceptance":"Release CI runs both current installer suites, syntax checks and analyzers without removed paths, Pester or INSTALLER_TEST_ISOLATE_USER_ENV."},
 {"id":"REQ-003","disposition":"regression_only","acceptance":"Setup replaces unchanged legacy entries and recognized marked Codex and Claude Code project entries without consent prompts. Foreign entries remain distinct. Preserve unrelated OMP and Kiro data per DEC-004."},
 {"id":"REQ-004","disposition":"unchanged","acceptance":"For a release without setup both current installers refuse without changes and print the platform's pinned v1.1.0 script URL."},
 {"id":"REQ-005","disposition":"change_required","acceptance":"Outside plan directories only pinned fallback URLs and assertions, recognition markers and fixtures, migration and release notices, the completed ADR follow-up and historical SPECS examples retain the old names."},
 {"id":"REQ-006","disposition":"change_required","acceptance":"Current guidance identifies removal, replacement and safe migration. It never promises that saved copies or v1.1.0 stop safely after setup."},
 {"id":"REQ-007","disposition":"change_required","acceptance":"The Jira migration link reaches the original README heading. Edited Markdown preserves local destinations and anchors."},
 {"id":"REQ-008","disposition":"change_required","acceptance":"v1.1.2 leads the README changelog with the breaking removal and optional token saving. Earlier entries remain unchanged."},
 {"id":"REQ-009","disposition":"change_required","acceptance":"The release header announces removal and replacement, optional tokens and the exact positive redirect warning. No current deprecation promise remains in the header or draft."},
 {"id":"REQ-010","disposition":"verification_only","acceptance":"Preserve the seven-file and binary version gates. After green main CI, the orchestrator tags that commit v1.1.2; GitHub publishes exactly DEC-007's assets and both binaries report atlassian-mcp 1.1.2."}
]}
```

## Decisions

- **DEC-001** Delete, without shims. Implementer removes the scripts; tester removes only their two suites in TESTING, after preserving product coverage.
- **DEC-002** Remove only obsolete CI inputs, runner and dependencies. Keep job identities, Windows PowerShell 5.1 tests, both analyzers, inventory, draft checks and publish guards.
- **DEC-003** No Go production, `install.sh`, `install.ps1` or surviving installer test edits. Keep old registration recognition, credential cleanup and pinned v1.1.0 links. Removal does not uninstall anything.
- **DEC-004** Extend `TestUnrelatedContentIsPreserved`: OMP insert and replacement retain `$schema`, enabled and disabled lists, other servers, Unicode and date-like strings; Kiro retains another server and root settings. These are passing PRE controls. Report a genuine failure to the user as a production finding, not permission to change setup.
- **DEC-005** Keep `Move from the old installers`. Name both removed scripts and v1.1.2; replace commands fetching from `main`. Keep three steps: install and run setup to replace old entries and offer environment credentials; remove environment variables only if no other tool needs them, using setup's instructions; revoke and replace tokens ever committed in project Codex config. Warn here and in the Codex guide: do not run a saved copy or the v1.1.0 script after setup; it can add a second Codex entry and make the file invalid. Keep downgrade and CI environment guidance. Remove the OMP old-installer section; retain Jira's migration link and token warning. Use the copy below.
- **DEC-006** Record completion in one ADR follow-up line. Correct only current SPECS statements and distinguish history. Add one dated supersession note per affected active plan; no rewriting historical checks or results.
- **DEC-007** Release operations are outside the package. After workflow completion require successful CI on the exact main SHA, including ShellCheck, PSScriptAnalyzer and GoReleaser checks/snapshot. Tag only that SHA; GitHub validates the draft on Ubuntu and Windows and publishes automatically. Require the approved header, checksums, both `--version` outputs and exactly `install.sh`, `install.ps1` plus `atlassian-mcp_1.1.2_` followed by each of `linux_amd64`, `windows_amd64.exe`, `checksums.txt`, `linux_amd64.sbom.json`, `windows_amd64.sbom.json`. Record hosted evidence separately; local checks cannot prove publication.

### README changelog copy

```markdown
### v1.1.2

- **Breaking:** removed `install-from-remote.sh` and `install-from-remote.ps1`. Commands that download them from `main` no longer work. Use the [install command](#install). Setup still replaces the entries of the old installers.
- Setup can save the Jira 10.7 and Bitbucket settings without a token. The product works after you add the token.
```

### Release header (one line)

```text
The old installers install-from-remote.sh and install-from-remote.ps1 are removed. Use install.ps1 or install.sh. Setup can now save Jira 10.7 and Bitbucket settings without a token. All clients block redirects that change scheme, host or port. Set each base URL to its final address, including HTTPS.
```
