# Setup and release repairs

Repair defects 2–8 and close gaps a–c on main at `87be227ec83d19419a39301cf0056bc976397ef4`. Source: the bug brief, observed reproductions and user decisions in `wf_bug_resolving-b37764396dc6035ce4bbdf3eceb595cc`. The decisions below supersede the brief where they differ.

```json
{"planning_trace_version":1,"requirements":[
 {"id":"REQ-201","disposition":"change_required","acceptance":"Setup and all three configured clients send the same escaped context path, including encoded slashes with or without trailing literal slashes."},
 {"id":"REQ-202","disposition":"unchanged","acceptance":"Preserve raw Jira and Confluence IDs, literal dot segments and query encoding. Bitbucket still takes encoded endpoints."},
 {"id":"REQ-301","disposition":"change_required","acceptance":"The first runnable file in PATH and Windows PATHEXT order decides. A preceding .com or a Linux executable named only atlassian-mcp.exe requires a full command."},
 {"id":"REQ-302","disposition":"unchanged","acceptance":"Recognize the same file through links, Windows case and quoting, and a newly added folder unless another match wins."},
 {"id":"REQ-401","disposition":"change_required","acceptance":"For later Windows runs and project warnings use stored machine then user PATH after writes. Missing values are empty. Process PATH decides only what works here, not what persists."},
 {"id":"REQ-402","disposition":"change_required","acceptance":"Either stored read failing means unknown. Make no claim either way. Show the full command and, for project agents, the conditional advice below."},
 {"id":"REQ-403","disposition":"change_required","acceptance":"On Linux add conditional profile advice only for registered project agents when the current terminal finds this program. Keep existing advice for missing and shadowed commands."},
 {"id":"REQ-501","disposition":"change_required","acceptance":"Publish only by the same nonempty release ID from both successful draft validators, never by tag lookup."},
 {"id":"REQ-502","disposition":"change_required","acceptance":"Keep hash checks. Immediately before PATCH require that ID, draft state, exact tag, redirect note and just-verified asset names and IDs. Send the checked body and verify the response."},
 {"id":"REQ-601","disposition":"change_required","acceptance":"Reject a returned name containing the submitted secret or Base64 of user:password, padded or not, ignoring case, directly or after one percent decode. No length floor. Clear it before display, suggestion, saving or sending as an identity."},
 {"id":"REQ-602","disposition":"change_required","acceptance":"Allow a name equal to the entered user name ignoring case, even if the password overlaps."},
 {"id":"REQ-603","disposition":"change_required","acceptance":"Apply the echo check separately to redirect scheme, host and port. Also hide a host contained in the secret. Always show http, https and the entered host. Replace each hidden part with ?. Never follow a blocked redirect."},
 {"id":"REQ-701","disposition":"change_required","acceptance":"All three save errors may deny saving new credentials only if untouched is true and no LeftoverError has Earlier false. Keep the separate earlier-settings condition and cleanup instructions."},
 {"id":"REQ-801","disposition":"change_required","acceptance":"Both old installers distinguish quoted bracket keys from table headers. Reject actual inline conflicts and existing entries before writing. Preserve unrelated keys, quoted headers and managed blocks."},
 {"id":"REQ-901","disposition":"verification_only","acceptance":"A current-user-owned file and folder with protected null DACL each fail private access inspection as OpenToOthers."},
 {"id":"REQ-902","disposition":"verification_only","acceptance":"Both installer README checks require the positive redirect claim and reject the negated sentence."},
 {"id":"REQ-903","disposition":"verification_only","acceptance":"Build the CLI test binary offline with a compatible local Go, private home and temp, no personal Go settings, filled caches and unchanged build-input tracking."},
 {"id":"REQ-904","disposition":"change_required","acceptance":"By user decision the coming release has seven files: two amd64 binaries, their two SBOMs, both installers and one manifest hashing both binaries and both scripts. No Debian package or Debian SBOM. Keep their lines commented and historical evidence intact."}
]}
```

## Changed screens

Examples use `lee` and Codex. Use the actual quoted command, folder and registered project names in setup order: Claude Code, Codex, Cursor, Kiro and OMP all use the plain name. Join with commas and final `and`, e.g. `Claude Code and Codex`. Substitute that list for **each** `Codex` below. No project notice for user scope, failed-only or empty registration.

**Linux project, found here.** Old: no notice. New:

```text
Setup cannot check the PATH that Codex will get. If Codex cannot start
atlassian-mcp in this project, add this line to your shell profile
(for example ~/.bashrc), then open a new terminal:
  export PATH="$HOME/.local/bin:$PATH"
```

**Windows project, stored PATH unknown.** Old: silence or a definite missing/other warning and repair step. New, instead of either verdict and its step:

```text
Setup cannot check the PATH of new terminals. Codex can start atlassian-mcp in
this project only if this folder is on your PATH:
  C:\Users\lee\.local\bin
```

**Wrong or missing command.** Old: no warning when a shortcut or temporary entry masked the problem. New: existing applicable warning, folder and first step, for example:

```text
Warning: atlassian-mcp is not on your PATH. Codex cannot start it in this
project until you add this folder to your user PATH:
  C:\Users\lee\.local\bin
  1. Add the folder above, then open a new terminal.
```

```text
Warning: Another atlassian-mcp comes first on your PATH. Codex cannot start this one in this
project until this folder comes first on your PATH:
  C:\Users\lee\.local\bin
  1. Put the folder above first on your PATH, then open a new terminal.
```

Linux `.exe` alone: old silence → existing missing warning and step:

```text
Warning: atlassian-mcp is not on your PATH. Codex cannot start it in this
project until you add this line to your shell profile (for example ~/.bashrc):
  export PATH="$HOME/.local/bin:$PATH"
  1. Add the line above, then open a new terminal.
```

In Linux user scope only the existing missing-command advice applies: `To run atlassian-mcp by name, add this line to your shell profile` then `(for example ~/.bashrc), then open a new terminal:` and the export above. No new text when found. The short rerun hint then relies on this terminal's PATH.

- Old `To change settings later, run: atlassian-mcp setup` → `To change settings later, run: & "C:\Users\lee\.local\bin\atlassian-mcp.exe" setup` or `To change settings later, run: ~/.local/bin/atlassian-mcp.exe setup` for the misses above. The same full form replaces `To change settings later, open a new terminal and run: atlassian-mcp setup` on unknown or shadowed stored PATH. If only the stored PATH finds this file, use that new-terminal sentence instead of the full form. If both find it, keep the short `run:` form.
- Incomplete setup: `Open a new terminal and run: atlassian-mcp setup` ↔ `Run: & "C:\Users\lee\.local\bin\atlassian-mcp.exe" setup` (Linux example `Run: ~/.local/bin/atlassian-mcp.exe setup`). A definite project warning changes `Codex is ready after you close and reopen it.` or `Claude Code and Codex are ready after you close and reopen them.` to `After step 1, close and reopen Codex.` with the actual list. Reverse when the warning clears. Conditional notices add no numbered step. Keep `To start again, run:` and `To finish, run:` on current-terminal lookup; replace the short command there too if actual file order requires it.

**Sign-in.** Old `Checking ... Signed in as <echo>.` → existing S08 (use Confluence for a Confluence answer):

```text
  Checking ... Jira gave an unexpected answer (200).
  Use the base address only, without a page path.
  1. Try again
  2. Continue without checking
  3. Change settings
  Choose [1]:
```

After continuing, old silence → `Not checked: Jira. It may not work until you can reach it.` (or `Not checked: Jira, Confluence. They may not work until you can reach them.` for both). `User name (none = sign in later) [<echo>]:` → `User name (press Enter to sign in later):` without another suggestion. `Bitbucket user       <echo> (from Jira, not checked)` → `Bitbucket user       not set` and `Bitbucket user (none = leave empty) [<echo>]:` → `Bitbucket user (none = leave empty):` without a chosen user. S09 `to    https://<echo>.example` → `to    https://?`; `<echo>://other.example` → `?://other.example`; `https://other.example:<echo>` → `https://other.example:?`. Keep safe parts, default-port omission and the redirect refusal.

**Save failure.** If the claim is not proven, `Setup did not overwrite it. No new credentials were saved. Run setup again.` → `Setup did not overwrite it. Run setup again.` General and unsafe failures: `No new credentials were saved.` → omit that line. Keep `Your earlier settings were not changed.` where true and the deletion warning with its path.

**Old installers.** Previously accepted conflicts now stop with the existing `<path> gives mcp_servers an inline value, so no server can be added; change it to [mcp_servers.NAME] tables, then run: atlassian-mcp setup` or `<path> already has an atlassian entry that this installer did not create; to change it, run: atlassian-mcp setup`. A harmless quoted key previously gave the latter error; now neither error appears.

## Limits

No open questions. Concurrent overwrite (defect 1) stays accepted. No changes to setup storage or registration, the new installers or their wording, completed plans or earlier planning packages. Open observation only: authenticate tools can return server-controlled identity fields; this repair covers setup, not tool results. No settings migration or live publication.
