# MCP Client Security Notes

## Where credentials are

| Source | Where credentials are stored |
|---|---|
| `atlassian-mcp setup` | As plain text in `~/.atlassian-mcp/credentials.json` |
| Environment variables | Nowhere by this program |
| Input of an authenticate tool | Only in process memory, but your MCP client may keep the tool call in its history or logs |

**The settings file is not encrypted.** Setup lets only the current user read it: mode `0700` for the folder and `0600` for the file on Linux, and an access list with only your account on Windows. Setup checks this before it writes a credential and again after it saves, and stops if the file is not private. Every program that runs as you, including a coding agent, can still read the file.

New project entries contain no URL, user name, token or personal path. The agent file itself may hold tokens of other tools, so check it before you commit it. The old installer wrote tokens to the Codex file. If such a file was ever committed, revoke the token.

The server uses one source only. With `--config PATH` it ignores environment variables, also when an authenticate tool gets no input. Without `--config` it never opens the settings file.

`jira_authenticate` (legacy Jira) and `confluence_authenticate` accept a password as tool input, or use the user name and password of the selected source when the call omits them. Prefer a saved password or environment variables, because the password then never appears in the chat. If both values exist at startup, the server signs in by itself. Review the retention policy of your MCP client before you pass a password as tool input. See ADR-0004, ADR-0005, ADR-0006 and [ADR-0008](decisions/0008-file-config-and-setup.md).

## Network

**TLS verification is off by default**, so somebody on the network could intercept your credentials. Turn it on in setup or with `ATLASSIAN_TLS_VERIFY=true`. A URL that starts with `http://` has no encryption at all.

Setup and the server block every redirect that changes the scheme, host or port, before the next request. Redirects within the same origin still work. The redirect rule does not protect against interception while TLS verification is off.

A server could send your credential back as a user name or inside a redirect address. Setup does not accept a user name that contains the token or password that it sent, or the Base64 text of `user:password`. It ignores case and also checks the name after one percent decode. Setup then does not show, suggest or save that name or send it to another product. The user name that you typed stays valid. In a blocked redirect, setup shows `?` for a scheme, host or port that contains the credential, and for a host that is a part of it. `http`, `https` and the host that you entered stay visible.

This check has limits. A server that splits or changes the credential in another way can avoid it, and a very short password can hide a harmless name. It covers setup only, not the results of tools.

The installers check SHA-256 checksums from the same release. This finds damaged or changed files but does not prove who published them.

## Tools and logs

Confluence V1 data tools are read-only content and space GET requests after authentication. Jira includes both read and mutation tools; Jira mutation tools should be routed through client approval where available.

The server redacts password, token, authorization, secret, Basic, Bearer, and credential-bearing URL values from its own formatted diagnostics and Jira/Confluence authentication results. This does not remove raw sensitive values already recorded by an MCP client before the request reaches the server.

Diagnostics and warnings go to `stderr`; MCP protocol traffic goes to `stdout`.
