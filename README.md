# Atlassian MCP

`atlassian-mcp` is an MCP server that lets your coding agent work with Jira, Confluence and Bitbucket Server/Data Center. It runs on Windows amd64 and Linux amd64 and works with Claude Code, Codex, Cursor, Kiro and OMP.

## Install

**Windows** (PowerShell):

```powershell
irm https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.ps1 | iex
```

**Linux** (Bash with `curl`):

```bash
curl -fsSL https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.sh | bash
```

The command:

1. downloads the latest release and checks its SHA-256 checksum before it runs or installs anything;
2. puts the program in `~/.local/bin` (`%USERPROFILE%\.local\bin` on Windows);
3. starts [setup](#setup) if you have no saved settings yet.

When setup is done, close and reopen your agents.

## Before you run setup

Have this ready for each product that you use. You can leave out the others.

| Product | What you need |
| --- | --- |
| Jira 10.7 | Base URL and a token. In Jira: your avatar > Profile > Personal access tokens |
| Older Jira (`legacy`) | Base URL, user name and password |
| Confluence | Base URL, user name and password |
| Bitbucket | Base URL, project key (for example `APP`) and a token. In Bitbucket: your avatar > Manage account > Personal Access Token. To work on pull requests, the token needs Repository write |

- **No token yet?** You can save the other settings now and add the token later. Until then, Jira 10.7 or Bitbucket does not work.
- **Base URL:** use the final address of the server, without a page path. [Redirects are blocked](#security).
- **Jira version:** ask your team if you do not know whether to choose `10.7` or `legacy`.
- **Team template:** if your team has a [template file](#team-template), get it first. It fills in the shared settings.
- **Private certificate authority:** if your servers use one, get the CA file from your IT team.

## Setup

The installer starts setup the first time. To start it yourself, run `atlassian-mcp setup` in a terminal. Press Enter to accept what is shown, or Ctrl+C to stop. Setup saves nothing before the end of step 3.

### Step 1 of 3: Settings

1. Type the path of your team template, or press Enter if you do not have one.
2. Type the URL of each product. Press Enter to skip a product. Setup also asks for the Jira version and the Bitbucket project key.
3. Check the list. Your credentials will be sent to these URLs. To change a value, type its number.
4. **Turn on TLS verification:** it is off by default. Type the number of `TLS verification`. If you need a CA file, then type the number of the product's `CA file`.

### Step 2 of 3: Sign in

Setup asks for the credentials of each product and checks them immediately.

- Paste the token, or type your user name and password. Tokens and passwords show as `*`.
- If your environment variables already hold a credential for the same URL, setup offers to use it.
- For Confluence and legacy Jira, you can leave out the user name or password. You then give it to your agent when you sign in, and your agent may keep it in its history.
- For Jira 10.7 and Bitbucket, you can leave out the token: press Enter when setup asks for it. Setup then saves the other settings without checking them. The product does not work until you [add a token](#update-or-change-settings).
- If the server rejects a token, press Enter at the next question to see other options. `Continue without a token` saves neither the rejected token nor the one that it replaced.
- If setup cannot check a token, for example because the server is not reachable, `Continue without checking` saves the token that you entered.

### Step 3 of 3: Agents

Setup selects the agents that it finds on your computer. Press Enter to save, or type a number to change one of these first:

| Setting | What to choose |
| --- | --- |
| `Agents` | The agents that will use the server, for example `2,3` |
| `Use in` | All your projects (the default), or one project only |
| `Bitbucket user` | Needed to approve pull requests. It is the last part of your Bitbucket profile address: `/users/<name>`. Setup suggests your Jira user name if it knows it, but does not check it |
| `Connection settings` | Go back to step 1 |

Setup may ask two more questions: whether to replace an [existing `atlassian` entry](#existing-atlassian-entries), and on Windows whether to add the program folder to your user `PATH`. Accept the `PATH` change, so that you can run `atlassian-mcp` by name. On Linux, setup prints a line for your shell profile if you need one.

### Check that it works

Close and reopen your agents. Then ask one of them: "Show my open Jira issues." Without Jira, ask "List the Confluence spaces." or "List the open pull requests in &lt;repository&gt;." Jira 10.7 and Bitbucket answer only if you saved a token.

## Update or change settings

**Update:** run the [install command](#install) again. It replaces the program and keeps your settings. On Windows, close your agents first. Afterwards, reopen them.

**Change a setting or add an agent:** run setup again and press Enter to keep all other values.

```bash
atlassian-mcp setup
```

If the terminal does not find this command, use the full path: `& "$env:USERPROFILE\.local\bin\atlassian-mcp.exe" setup` on Windows or `~/.local/bin/atlassian-mcp setup` on Linux. If you remove an agent from the list, it keeps its entry: setup never removes entries.

**Add a token that you left out:** run setup again. Press Enter to keep the saved settings, then enter the token in step 2. After setup, close and reopen your agents, because the server reads the settings only when it starts.

**Install a specific release**, for example `v1.2.0`:

```powershell
& ([scriptblock]::Create((irm https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.ps1))) -ReleaseTag v1.2.0
```

```bash
curl -fsSL https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.sh | bash -s -- --release-tag v1.2.0
```

Releases up to `v1.1.0` have no setup. The installer refuses them and prints the address of the old installer. These programs also do not know `--config`: before you go back to one, remove the `atlassian` entries that setup added and register the old version again.

## Security

- **Credentials are saved as plain text** in `~/.atlassian-mcp/credentials.json`. Only your user account can read this file, but any program that you run, including an agent, can read it too.
- **TLS verification is off by default.** Somebody on the network could steal your credentials. Turn it on in step 1 of setup. A URL with `http` has no encryption at all.
- **Redirects:** setup and the server block every redirect that changes the scheme, host or port, also from `http` to `https`. Set each base URL to its final address.

More details: [security notes](docs/security.md).

## Build from source

You need Git and Go 1.25 or later. By default, Go 1.21 or later downloads the required version itself. These commands put the program in `~/.local/bin` and start [setup](#setup).

**Windows** (PowerShell):

```powershell
git clone https://github.com/chiendao1808/atlassian-mcp.git
cd atlassian-mcp
go build -o "$env:USERPROFILE\.local\bin\atlassian-mcp.exe" ./cmd/atlassian-mcp
& "$env:USERPROFILE\.local\bin\atlassian-mcp.exe" setup
```

**Linux** (Bash):

```bash
git clone https://github.com/chiendao1808/atlassian-mcp.git
cd atlassian-mcp
go build -o ~/.local/bin/atlassian-mcp ./cmd/atlassian-mcp
~/.local/bin/atlassian-mcp setup
```

To update this build, close your agents, run `git pull` and then the `go build` command again. You can also change to the published program with the [install command](#install). It replaces this build and keeps your settings. A source build always shows version `0.1.0`.

To run the tests, use `go test ./...`. See also [architecture](docs/architecture.md) and [design decisions](docs/decisions/README.md).

## Troubleshooting

| Message or problem | What to do |
| --- | --- |
| `Cannot replace atlassian-mcp.exe because it is in use.` | Close all your coding agents, then run the install command again |
| `Cannot download from github.com.` | Check your internet connection or proxy. If you asked for a specific release, check that it exists |
| `The download is damaged or was changed.` | Run the install command again. If this repeats, tell the maintainer |
| `atlassian-mcp v1.1.0 does not support this installer.` | This release has no setup. Run the install command without a release tag |
| `Setup needs an interactive terminal.` | Run setup in a terminal, on Windows in PowerShell. In CI, use [environment variables](#environment-variables-and-ci) |
| `Could not reach <URL>.` | Check your VPN and the URL, then try again |
| `<product> gave an unexpected answer` | Use the base address only, without a page path |
| `Rejected (401).` | Create a new token, or check your user name and password. After several failed tries, sign in to Jira in your browser first. To save without a token, press Enter at the token question and choose `Continue without a token` |
| `<product> will not work without a token.` | [Add a token](#update-or-change-settings), then reopen your agents |
| `Stopped. This address redirects to a different one:` | Enter the final base address. Ask your team if you are not sure |
| A tool reports `The server redirected to a different scheme, host or port.` | Run setup again and correct the URL. If you use environment variables, correct the variable |
| `The server certificate is not trusted.` | Enter the CA file from your IT team |
| `FAILED: the "claude" command was not found` | Make sure that `claude --version` works in your terminal, then run setup again |
| An agent cannot find the program in a project, or `atlassian-mcp is not on your PATH` | Add `~/.local/bin` to your `PATH`, open a new terminal and reopen the agent |
| `OMP has atlassian disabled.` | Run `/mcp enable atlassian` in OMP |

## Reference

### Team template

A template fills in the shared settings, so colleagues only add their credentials. They can still [leave out a token](#step-2-of-3-sign-in). Setup asks for the template the first time. Later, choose `Load a team template` in step 1. All fields except `version` are optional:

```json
{
  "version": 1,
  "tlsVerify": true,
  "jira": { "url": "https://jira.example", "apiVersion": "10.7" },
  "confluence": { "url": "https://wiki.example" },
  "bitbucket": { "url": "https://git.example", "projectKey": "APP" }
}
```

`apiVersion` is `10.7` (token) or `legacy` (user name and password). Setup refuses a template with other fields, such as user names, tokens or passwords. Share the file privately and do not publish it.

### Agent files

| Agent | All your projects | One project |
| --- | --- | --- |
| [Claude Code](docs/claude-code.md) | through the `claude` command | `<project>/.mcp.json` |
| [Codex](docs/codex.md) | `~/.codex/config.toml` | `<project>/.codex/config.toml` |
| [Cursor](docs/cursor.md) | `~/.cursor/mcp.json` | `<project>/.cursor/mcp.json` |
| [Kiro](docs/kiro.md) | `~/.kiro/settings/mcp.json` | `<project>/.kiro/settings/mcp.json` |
| [OMP](docs/omp.md) | `~/.omp/agent/mcp.json` | `<project>/.omp/mcp.json` |

Every entry starts `atlassian-mcp --config ~/.atlassian-mcp/credentials.json`. Setup keeps all other servers and settings in these files.

- Entries for all your projects use the full path of the program. A project entry uses only its name, so everyone who uses the project must install the program and have it on the `PATH`.
- A project entry contains no URL, user name or token. The same file may hold tokens of other tools, so check it before you commit it.
- In a project, setup refuses an agent file that a link moves outside the project folder.

### Existing `atlassian` entries

- **Already correct:** setup keeps the entry, with settings that you added, such as tool approvals.
- **From the old installer, with its marker** (Codex, and Claude Code project files): setup replaces it without a question, also if you changed it. Settings that you added to this entry are lost.
- **From the old installer, without a marker** (for example Cursor, Kiro and OMP): setup replaces it without a question only if it is unchanged.
- **Any other entry:** setup asks first. If you say no, it does not change that agent.

### Environment variables and CI

Do not run setup in CI. Without `--config`, the server reads only environment variables and never opens the settings file. With `--config PATH`, it reads only that file. The two sources are never mixed.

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

Take secrets from a secret store. Never put them in a URL, a command line or a committed file. [Architecture](docs/architecture.md#settings) lists all variables and file fields. MCP messages go to `stdout`. Logs and warnings go to `stderr`.

### Move from the old installers

`install-from-remote.sh` and `install-from-remote.ps1` were removed in `v1.1.2`. Commands that download them from `main` no longer work. In a script, `curl ... | bash` can then install nothing and still report success. Replace these commands with the [install command](#install). In CI, use [environment variables](#environment-variables-and-ci) instead of setup.

**Warning:** after setup, do not run a saved copy of an old installer or the `v1.1.0` script. It can add a second `atlassian` entry to the Codex file and make the file invalid. To go back to an old release, first [remove the entries from setup](#update-or-change-settings).

1. Install the new version and run setup. It replaces the entries of the old installers and offers to reuse the credentials in your environment variables.
2. Setup never removes environment variables. At the end it prints how to remove them. Follow these instructions only if no other tool needs the variables.
3. The old installers saved tokens in the Codex file. If a project's `.codex/config.toml` was ever committed, revoke the token and create a new one.

### Tools

The [tool catalog](docs/tools/catalog.md) lists all tools. Details: [Jira](docs/tools/jira.md), [Confluence](docs/tools/confluence.md), [Bitbucket](docs/tools/bitbucket.md) and the [Jira 10.7 matrix](docs/specs/jira-10.7-tool-matrix.md).

The Jira version decides which Jira tools you get: 30 for `legacy` or 36 for `10.7`. The tool names do not depend on the version.

### Release artifacts

Every release with setup has exactly these files, for amd64 only:

- `atlassian-mcp_<version>_linux_amd64` and `atlassian-mcp_<version>_windows_amd64.exe`
- `atlassian-mcp_<version>_checksums.txt` with the SHA-256 checksums of both programs and both scripts
- `atlassian-mcp_<version>_linux_amd64.sbom.json` and `atlassian-mcp_<version>_windows_amd64.sbom.json` (SPDX)
- `install.ps1` and `install.sh`

A checksum shows that a file was damaged or changed. It does not prove who published the file, because the checksum list comes from the same release. The files are not signed.

Debian packages are temporarily disabled. ARM, macOS, Docker, RPM, package repositories and automatic updates are not supported.

## Changelog

### v1.1.2

- **Breaking:** removed `install-from-remote.sh` and `install-from-remote.ps1`. Commands that download them from `main` no longer work. Use the [install command](#install). Setup still replaces the entries of the old installers.
- Setup can save the Jira 10.7 and Bitbucket settings without a token. The product works after you add the token.

### v1.1.1

- Added the one-command installers `install.ps1` and `install.sh`, `atlassian-mcp setup` and `atlassian-mcp --config PATH`.
- **Breaking:** all clients block redirects that change scheme, host or port. Set each base URL to its final address, including HTTPS.
- Deprecated `install-from-remote.sh` and `install-from-remote.ps1`. They stop before a second Codex `atlassian` entry would make its file invalid.
- Added OMP registration, checks of all selected JSON files before any agent write, and Unicode-safe JSON merging on Windows to the old installers.

### v1.1.0 and earlier

- The Bash and PowerShell installers download and verify release programs. `--binary` / `-Binary` installs a local file.
- Added Cursor and Kiro registration and the tool catalog.

### v1.0.4

- Published amd64 release artifacts for Windows and Linux with SHA-256 checksum manifests and SBOM assets.
