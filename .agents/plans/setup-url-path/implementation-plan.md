# Setup URL and PATH implementation plan

Make the request target and credential decision agree, and report the first runnable program. Follow the [spec](spec.md), [tasks](tasks.md) and [verification plan](verification-plan.md). Go 1.25, standard library only. Knowledge policy is disabled.

```json
{"planning_trace_version":1,"change_map":[
 {"id":"CHG-001","action":"create","requirement_refs":["REQ-101","REQ-104","REQ-109"],"paths":["internal/config/url.go"],"intent":"Share ParseBaseURL across setup and loaders."},
 {"id":"CHG-002","action":"modify","requirement_refs":["REQ-101","REQ-103","REQ-104","REQ-105","REQ-109"],"paths":["internal/jira/config.go","internal/confluence/config.go","internal/bitbucket/config.go","internal/setup/probe.go","docs/specs/SPECS.md"],"intent":"Switch all three LoadConfig functions, getJSON and sameServer together. Correct the sameServer comment and add one sentence in section 9.1 that valid base path escapes are kept."},
 {"id":"CHG-003","action":"modify","requirement_refs":["REQ-106"],"paths":["internal/setup/path.go"],"intent":"In findByName only Windows trims and skips empty entries."},
 {"id":"CHG-004","action":"modify","requirement_refs":["REQ-101","REQ-103","REQ-104","REQ-105","REQ-106","REQ-109"],"paths":["internal/config/url.go","internal/jira/config.go","internal/confluence/config.go","internal/bitbucket/config.go","internal/setup/probe.go","docs/specs/SPECS.md","internal/setup/path.go"],"intent":"Only correct accepted review findings within these approved changes."}
]}
```

```yaml
preparation_targets: []
no_preparation_rationale: PRE uses existing dialogues, loaders, clients and lookup. The new parser is tested only after implementation. No scaffold needs cleanup.
```

- `config.ParseBaseURL(raw string) (*url.URL, error)` trims outer whitespace and calls `url.Parse`. Return errors unchanged. Return the parsed URL unchanged if RawPath is empty or matches EscapedPath(). Otherwise Go lost typed escapes when encoding the whole decoded path. Rebuild only RawPath from the original RawPath: retain each validated `%XX` verbatim and encode the intervening text with `url.URL.EscapedPath` on Path. Never clean paths or decode twice.
- Use the same escaped base for requests and comparison. In `getJSON` trim trailing literal slashes from the parsed URL string before appending the endpoint; parse errors mean unreachable. In `sameServer` retain origin normalization and parse-error fallback; compare escaped paths without trailing literal slashes. Explain equivalent raw and encoded spellings versus an encoded slash. Never send repaired requests with the old comparison. Ship and revert CHG-001 and CHG-002 as one commit.
- Keep loader validation, error messages and slash-free bases. Trim outer whitespace **before** removing trailing slashes, not again on text exposed by slash removal (`/wiki /` keeps its inner space). Parse the whole trimmed address first; remove only the literal trailing slash count from Path and any RawPath, never from query or fragment. Update the old trim comments if no longer true. Clients already consume `BaseURL.String()`.
- The file and dialogue checks use `checkURL` on the original input. `session.file` copies `p.url` directly. Leave those paths, display and security documentation alone. No migration. Preserve PATH order, relative lookup, executable checks, file identity, PATHEXT and existing warnings. No change to stored PATH handling.
