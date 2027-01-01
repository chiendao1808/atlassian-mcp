# Architecture

`atlassian-mcp` is one Go stdio MCP server. The command lives at `cmd/atlassian-mcp`, the binary name is `atlassian-mcp`, and MCP clients register it with the server label `atlassian`.

The app loads shared configuration first, then validates Jira, Confluence, and Bitbucket modules independently. A static configuration error in one module disables only that module and writes a sanitized warning to `stderr`; `stdout` is reserved for MCP protocol traffic.

## Commands

| Command | Effect |
|---|---|
| `atlassian-mcp` | Start the server with settings from environment variables |
| `atlassian-mcp --config PATH` | Start the server with settings from this file only. A leading `~/` works without a shell |
| `atlassian-mcp setup` | Ask for the settings, check them, save the file and register the server with coding agents |
| `atlassian-mcp --help`, `atlassian-mcp --version` | Print information and stop |

The program selects one source at startup, and every later lookup uses only that source. A missing or invalid file, or an invalid shared setting, stops the server with an error on `stderr`. A bad value of one product disables only that module. See [ADR-0008](decisions/0008-file-config-and-setup.md).

`internal/config` reads the file, `internal/setup` runs the dialogue and saves it, and `internal/setup/registration` changes agent settings. `internal/transport` blocks redirects that change scheme, host or port for all clients.

Inside setup, `internal/setup/console` asks the questions, `internal/setup/storage` keeps the settings file private and `internal/setup/pathlist` compares PATH folders. These three work on every system. `internal/setup/platforms` selects the code of one system at build time: `internal/setup/platforms/linux` or `internal/setup/platforms/windows`.

## Settings

Setup writes `~/.atlassian-mcp/credentials.json`: one JSON object with `"version": 1`. Unknown, repeated and `null` fields are errors. Setup can save Jira 10.7 and Bitbucket without a token. The server still requires the token at startup and disables a module without it. "Required" in this table means required at startup.

| Variable | File field | Default | Meaning |
|---|---|---|---|
| `ATLASSIAN_TLS_VERIFY` | `tlsVerify` | `false` | Check TLS certificates and host names |
| `ATLASSIAN_LOG_LEVEL` | `logLevel` | `info` | Log level for `stderr` |
| `ATLASSIAN_CONNECT_TIMEOUT` | `connectTimeout` | `5s` | TCP/TLS connection timeout |
| `ATLASSIAN_REQUEST_TIMEOUT` | `requestTimeout` | `60s` | HTTP request timeout |
| `ATLASSIAN_MAX_RESPONSE_BYTES` | `maxResponseBytes` | `10485760` | Largest response body that is kept |
| `JIRA_BASE_URL` | `jira.url` | none | Enables Jira |
| `JIRA_API_VERSION` | `jira.apiVersion` | `legacy`; required in the file | `10.7` or `legacy` |
| `JIRA_ACCESS_TOKEN` | `jira.token` | none | Required for Jira 10.7; setup can save without it |
| `JIRA_USERNAME`, `JIRA_PASSWORD` | `jira.username`, `jira.password` | none | Legacy Jira only |
| `JIRA_CA_FILE` | `jira.caFile` | system | CA file when TLS verification is on |
| `JIRA_MAX_ATTACHMENT_BYTES` | `jira.maxAttachmentBytes` | `104857600` | Largest decoded attachment, Jira 10.7 only |
| `CONFLUENCE_BASE_URL` | `confluence.url` | none | Enables Confluence |
| `CONFLUENCE_USERNAME`, `CONFLUENCE_PASSWORD` | `confluence.username`, `confluence.password` | none | Optional |
| `CONFLUENCE_CA_FILE` | `confluence.caFile` | system | CA file when TLS verification is on |
| `BITBUCKET_BASE_URL` | `bitbucket.url` | none | Enables Bitbucket |
| `BITBUCKET_PROJECT_KEY` | `bitbucket.projectKey` | none | Required |
| `BITBUCKET_BEARER_TOKEN` | `bitbucket.token` | none | Required; setup can save without it |
| `BITBUCKET_USER_SLUG` | `bitbucket.userSlug` | none | Needed to set a review status |
| `BITBUCKET_CA_FILE` | `bitbucket.caFile` | system | CA file when TLS verification is on |

## Modules

Jira compatibility targets Jira Server REST `/rest/api/2`. Legacy Jira registers the existing Basic Auth session roster. Jira 10.7 registers the current 36-tool partial rollout against the Jira Data Center 10.7.4 reference baseline; 23 worklog, watcher/vote, project read/role, and project administration tools from the original 59-name target remain deferred and unregistered until accepted. Confluence V1 targets Confluence Server REST `/rest/api` for authentication plus grouped content and space GET handlers: raw CQL search, content-by-ID, content collection, content properties, space collection, space-by-key, and grouped space content. Bitbucket compatibility targets Bitbucket Server Core REST `/rest/api/1.0`. The Bitbucket module owns static configuration and a shared REST client foundation with endpoint-aware URL builders, Bearer auth, bounded responses, pagination cursors, sanitized request logs, read-only retry, and Bitbucket error mapping; business tool handlers build on that foundation in later tasks.

Legacy Jira credentials come from `jira_authenticate` input or the selected settings source. The active credential is held in process memory and atomically replaced only after `serverInfo` and `myself` both succeed. Failed re-authentication leaves the previous credential active. Jira 10.7 uses only the configured access token; startup auto-authentication and empty-input `jira_authenticate` revalidate that token with `GET /myself`, but a failed revalidation does not roll back to Basic Auth or another Jira version. Jira 10.7 attachment uploads send `X-Atlassian-Token: no-check` and enforce the static decoded-size ceiling before allocating the upload buffer.

Confluence credentials come from `confluence_authenticate` input or the selected settings source. The active credential is held in a process-memory session separate from Jira and atomically replaced only after `/user/current` returns a known authenticated user. Failed re-authentication leaves the previous Confluence credential active. When the source has both a user name and a password at startup, the same authentication logic runs once in a background goroutine; if either is missing, no request is sent.
