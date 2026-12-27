# One-command installation and setup

**Design approved; plan, dependencies and production/test changes pending approval.** A colleague installs one binary, confirms the team settings and signs in without editing environment variables. CI keeps launching the binary directly. Windows and Linux amd64 only. Authority: Q1–Q23 and the source rule, then the approved rules, screens and DA-1–DA-6 below with both amendments applied. The requirement brief supplies the IDs. Other assistant choices, including schema details and implementation mechanisms, are assumptions for review.

## Acceptance

```json
{"planning_trace_version":1,"requirements":[
 {"id":"REQ-001","disposition":"change_required","acceptance":"--config PATH uses only that file for shared, module, startup and omitted authenticate arguments, even against conflicting env."},
 {"id":"REQ-002","disposition":"change_required","acceptance":"Explicit empty path, missing, unreadable, malformed or unsupported file or invalid shared settings: fail nonzero before MCP, safe stderr only, no fallback."},
 {"id":"REQ-003","disposition":"change_required","acceptance":"Only included valid modules register. A bad module value disables that module alone; Bitbucket alone ignores Jira env."},
 {"id":"REQ-004","disposition":"regression_only","acceptance":"No --config means env only, regardless of files; existing env validation and credential fallback still work."},
 {"id":"REQ-005","disposition":"change_required","acceptance":"The program expands a literal leading ~/ in --config on both systems without a shell."},
 {"id":"REQ-006","disposition":"change_required","acceptance":"Both scopes use one versioned plaintext ~/.atlassian-mcp/credentials.json, never a project copy."},
 {"id":"REQ-007","disposition":"change_required","acceptance":"Owner-only storage: verify before secret writes and at destination. Fail closed, clean new secret residue and preserve a prior safe file on failure."},
 {"id":"REQ-008","disposition":"change_required","acceptance":"Setup and server share decoding and validation. Saved files load; setup corrects invalid fields rather than saving them."},
 {"id":"REQ-009","disposition":"change_required","acceptance":"Support Jira 10.7 or legacy, Confluence and Bitbucket alone or together; never two Jira rosters."},
 {"id":"REQ-010","disposition":"change_required","acceptance":"Interactive English Settings, Sign in, Agents. No terminal: stderr and 1. Bad options: 2. Cancellation: restore console and exit 130. No writes before step 3 Enter and remaining decisions; then credentials, agents, PATH."},
 {"id":"REQ-011","disposition":"change_required","acceptance":"Warn once before first credential input, not on saved-only rerun; separately before each legacy Jira or Confluence password prompt."},
 {"id":"REQ-012","disposition":"change_required","acceptance":"Mask typed and pasted secrets with one star per character, stored values with ****. Support Backspace and PowerShell 5.1 paste per rules 9–11. Discard queued answers. No secret in output, errors or logs; fail closed if masking fails."},
 {"id":"REQ-013","disposition":"change_required","acceptance":"Skipped Basic username or blank new password skips the check and stores no password; registration and later explicit authentication work."},
 {"id":"REQ-014","disposition":"change_required","acceptance":"TLS verification defaults off with S11 on each review; template can enable it. Confirm disabling with default no. CA rows only when on; support S10 recovery."},
 {"id":"REQ-015","disposition":"change_required","acceptance":"Ask for a local team file or manual entry. Apply provided shared fields, including on explicit reload. Reject unknown or secret fields without values and repeat prompt. Never publish real templates."},
 {"id":"REQ-016","disposition":"change_required","acceptance":"Enter confirms visible URLs. Redisplay the whole list after every edit; no credential prompt or authenticated request for an unconfirmed destination. Bind secrets to URL and Jira version."},
 {"id":"REQ-017","disposition":"change_required","acceptance":"Suggest known Jira name to Confluence and as unverified Bitbucket user; allow edit or none."},
 {"id":"REQ-018","disposition":"change_required","acceptance":"Clean rerun takes two Enters. Keep masked values, allow replacement and explicit password removal. Changing URL or Jira mode requires fresh credentials unless restored to saved binding before save. Keep other edits on backtracking."},
 {"id":"REQ-019","disposition":"change_required","acceptance":"Offer matching env credentials by name only, default yes. Never remove them; print platform removal steps for found variables even after decline."},
 {"id":"REQ-020","disposition":"change_required","acceptance":"Check each credential immediately. Retry rejected secret first; Enter opens options. Allow explicit unchecked continuation for network, unexpected and certificate failures, not redirects. Show unchecked products before save."},
 {"id":"REQ-021","disposition":"change_required","acceptance":"Enter accepts detected agents. Allow numbers, names or none; show chooser if none found. Only selected agents change. Report partial results and exit 1 on agent failure."},
 {"id":"REQ-022","disposition":"change_required","acceptance":"Default user, offer project only as alternative. Use README locations. No project folder default at home."},
 {"id":"REQ-023","disposition":"change_required","acceptance":"Only the new project entry is guaranteed portable: atlassian-mcp with literal --config and ~/.atlassian-mcp/credentials.json, no personal path, URL, username or token. Print S14 token review advice under each changed project file only."},
 {"id":"REQ-024","disposition":"change_required","acceptance":"Auto-replace recognized legacy entries. For other atlassian entries show program name only, ask after save selection, default no. Declining preserves them."},
 {"id":"REQ-025","disposition":"change_required","acceptance":"Preserve unrelated servers, settings, arrays and Unicode. On malformed target exclude that agent and redisplay step 3 before writes. Never echo external command output."},
 {"id":"REQ-026","disposition":"change_required","acceptance":"Remove old managed Codex project env and token on migration; advise rotation if ever committed."},
 {"id":"REQ-027","disposition":"change_required","acceptance":"Require install.ps1 and install.sh as exact release assets reachable via releases/latest/download/."},
 {"id":"REQ-028","disposition":"change_required","acceptance":"Resolve latest once at execution, not generation. Use one tag for binary and manifest, or honor -ReleaseTag / --release-tag."},
 {"id":"REQ-029","disposition":"change_required","acceptance":"Thin scripts fetch, verify, install and invoke setup; failed download or checksum leaves installation unchanged. Under irm | iex report failure or refusal and return without closing PowerShell."},
 {"id":"REQ-030","disposition":"change_required","acceptance":"Before replacement require a bounded successful top-level --help advertising setup on the verified candidate. No setup probe. Refuse old builds with a pinned legacy link."},
 {"id":"REQ-031","disposition":"change_required","acceptance":"Reinstall replaces the binary but skips setup whenever the personal config exists, leaving its bytes alone."},
 {"id":"REQ-032","disposition":"change_required","acceptance":"On Windows lock failure keep the old binary usable, tell the user to close the agent, kill nothing."},
 {"id":"REQ-033","disposition":"change_required","acceptance":"After step 3 Enter, ask only for missing Windows User PATH entry, default yes, append once after agents. Linux prints missing export only. Warn if project launch needs PATH; give runnable rerun commands."},
 {"id":"REQ-034","disposition":"change_required","acceptance":"Keep both old URLs functional with a deprecation notice in the first setup release; retire them in the following release, not this change."},
 {"id":"REQ-035","disposition":"change_required","acceptance":"Every module in setup and both server modes rejects redirects changing scheme, host or effective port before the next request; same-origin redirects still work."},
 {"id":"REQ-036","disposition":"change_required","acceptance":"Blocked redirects including HTTP to HTTPS require final base URL correction. S09 shows only scheme, host and port of target, no default. Server diagnostics show no URL. Release notes explain this break."},
 {"id":"REQ-037","disposition":"change_required","acceptance":"Ship the redirect guard and setup in the same first release."},
 {"id":"REQ-038","disposition":"change_required","acceptance":"Passing Go, Bash and PowerShell automated checks required. Record the user's real runtime trial separately as pending until reported."}
]}
```

## Proposed v1 files

Illustrations only; `.example` hosts and dummy values. Personal file (all optional tuning shown):

```text
{
  "version": 1, "tlsVerify": false, "logLevel": "info",
  "connectTimeout": "5s", "requestTimeout": "60s", "maxResponseBytes": 10485760,
  "jira": {"url":"https://jira.example", "apiVersion":"10.7", "token":"dummy-j", "caFile":"", "maxAttachmentBytes":104857600},
  "confluence": {"url":"https://wiki.example", "username":"lee", "password":"", "caFile":""},
  "bitbucket": {"url":"https://git.example", "projectKey":"APP", "token":"dummy-b", "userSlug":"lee", "caFile":""}
}
```

For legacy replace Jira's version and token with `"apiVersion":"legacy", "username":"lee", "password":""`. A local team template distributed privately:

```text
{
  "version":1, "tlsVerify":true,
  "jira":{"url":"https://jira.example", "apiVersion":"10.7"},
  "confluence":{"url":"https://wiki.example"},
  "bitbucket":{"url":"https://git.example", "projectKey":"APP"}
}
```

One strict UTF-8 JSON object; require integer version 1, reject duplicate, null, unknown or mistyped fields and trailing content. Template has only the illustrated keys. Modules optional; setup requires at least one. Included modules require an absolute HTTP(S) URL without userinfo, query or fragment. Require explicit Jira version, nonblank tokens for 10.7 and Bitbucket and a Bitbucket project key. Legacy and Confluence may omit password; require username with a password. Reject wrong-mode credential fields. Slug and per-module CA paths optional. Preserve tuning on rerun; positive durations and byte limits follow existing validators. Structural/shared failures stop loading; module semantic errors isolate. MCP stdout remains protocol only.

## Approved terminal rules

1. There are three steps: Settings, Sign in, Agents. Text is plain ASCII with no color or cursor movement. Aim for 80 columns; paths and commands may be longer.
2. `[value]` is what Enter accepts. Enter keeps or accepts what is shown, but it never replaces another tool's entry, turns TLS verification off or discards a damaged file. Those use `[y/N]` or a safe `[1]`.
3. In a list, Enter continues and a number changes one row. After each change the whole list is shown again, so the user always confirms the final URLs.
4. The word `none` clears an optional value or turns a product off. `-` is not used. `none` has no special meaning in a masked prompt, because it could be a real password.
5. A list hides rows that do not apply:
   - Version, key and credential rows appear only for products in use.
   - CA file rows appear only when TLS verification is on.
   - Credential rows appear only when a credential is saved.
6. Agents are chosen by number. Names are also accepted, in any letter case.
7. File paths may be relative, start with `~`, or have quotes around them (Windows "Copy as path" adds quotes).
8. A wrong answer gets one line and the same prompt again, for example `Type a number from 1 to 6, or press Enter.`
9. Each typed or pasted character shows one `*`. A saved value always shows `****`. Backspace works.
10. **Pasting must work in the PowerShell 5.1 console.** Right-click and Ctrl+V should both paste. In raw mode this console can pass Ctrl+V as a control character ([CPython report](https://github.com/python/cpython/issues/81607)). Never count that character as part of the secret. If Ctrl+V cannot be supported, print: `Ctrl+V does not work here. Right-click to paste.`
11. Discard waiting input after a masked prompt, after a connection check, and before each save or `[y/N]` prompt. An extra Enter or pasted line must not answer the next question.
12. Show the plaintext warning once, before the first credential prompt. Show the password warning before each product's password prompt.
13. Offered environment values name the variable, never the value.
14. Each credential is checked right after it is entered. Jira's username is then ready to suggest for Confluence and Bitbucket.
15. A rejected credential asks for that secret again. Pressing Enter there opens other options.
16. The user can go back through "Change settings" in any problem menu, or "Connection settings" in step 3. Values stay in memory. A credential is dropped only if its URL or Jira version changed.
17. If the user returns to the saved URL and version before saving, the saved credential applies again.
18. Nothing is written before Enter in step 3. Questions about existing entries and PATH come after that Enter but still before any write.
19. Write order: credentials file, agents, PATH.
20. Ctrl+C, Ctrl+D or a closed input stops setup and restores the console. During the write phase, finish the current file, stop, and list what was done and not done.
21. Printed commands must work as shown. Use `atlassian-mcp setup` only if it is on PATH; otherwise print the full path.

| Exit code | Meaning |
|---|---|
| 0 | Saved, and every selected agent was registered. Declined agents and unchecked connections are allowed |
| 1 | Error, or at least one agent failed |
| 2 | Wrong command options |
| 130 | Cancelled |

22. `install.ps1` must not call `exit` when run through `iex`, because that closes the user's window. It prints the message and returns.

## Approved screens

Later screens show only the part that differs. Product names, paths and variable names change to match the case. Hosts, names and release versions are examples. Text after prompts illustrates input. DQ-1: Enter confirms URLs.

### S01. Common path with template, Windows

```text
PS C:\work\app> irm https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.ps1 | iex
Downloading atlassian-mcp v1.2.0 ... done
Checking the download ... done
Installed C:\Users\lee\.local\bin\atlassian-mcp.exe

atlassian-mcp setup
Press Enter to accept what is shown. Press Ctrl+C to stop.

Step 1 of 3: Settings
Team template file (press Enter if you do not have one): C:\Users\lee\Downloads\team.json

  1. Jira URL               https://jira.company.example
  2. Jira version           10.7
  3. Confluence URL         not used
  4. Bitbucket URL          https://git.company.example
  5. Bitbucket project key  APP
  6. TLS verification       off
Warning: TLS verification is off. Credentials could be stolen on the network.
Your credentials will be sent to these URLs. Check them now.
Press Enter if they are correct, or type a number to change one:

Step 2 of 3: Sign in
Warning: Credentials are saved as plain text. Any program you run can read them.
File: C:\Users\lee\.atlassian-mcp\credentials.json
What you type or paste shows as *. Right-click to paste.

Jira (https://jira.company.example)
  Get a token in Jira: your avatar > Profile > Personal access tokens.
  Token: ********************************************
  Checking ... Signed in as lee.

Bitbucket (https://git.company.example)
  Get a token in Bitbucket: your avatar > Manage account > Personal Access Token.
  To work on pull requests, the token needs Repository write.
  Token: ********************************************
  Checking ... Connected.

Step 3 of 3: Agents
  1. Agents               Codex, Cursor (found on this computer)
  2. Use in               all your projects
  3. Bitbucket user       lee (from Jira, not checked)
  4. Connection settings  Jira, Bitbucket
Press Enter to save, or type a number to change one:
Add C:\Users\lee\.local\bin to your user PATH?
This lets you run atlassian-mcp by name. [Y/n]:

Saved C:\Users\lee\.atlassian-mcp\credentials.json
Codex   registered
Cursor  registered
PATH    updated

Done. Next:
  1. Close and reopen Codex and Cursor.
  2. Ask your agent: "Show my open Jira issues."
To change settings later, open a new terminal and run: atlassian-mcp setup
```

On Linux, omit "Right-click to paste." The example request depends on the products in use:
- **Jira:** as shown.
- **Confluence only:** `"List the Confluence spaces."`
- **Bitbucket only:** `"List the open pull requests in <repository>."`

**Changing a row in step 3:**

```text
Press Enter to save, or type a number to change one: 1

  1. Claude Code
  2. Codex        found
  3. Cursor       found
  4. Kiro
  5. OMP
Agents to set up, for example 2,3 (none = no agents) [2,3]: 2

Press Enter to save, or type a number to change one: 3
The user name is the last part of your Bitbucket profile address: /users/<name>
It is used to approve pull requests.
Bitbucket user (none = leave empty) [lee]: lee.nguyen
```

If no agent is found, print `No supported agent was found on this computer.` and show the agent list directly, with no default.

### S02. Manual entry

```text
Step 1 of 3: Settings
Team template file (press Enter if you do not have one):
Type the address of each product. Press Enter to skip a product.
Jira URL: jira.company.example
The URL must start with https:// or http://.
Jira URL: https://jira.company.example
Jira version (10.7 = token, legacy = user name and password) [10.7]:
Confluence URL:
Bitbucket URL: https://git.company.example
Bitbucket project key: APP
```

The S01 settings list follows. If every product is skipped: `Enter at least one URL.`

If a URL uses `http://`, add this line under the list: `Warning: The Jira URL uses http. Your credentials are sent without encryption.`

**Turning TLS verification off** when a template or saved file has it on:

```text
Turn off TLS verification? Credentials could be stolen on the network. [y/N]:
```

### S03. Legacy Jira or Confluence, with a password

```text
Jira (https://old-jira.company.example)
  User name (press Enter to sign in later): lee
  Warning: Your password is saved in the same plain text file.
  Press Enter to leave it out. You then give it to your agent when you sign in.
  Password: ************
  Checking ... Signed in as lee.
```

For Confluence, suggest the known Jira username: `User name (none = sign in later) [lee]:`

### S04. Blank password

```text
  Password:
  Not checked. No password is saved.
```

A skipped username gives the same result line. The closing message adds:

```text
Confluence has no saved password. Ask your agent to sign in to Confluence, or
run setup again to save a password.
```

### S05. Rerun, keep all values

```text
Step 1 of 3: Settings (saved)

  1. Jira URL               https://jira.company.example
  2. Jira version           10.7
  3. Jira token             ****
  4. Confluence URL         https://wiki.company.example
  5. Confluence user name   lee
  6. Confluence password    ****
  7. Bitbucket URL          https://git.company.example
  8. Bitbucket project key  APP
  9. Bitbucket token        ****
 10. TLS verification       off
 11. Load a team template
Warning: TLS verification is off. Credentials could be stolen on the network.
Your credentials will be sent to these URLs. Check them now.
Press Enter to keep all values, or type a number to change one:

Step 2 of 3: Sign in
Jira (https://jira.company.example)
  Using the saved token.
  Checking ... Signed in as lee.
Confluence (https://wiki.company.example)
  Using the saved password.
  Checking ... Signed in as lee.
Bitbucket (https://git.company.example)
  Using the saved token.
  Checking ... Connected.
```

Step 3 follows. A clean rerun needs two Enters. The plaintext warning appears only if a credential is entered.

Row 3 or 9 opens `New Jira token (press Enter to keep the saved one):`. Row 6 opens:

```text
Confluence password:
  1. Keep the saved password
  2. Enter a new password
  3. Remove the saved password
Choose [1]:
```

If a registered agent is deselected: `OMP keeps its current entry. Setup does not remove entries.`

### S06. Change a URL

```text
Press Enter to keep all values, or type a number to change one: 1
Jira URL (none = do not use Jira) [https://jira.company.example]: https://jira-new.company.example
The saved Jira token is for the old URL. You will enter a new one in step 2.
```

The full list is shown again without the Jira token row. Step 2 then asks for the token as in S01.

### S07. Rejected credential

```text
  Token: ********************************************
  Checking ... Rejected (401). The token may be wrong, expired or revoked.
  Token (press Enter for other options):

  1. Enter the token again
  2. Change settings
  3. Stop without saving
  Choose [1]:
```

For a password, the username is not asked again:

```text
  Checking ... Rejected (401). The user name or password is wrong.
  Password for lee (press Enter for other options):

  1. Enter the password again
  2. Change the user name
  3. Continue without a saved password
  4. Change settings
  5. Stop without saving
  Choose [1]:
```

From the second rejected Jira password, add:

```text
  Jira may block sign-in after several failed tries.
  Sign in to Jira in your browser first, then try again here.
```

### S08. Network failure

```text
  Checking ... Could not reach https://jira.company.example.
  Is your VPN on?
  1. Try again
  2. Continue without checking
  3. Change settings
  Choose [1]:
```

After option 2, step 3 shows `Not checked: Jira. It may not work until you can reach it.` The same menu covers other failures, with this first line:

```text
  Checking ... Jira gave an unexpected answer (404).
  Use the base address only, without a page path.
```

### S09. Blocked redirect

```text
  Checking ... Stopped. This address redirects to a different one:
    from  http://jira.company.example
    to    https://jira.company.example
  Your token was not sent to the second address.
  Enter the final base address of Jira. Ask your team if you are not sure.
  Jira URL (none = do not use Jira): https://jira.company.example
  The URL changed. You will enter the token again.
```

The settings list is shown again for confirmation. Show only scheme, host and port of the redirect target, never its path or query. Do not offer it as a default, because it may be a login page or a hostile host. This failure cannot be saved unchecked.

### S10. Certificate failure, TLS verification on

```text
  Checking ... The server certificate is not trusted.
  1. Enter a CA file (your IT team can give you this file)
  2. Try again
  3. Continue without checking. Jira will not work until this is fixed.
  4. Change settings
  Choose [1]:
  CA file for Jira: C:\certs\company-ca.pem
  Checking ... Signed in as lee.
```

If the file is wrong: `Cannot read a certificate from this file.` When TLS verification is on, the settings list also shows `Jira CA file   system default` for each product.

### S11. TLS warning

One line, shown with the settings list whenever verification is off:

```text
Warning: TLS verification is off. Credentials could be stolen on the network.
```

### S12. Matching old environment credential

```text
Jira (https://jira.company.example)
  Found JIRA_ACCESS_TOKEN in your environment for this URL.
  Use it? [Y/n]:
  Checking ... Signed in as lee.
```

The closing message adds this on Windows, listing only variables that were found:

```text
Your old environment variables are still set. The registered agents do not need
them now. Keep them if another tool uses them. To remove them, run:
  [Environment]::SetEnvironmentVariable('JIRA_ACCESS_TOKEN', $null, 'User')
  [Environment]::SetEnvironmentVariable('JIRA_BASE_URL', $null, 'User')
```

On Linux:

```text
Your old environment variables are still set. The registered agents do not need
them now. Keep them if another tool uses them. To remove them, delete their
"export" lines from your shell profile (for example ~/.bashrc), then open a new
terminal: JIRA_ACCESS_TOKEN, JIRA_BASE_URL
```

These instructions are printed even if the user declines the value.

### S13. Existing `atlassian` entry

```text
Cursor already has an "atlassian" entry that this tool did not create.
  File:     C:\Users\lee\.cursor\mcp.json
  Program:  docker
Replace it? The old entry will be lost. [y/N]:
Cursor was not changed.
```

Show only the program name, because arguments may contain secrets. Entries from the old installer are replaced without a question and reported as `Codex   registered (replaced the old entry)`.

If an agent file is not valid, step 3 is shown again without that agent:

```text
Cursor cannot be set up. This file is not valid JSON:
  C:\Users\lee\.cursor\mcp.json
Setup will not change it. Fix the file, then run setup again.
```

### S14. Project scope

```text
Press Enter to save, or type a number to change one: 2
Use in:
  1. All your projects (user scope)
  2. One project only (project scope). Setup adds an entry to this project's
     agent files. The new Atlassian entry contains no URL, user name or token.
Choose [1]: 2
Project folder [/home/lee/work/app]:
```

If the current folder is the home folder, there is no default. After saving, on Linux without PATH:

```text
Saved /home/lee/.atlassian-mcp/credentials.json
Codex   registered in /home/lee/work/app/.codex/config.toml
Before you commit this file, check it for tokens from other tools.

Warning: atlassian-mcp is not on your PATH. Codex cannot start it in this
project until you add this line to your shell profile (for example ~/.bashrc):
  export PATH="$HOME/.local/bin:$PATH"

Done. Next:
  1. Add the line above, then open a new terminal.
  2. Close and reopen Codex.
  3. Ask your agent: "Show my open Jira issues."
Teammates who use this project must also install atlassian-mcp.
To change settings later, run: ~/.local/bin/atlassian-mcp setup
```

Print the commit warning below each changed project file, never an unchanged file. If an old Codex token was removed from the project file:

```text
Removed an old token from /home/lee/work/app/.codex/config.toml.
If that file was ever committed, revoke the token and create a new one.
```

### S15. PATH

Windows, user scope: as in S01. Windows, project scope:

```text
Add C:\Users\lee\.local\bin to your user PATH?
Agents in this project cannot start atlassian-mcp without it. [Y/n]:
```

If declined, print `PATH was not changed.` For project scope, add the same warning as S14. Skip the question if the folder is already on the user PATH.

Linux, user scope, only when it is missing:

```text
To run atlassian-mcp by name, add this line to your shell profile
(for example ~/.bashrc), then open a new terminal:
  export PATH="$HOME/.local/bin:$PATH"
```

### S16. One agent fails

Exit code 1.

```text
Saved C:\Users\lee\.atlassian-mcp\credentials.json
Codex        registered
Claude Code  FAILED: the "claude" command returned an error

Setup is not complete. Your settings are saved.
  1. Check that this command works: claude --version
  2. Open a new terminal and run: atlassian-mcp setup
     Press Enter to keep your saved values.
Codex is ready after you close and reopen it.
```

If the old Claude Code entry was already removed, add `Its old "atlassian" entry was removed.` Never print the output of the external command.

### S17. Unsafe file permission

Exit code 1. If the folder already exists, check it before asking for credentials, and check again at save.

```text
Setup cannot save your credentials safely. Other users may be able to read:
  C:\Users\lee\.atlassian-mcp
No new credentials were saved.
Rename or delete this folder, then run setup again.
```

On Linux the last line is replaced by:

```text
Run these commands, then run setup again:
  chmod 700 ~/.atlassian-mcp
  chmod 600 ~/.atlassian-mcp/credentials.json
```

- If the folder has another owner, say so and do not print the `chmod` lines.
- If earlier safe settings exist, print `Your earlier settings were not changed.` and do not suggest deleting the folder.

**Damaged saved file:**

```text
Cannot read your saved settings:
  C:\Users\lee\.atlassian-mcp\credentials.json
  1. Stop. Do not change the file.
  2. Start again. The file is replaced when you save.
Choose [1]:
```

### S18. No terminal

Exit code 1, written to stderr.

```text
Setup needs an interactive terminal. No settings were saved.
On Windows, use PowerShell. In CI, do not run setup: start atlassian-mcp with
environment variables.
```

If input cannot be hidden: `Setup cannot hide what you type in this terminal. No settings were saved.`

### S19. Cancel

Exit code 130.

```text
Setup stopped. No settings were saved.
To start again, run: & "C:\Users\lee\.local\bin\atlassian-mcp.exe" setup
```

On a rerun, the first line is `Setup stopped. Your earlier settings were not changed.`

### S20. Update when settings exist

```text
Downloading atlassian-mcp v1.3.0 ... done
Checking the download ... done
Updated atlassian-mcp to v1.3.0. Your settings were not changed.
Close and reopen your agents to use the new version.
To change settings or add an agent, run: atlassian-mcp setup
```

### S21. Old release refused

```text
atlassian-mcp v1.1.0 does not support this installer. Nothing was changed.
To get the latest release, run the install command without -ReleaseTag.
To install v1.1.0, use the old installer with -ReleaseTag v1.1.0:
  https://raw.githubusercontent.com/chiendao1808/atlassian-mcp/v1.1.0/scripts/install-from-remote.ps1
```

On Linux, use `--release-tag` and the `.sh` address.

### S22. Locked `.exe`

```text
Cannot replace atlassian-mcp.exe because it is in use. Nothing was changed.
  1. Close all your coding agents (Claude Code, Codex, Cursor, Kiro, OMP).
  2. Run the install command again.
```

### S23. Download problems and old installer notice

```text
The download is damaged or was changed. Nothing was installed.
Run the install command again. If this repeats, tell the maintainer.
```

```text
Cannot download from github.com. Nothing was installed.
Check your internet connection or proxy, then run the install command again.
```

Old installer, on stderr:

```text
This installer is deprecated and will be removed in a later release.
Use the new one: https://github.com/chiendao1808/atlassian-mcp/releases/latest
```

### S24. Invalid template

```text
Team template file (press Enter if you do not have one): team.json
Cannot use this file: "jira.token" is not allowed.
A team template must not contain tokens or passwords. Tell the person who sent it.
Team template file (press Enter if you do not have one):
```

Other reasons, each followed by the same prompt:

```text
File not found: C:\work\app\team.json
Cannot use this file: it is not valid JSON.
Cannot use this file: unknown field "jira.color".
Cannot use this file: "jira.url" must start with https:// or http://.
Cannot use this file: its version is not supported. Update atlassian-mcp first.
```

Never print a rejected value.

## Approved design decisions and remaining assumptions

**Approved:** DA-1 immediate checks; DA-2 Enter selects the displayed agents; DA-3 PATH and matching environment offers default yes; DA-4 an explicitly loaded template replaces only supplied shared fields; DA-5 setup may show the target origin, server errors no URL; DA-6 token guidance as in S01, with **Personal Access Token** at every Bitbucket token prompt. The actual Bitbucket menu label remains a user runtime check.

**Assumptions for plan review** where not settled above:

- **A1–A3:** Only a valid legacy marker or exact legacy shape **and** known command proves ownership. Otherwise ask. Use standard process variables then Windows User values per complete source, never parse the Linux wrapper. Suggest the legacy username or 10.7 `myself.name` after success; otherwise leave blank. Bitbucket's authenticated dashboard does not prove identity: say “Connected”, never claim the slug is verified.
- **A4–A8:** Retire old URLs after the transition release; link to the scripts present in `v1.1.0` for older builds, subject to the plan's release access check. Use the absolute installed executable for user scope. Warn when project PATH lacks it. Config existence alone skips setup, even after registration failed; print the rerun command.
- **A9 (DA-1):** Check immediately on entry or reuse. Classify 401/403 and anonymous Confluence as S07. Blank Basic skips. S08/S10 permit explicit unchecked continuation; S09 requires correction and reconfirmation, never offline save.
- **A10 (DA-4):** Start from saved settings, overlay explicitly chosen template fields, then allow edits. Compare normalized scheme, host, effective port and context path (ignore trailing slash only). Keep saved credentials for unchanged or restored bindings; never mix sources. Offer matching environment only for missing credentials, not to bypass required re-entry after a change or explicit removal. Use S05's visible password actions.
- **A11–A13:** Tuning from file only. Apply rules 5, 9–13 and S24. For S05 select edits in Settings and collect replacement secrets in Sign in after list confirmation.
- **Other proposals:** use `~/.local/bin` on both platforms and a TOML parser for safe conflict handling. Review dependency choices in the [plan](implementation-plan.md). No open product question blocks review.

**Conflicts C1–C6:** narrowly supersede ADR-0002/0004 disk bans while keeping in-memory session replacement; correct security and architecture claims; extend exact release lists and SPECS for two new script names and temporary legacy URLs. Env compatibility concerns source only, not unsafe redirects. File errors are fatal, module errors remain isolated.

**Accepted risk:** any program running as you, including an agent, can read the plaintext file. TLS verification off permits interception; the redirect guard cannot prevent it. HTTP itself is unencrypted. No uninstall/export, profiles, token indirection, unattended setup, local scope, keychain, encryption, macOS or ARM. No release tag stamped into scripts.
