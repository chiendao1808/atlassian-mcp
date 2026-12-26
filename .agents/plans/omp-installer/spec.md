# Register Atlassian MCP with OMP

Both remote installers gain a fifth agent. A bad selected JSON target must not leave Claude registration changed. Acceptance follows the approved design and requirement brief; Main's minor calls below settle implementation boundaries. No open questions.

```json
{"planning_trace_version":1,"requirements":[
 {"id":"REQ-001","disposition":"change_required","acceptance":"Accept omp alone (no other agents) or in comma lists; collapse duplicates, reject mixed aliases both/all/none. Accept OMP/Omp on PowerShell. Include omp in Bash help, both prompts and invalid-name choices."},
 {"id":"REQ-002","disposition":"change_required","acceptance":"all selects Claude, Codex, Cursor, Kiro and OMP; both remains Claude and Codex only; none registers nothing."},
 {"id":"REQ-003","disposition":"change_required","acceptance":"User writes OMP only to ~/.omp/agent/mcp.json. Ignore profiles, OMP_PROFILE, PI_PROFILE, PI_CODING_AGENT_DIR and PI_CONFIG_DIR."},
 {"id":"REQ-004","disposition":"change_required","acceptance":"Project and local each write OMP only to <project>/.omp/mcp.json; no home writes for OMP."},
 {"id":"REQ-005","disposition":"change_required","acceptance":"mcpServers.atlassian has exactly type=stdio, command=absolute installed atlassian-mcp-run wrapper (Bash) or atlassian-mcp.exe (Windows), args=[]; no credentials copied into JSON."},
 {"id":"REQ-006","disposition":"change_required","acceptance":"On insert and replace preserve unrelated JSON values including $schema, enabledServers, disabledServers, other servers, arrays and non-ASCII text."},
 {"id":"REQ-007","disposition":"change_required","acceptance":"Identical OMP entry succeeds without rewriting. A different entry fails unchanged with --replace / -Replace guidance unless authorized; replacement changes only that entry."},
 {"id":"REQ-008","disposition":"change_required","acceptance":"Bash without jq rejects OMP before install/config writes naming jq and OMP; non-JSON selections still work. No jq requirement on Windows."},
 {"id":"REQ-009","disposition":"change_required","acceptance":"After successful OMP registration including no-op, warn with /mcp enable atlassian iff the user disabledServers array contains atlassian. Never change that list."},
 {"id":"REQ-010","disposition":"change_required","acceptance":"Malformed JSON, non-object root or mcpServers, directory target or unaccepted conflict for any selected OMP, Cursor or Kiro stops with nonzero status before any claude invocation or agent config writes. Existing bytes and absent paths stay unchanged."},
 {"id":"REQ-011","disposition":"verification_only","acceptance":"Both installer harnesses exercise selection through failure ordering, including updated all and valid names; missing jq is Bash-only. Local PowerShell proof must not touch persistent User settings."},
 {"id":"REQ-012","disposition":"change_required","acceptance":"README describes both interfaces, five-agent all, scope table, jq and replace; link docs/omp.md covering default paths, ignored profiles and four overrides, entry, secrets, merge, replacement and warning."}
]}
```

## Main's calls

- Preflight after path resolution, before Codex, by read-only reuse of merge logic. Binary, Bash wrapper and Windows User settings may already have changed. No install-wide transaction or CLI rollback; dry-run still validates arguments only.
- At every scope consult only the user OMP file for the warning. Missing, unreadable/malformed advisory file or non-array list means silence, not failure. At user scope invalid target JSON still fails. Project lists cannot trigger a warning.
- PowerShell 5.1/7: read UTF-8 and write BOM-less UTF-8 for merged Cursor, Kiro and OMP JSON. Existing Codex TOML and generated Claude JSON encoding limitations remain.
- Otherwise follow Cursor/Kiro conventions, including existing home resolution. No adapter redesign, profile discovery, automatic enabling, server changes or release changes.
- **Requires user approval:** Defer knowledge capture for existing installer agent registration, which has no registry entry. Git ignores `.agents/domain`, so the harness cannot deliver those files. Keep the user-facing rules in `README.md` and `docs/omp.md`.
