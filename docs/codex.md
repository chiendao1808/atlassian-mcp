# Codex MCP Configuration

Run `atlassian-mcp setup` and select Codex. See the [README](../README.md#install). Setup writes `~/.codex/config.toml` for all your projects or `<project>/.codex/config.toml` for one project. Other settings and comments stay as they are. A project entry looks like this:

```toml
[mcp_servers.atlassian]
command = "atlassian-mcp"
args = ["--config", "~/.atlassian-mcp/credentials.json"]
```

For all your projects, `command` is the full path of the program.

The old installer saved credentials in `[mcp_servers.atlassian.env]`. Setup removes that table when it replaces the old entry. If a project file with a token was ever committed, revoke the token and create a new one.

**Warning:** the old installers were removed in `v1.1.2`. After setup, do not run a saved copy or the `v1.1.0` script. It can add a second `atlassian` entry and make the file invalid.

If you use environment variables instead of setup, Codex does not pass its own environment to MCP servers. List the variables in `[mcp_servers.atlassian.env]` and keep that file private.

Use Codex write approval defaults for Jira mutations:

```toml
default_tools_approval_mode = "writes"
```

Treat `jira_add_issue_comment`, `jira_update_issue_fields` and `jira_transition_issue` as write tools. `jira_authenticate` can carry a password in the tool call, so require a prompt for it when your Codex configuration supports that.
