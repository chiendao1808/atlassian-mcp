# 0008 Settings File, Setup Command and Installer Transition

Date: 2026-12-27

## Status

Accepted

Supersedes only the bans on saving credentials to disk in [0002](0002-session-scoped-jira-basic-auth.md) and [0004](0004-jira-credential-env-fallback.md). Everything else in both decisions stays: the server checks a credential first, replaces the active one in memory only after success, never writes it back and has no logout tool. Module isolation from [0001](0001-one-binary-two-modules.md) also stays.

## Context

Users had to set environment variables and pass many installer options. Agents do not hand their environment to the server in the same way, so the old installer copied tokens into the Codex file. A project file with a token could then be committed.

## Decision

1. **One source.** `--config PATH` reads only that file. Without it, the server reads only environment variables. The choice is made once at startup and also applies to later authenticate calls. The two sources are never mixed. A bad file or shared setting stops the server. A bad product setting disables only that product.
2. **One private file.** `atlassian-mcp setup` saves all settings and credentials as plain text in `~/.atlassian-mcp/credentials.json`, readable by the current user only. Setup checks this before it writes a credential and again after it saves. If the check fails, setup stops.
3. **Entries without credentials.** Agent entries contain only the program and `--config ~/.atlassian-mcp/credentials.json`. A project entry has no personal path.
4. **TLS verification stays off by default.** Setup shows a warning each time and asks before it turns verification off.
5. **Redirect guard.** All clients, including setup, refuse redirects that change scheme, host or port. The guard and setup ship in the same release.
6. **Installers.** `install.ps1` and `install.sh` are release files with fixed names. They only download, check, install and start setup. The old installers keep working in this release with a notice and are removed in the next one.

## Alternatives Considered

1. Operating system keychain or encryption. Out of scope for this version: more platform code, and a program that runs as the user could still ask for the credentials.
2. Use environment variables for values that the file does not have. Rejected: a credential could go to a server from the other source.
3. Keep the old installers as the main way. Rejected: they need many options and write tokens to agent files.

## Consequences

Positive:

- One command installs, signs in and registers the server.
- New agent entries hold no credentials.
- CI keeps its environment configuration.

Tradeoffs:

- Every program that runs as the user can read the credentials, including agents.
- With TLS verification off, somebody on the network can intercept credentials. The redirect guard does not prevent this.
- A base URL that relied on a redirect, for example from HTTP to HTTPS, stops working until it is corrected.
- Programs up to `v1.1.0` do not know `--config`. Agent entries must be restored before a downgrade.

## Follow-Up

- Done in `v1.1.2`: both `install-from-remote` scripts and their tests are removed. Setup still replaces their entries.
