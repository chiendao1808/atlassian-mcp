# Atlassian MCP

`atlassian-mcp` is a Go MCP stdio server for Jira, Confluence and Bitbucket Server/Data Center. It runs on Windows amd64 and Linux amd64 and works with Claude Code, Codex, Cursor, Kiro and OMP.

## Install

Run one command. It installs the latest release and starts the setup, which asks for your servers, signs you in and adds the server to your coding agents.

**Windows** (PowerShell):

```powershell
irm https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.ps1 | iex
```

**Linux** (Bash with `curl`):

```bash
curl -fsSL https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.sh | bash
```

The program goes to `~/.local/bin` (`%USERPROFILE%\.local\bin` on Windows). The installer checks its SHA-256 checksum before it runs or installs anything. After setup, close and reopen your agents.

**Update:** run the same command again. It replaces the program and keeps your settings.

**Install a specific release**, for example `v1.2.0`:

```powershell
& ([scriptblock]::Create((irm https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.ps1))) -ReleaseTag v1.2.0
```

```bash
curl -fsSL https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.sh | bash -s -- --release-tag v1.2.0
```

Releases up to `v1.1.0` have no setup. The installer refuses them and prints the address of the old installer.

## Setup

`atlassian-mcp setup` has three steps: Settings, Sign in and Agents. Press Enter to accept what is shown. Run it again at any time to change a value or add an agent. It needs a terminal, so do not use it in CI.

- **Credentials are saved as plain text** in `~/.atlassian-mcp/credentials.json`. Only your user account can read this file, but any program that you run, including an agent, can read it too.
- **TLS verification is off by default.** Somebody on the network could steal your credentials. Turn it on in step 1. If your server uses a private certificate authority, also give the CA file.
- For legacy Jira and Confluence you can leave out the password. You then give it to your agent when you sign in.

**Redirects:** setup and the server block every redirect that changes the scheme, host or port, also from `http` to `https`. Set each base URL to its final address. If a tool reports a blocked redirect, run setup again or correct the environment variable.

### Team template

A team template fills in the shared settings, so that colleagues type only their credentials. Setup asks for the file in step 1. Share it privately and do not publish it. It must not contain user names, tokens or passwords. All fields except `version` are optional:

```json
{
  "version": 1,
  "tlsVerify": true,
  "jira": { "url": "https://jira.example", "apiVersion": "10.7" },
  "confluence": { "url": "https://wiki.example" },
  "bitbucket": { "url": "https://git.example", "projectKey": "APP" }
}
```

`apiVersion` is `10.7` (sign in with a token) or `legacy` (user name and password).

### Agent files

| Agent | All your projects | One project |
| --- | --- | --- |
| Claude Code | through the `claude` command | `<project>/.mcp.json` |
| Codex | `~/.codex/config.toml` | `<project>/.codex/config.toml` |
| Cursor | `~/.cursor/mcp.json` | `<project>/.cursor/mcp.json` |
| Kiro | `~/.kiro/settings/mcp.json` | `<project>/.kiro/settings/mcp.json` |
| OMP | `~/.omp/agent/mcp.json` | `<project>/.omp/mcp.json` |

Every entry starts `atlassian-mcp --config ~/.atlassian-mcp/credentials.json`. Entries for all your projects use the full path of the program. A project entry uses only its name, so the program must be on the `PATH` of everyone who uses the project.

The project entry contains no URL, user name or token. The same file may hold tokens of other tools, so check it before you commit it.

Setup keeps all other servers and settings in these files. In a project, it refuses an agent file that a link moves outside the project folder.

If a file already has an `atlassian` entry, setup handles it like this:

- **Codex, and Claude Code project files:** setup replaces an entry with the marker and program of the old installer without a question, also if you changed it. Settings that you added to this entry are lost.
- **Entries without this marker, for example for Cursor, Kiro and OMP:** setup replaces only the unchanged entry of the old installer without a question.
- Setup asks before it replaces any other `atlassian` entry.

Notes for each agent: [Claude Code](docs/claude-code.md), [Codex](docs/codex.md), [Cursor](docs/cursor.md), [Kiro](docs/kiro.md), [OMP](docs/omp.md).

## Environment variables (CI)

Without `--config`, the server reads only environment variables and never opens the settings file. With `--config PATH`, it reads only that file. The two sources are never mixed. [Architecture](docs/architecture.md#settings) lists all variables and file fields.

```bash
export JIRA_BASE_URL=https://jira.example
export JIRA_API_VERSION=10.7
export JIRA_ACCESS_TOKEN="$SECRET_FROM_YOUR_STORE"
export ATLASSIAN_TLS_VERIFY=true
atlassian-mcp
```

| Product | Required | Optional |
| --- | --- | --- |
| Jira 10.7 | `JIRA_BASE_URL`, `JIRA_API_VERSION=10.7`, `JIRA_ACCESS_TOKEN` | `JIRA_CA_FILE`, `JIRA_MAX_ATTACHMENT_BYTES` |
| Legacy Jira | `JIRA_BASE_URL` | `JIRA_USERNAME`, `JIRA_PASSWORD`, `JIRA_CA_FILE` |
| Confluence | `CONFLUENCE_BASE_URL` | `CONFLUENCE_USERNAME`, `CONFLUENCE_PASSWORD`, `CONFLUENCE_CA_FILE` |
| Bitbucket | `BITBUCKET_BASE_URL`, `BITBUCKET_PROJECT_KEY`, `BITBUCKET_BEARER_TOKEN` | `BITBUCKET_USER_SLUG`, `BITBUCKET_CA_FILE` |

Take secrets from a secret store. Never put them in a URL, a command line or a committed file.

## Old installers

`scripts/install-from-remote.sh` and `scripts/install-from-remote.ps1` are deprecated. They still work in this release and will be removed in the next one. `install-from-remote.sh --help` lists all options. The PowerShell options have the same names in PowerShell style, for example `-EnableJira` for `--enable-jira`.

To move to the new installer:

1. Run the install command above. Setup replaces the entries of the old installer and offers to reuse the credentials in your environment variables.
2. Setup never removes environment variables. At the end it prints how to remove them. Keep them if another tool uses them.
3. The old installer saved tokens in the Codex file. If a project's `.codex/config.toml` was ever committed, revoke the token and create a new one.

Do not run an old installer after setup. If Codex already has an entry from setup, the old installer stops and changes nothing.

Programs up to `v1.1.0` do not know `--config`. Before you go back to one of them, remove the `atlassian` entries that setup added and register the old version again.

## Tools

[docs/tools/catalog.md](docs/tools/catalog.md) lists all registered tools. Details: [Jira](docs/tools/jira.md), [Confluence](docs/tools/confluence.md), [Bitbucket](docs/tools/bitbucket.md) and the [Jira 10.7 matrix](docs/specs/jira-10.7-tool-matrix.md).

Jira has two rosters and registers only one: 30 tools for `legacy` and 36 tools for `10.7`. The tool names do not depend on the version.

## Release artifacts

Every release with setup has exactly these files, for amd64 only:

- `atlassian-mcp_<version>_linux_amd64`
- `atlassian-mcp_<version>_windows_amd64.exe`
- `atlassian-mcp_<version>_checksums.txt` with the SHA-256 checksums of both programs and both scripts
- `atlassian-mcp_<version>_linux_amd64.sbom.json` and `atlassian-mcp_<version>_windows_amd64.sbom.json` (SPDX)
- `install.ps1` and `install.sh`

A checksum shows that a file was damaged or changed. It does not prove who published the file, because the checksum list comes from the same release. The files are not signed.

Debian packages are temporarily disabled. ARM, macOS, Docker, RPM, package repositories and automatic updates are not supported.

## Build from source

```bash
go test ./...
go build ./cmd/atlassian-mcp
./atlassian-mcp --version
```

MCP messages go to `stdout`. Logs and warnings go to `stderr`. See [security notes](docs/security.md) and [design decisions](docs/decisions/README.md).

## Changelog

### Unreleased

- Added the one-command installers `install.ps1` and `install.sh`, `atlassian-mcp setup` and `atlassian-mcp --config PATH`.
- **Breaking:** all clients block redirects that change scheme, host or port. Set each base URL to its final address, including HTTPS.
- Deprecated `install-from-remote.sh` and `install-from-remote.ps1`. They stop before a second Codex `atlassian` entry would make its file invalid.
- Added OMP registration, checks of all selected JSON files before any agent write, and Unicode-safe JSON merging on Windows to the old installers.

### v1.1.0 and earlier

- The Bash and PowerShell installers download and verify release programs. `--binary` / `-Binary` installs a local file.
- Added Cursor and Kiro registration and the tool catalog.

### v1.0.4

- Published amd64 release artifacts for Windows and Linux with SHA-256 checksum manifests and SBOM assets.
