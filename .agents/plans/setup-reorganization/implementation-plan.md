# Setup reorganization implementation plan

## Quick execution brief

Move existing Go 1.25 code by responsibility without changing behavior. Use the [spec](spec.md), [tasks](tasks.md) and separate [verification plan](verification-plan.md). Sources: the quick-update brief sections 1–5 and the setup, command, installer and quality-job sources at `3772f33`. One production unit keeps the package cutover atomic. No knowledge declaration is needed under the disabled policy.

```json
{"planning_trace_version":1,"change_map":[
 {"id":"CHG-001","action":"modify","requirement_refs":["REQ-001"],"paths":["internal/setup/setup.go"],"intent":"Keep Run, system, construction, runClaude, terminal lifetime and exit mapping. Bind the selected functions and inject the four storage operations."},
 {"id":"CHG-002","action":"create","requirement_refs":["REQ-001"],"paths":["internal/setup/session.go","internal/setup/settings.go","internal/setup/signin.go","internal/setup/agents.go","internal/setup/finish.go","internal/setup/path.go","internal/setup/report.go"],"intent":"Split setup.go at the responsibility boundaries below. Keep internal/setup/probe.go unchanged for step 2."},
 {"id":"CHG-003","action":"create","requirement_refs":["REQ-001"],"paths":["internal/setup/console/terminal.go","internal/setup/platforms/linux/console.go","internal/setup/platforms/windows/console.go"],"intent":"Keep Device, errors, Terminal, input and display in console. Move each native device and its helpers to its OS folder."},
 {"id":"CHG-004","action":"create","requirement_refs":["REQ-001"],"paths":["internal/setup/storage/store.go","internal/setup/platforms/linux/storage.go","internal/setup/platforms/windows/storage.go"],"intent":"Keep the store and errors in storage. Move each OS file intact to its OS folder. Inject its primitives at construction."},
 {"id":"CHG-005","action":"remove","requirement_refs":["REQ-001"],"paths":["internal/setup/terminal.go","internal/setup/store.go","internal/setup/store_windows.go","internal/setup/store_linux.go","internal/setup/platform_windows.go","internal/setup/platform_linux.go"],"intent":"Remove the original files after moving all declarations. Leave no compatibility aliases or forwarding code."},
 {"id":"CHG-006","action":"modify","requirement_refs":["REQ-006"],"paths":[".github/workflows/release.yml"],"intent":"Replace installer test paths in Bash syntax, ShellCheck, both Bash runs, both PowerShell lists, invocation, failure text and Pester (baseline lines 55, 61, 64, 87, 92–93, 106, 112). Change no job behavior."},
 {"id":"CHG-007","action":"modify","requirement_refs":["REQ-009"],"paths":["docs/specs/SPECS.md","docs/architecture.md","docs/plans/active/release-amd64-artifacts.md","docs/plans/active/build-jira-platform-10.7-tools.md"],"intent":"Update the live path contracts and commands below, not historical results."},
 {"id":"CHG-008","action":"create","requirement_refs":["REQ-001"],"paths":["internal/setup/platforms/platforms_linux.go","internal/setup/platforms/platforms_windows.go","internal/setup/platforms/linux/system.go","internal/setup/platforms/windows/system.go","internal/setup/pathlist/pathlist.go"],"intent":"Select one OS at build time. Move system operations to that OS and share the two PATH helpers without a cycle."}
]}
```

```yaml
preparation_targets: []
no_preparation_rationale: PRE runs existing suites at their current paths without scaffolding, edits or cleanup.
```

## Split and wire

- `session.go`: session, product and sign-in state, shared values, dialogue, load, file conversion and validation. `settings.go`: rows, step 1, template, edits and path resolution. `signin.go`: step 2 from stepSignIn through handleUntrusted, including check. `agents.go`: step 3 through planAgents.
- `finish.go`: finish, encodeFile, failure and write in the same order. `path.go`: askPath through nextPath except the two helpers below. `report.go`: printRegistered through printLeftovers, including rerun instructions.

## Allowed edits and exports

Allow file moves, build tags, package clauses, imports, visibility, qualification, gofmt and only the wiring below. Keep comments with their declarations. Preserve bodies, messages, error chains, masking, rollback, permissions and operation order. No changes in `registration/`.

- Imports: `setup` uses `console`, `storage`, `pathlist` and `platforms`. Only `platforms` selects `linux` or `windows`. Both OS packages use `console` and `storage`. Neither neutral package imports setup or platforms. No child imports setup.
- `pathlist` exports only `OnPath` and `SamePathEntry` from setup.go:1556–1569. It imports only the standard library. `askPath` and Windows `addToPath` call `pathlist.OnPath`; `findByName` calls `pathlist.SamePathEntry`. Keep the same private `onWindows` constant (`runtime.GOOS == "windows"`) in setup and pathlist. No duplicate comparison logic.
- `console` exports `Device` (io.ReadWriter, Width, Restore), `Terminal`, `New`, `Text`, `ErrCanceled`, `ErrCannotHide`, `ErrNoTerminal`. Terminal exposes `Printf`, `Line`, `Secret`, `Confirm`, `Choose`, `Discard`, `Interrupted` and `Ctx`. Embed `*console.Terminal` in session. Keep the same context for probes, planning and writes.
- `storage` exports `Store` (Path, Check, Load, Save), `FileStore` with those methods and `Inspect`, `Sync`, `Replace` hooks, `PrivateOps{CreateDir, CreateFile, Inspect, Replace}`, `New(home string, ops PrivateOps) *FileStore`, `ErrSettingsChanged`, `UnsafeError{Path, Reason}`, `UnsafeReason`, `OtherOwner`, `NotPlain`, `OpenToOthers`, `LeftoverError{Path, Earlier}`, `UnverifiedError`. Preserve Error and Unwrap, including nil causes. Use Path() and LeftoverError.Unwrap() instead of exporting file or original.
- `linux` and `windows` each export `OpenConsole` in console.go, `CreatePrivateDir`, `CreatePrivateFile`, `InspectPrivate`, `MovePrivate` in storage.go and `UserEnv`, `UserPath`, `AppendUserPath`, `ReplaceFile`, `Detach` in system.go. Keep signatures, with `console.Device` for the device. Native types implement Read, Write, Width and Restore. Keep device helpers, DLL bindings, expand, addToPath and announceEnvironment private with their users. Keep `ReplaceFile` and `MovePrivate` separate with their comments: Windows keeps existing agent access rules but new private file rules.
- `windows` alone also exports `CurrentUser` for `requirePrivate`. In that Windows-only test import the local package as `winsetup`. The package clause does not bind an import name inside its files, so native code can keep `windows` for `golang.org/x/sys/windows`.
- `platforms` exports only the ten common names above as function variables bound directly to the matching OS functions, with identical signatures. Put `//go:build linux` or `//go:build windows` on each selector and every file in its OS folder. No init, registry or runtime dispatch.
- In setup.go bind the existing system fields, registration Replace and runClaude detach to the selected functions. Keep `newFileStore(home)` as the single assembly point for production and tests. Pass `storage.New` a `storage.PrivateOps` with the four selected functions in the order above. Store the two creators privately and call them at the former direct call sites. Set Inspect and Replace from the other two functions. Keep Sync unchanged. Tests may qualify the same functions, adapt hooks and use exported methods, not change assertions.

## Live references and handoff

Use the tester destinations in TASK-003. Update the spec table and trees, placement contract and creation steps (65–66, 349–352, 1578–1581, 1597, 1639); show CLI placement and leave unrelated entries alone. In the SPECS.md internal tree and architecture line 18 name `internal/setup/console`, `storage`, `pathlist`, `platforms`, `platforms/linux` and `platforms/windows` under setup. Show the selectors and matching three files per OS in the tree. Change only live installer paths in the release plan (90–91, 269–275, 598–600) and Jira plan (340–341, 775, 784–785, 1067, 1076). Line numbers refer to the baseline.

For REQ-010, use the `go help test` rule: a cached result matches only while the module files the test opened stay unchanged. Go records access during `m.Run`, not the earlier build in `TestMain`. All seven CLI tests reach `command` through `run` or `serve`. One call during the run covers the package result. Keep this guard in TASK-003.

Risk: low for a mechanical move. Escalate for a cycle, logic or expectation change, defect fix, wider API, dependency, security, concurrency or release change. Do not ship the intermediate tree. Make one local commit after tests and review. Do not push. Roll back that commit as a whole, with no settings migration.
