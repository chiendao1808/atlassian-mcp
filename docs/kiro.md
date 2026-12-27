# Kiro MCP Configuration

Run `atlassian-mcp setup` and select Kiro. See the [README](../README.md#install). Setup writes `~/.kiro/settings/mcp.json` for all your projects or `<project>/.kiro/settings/mcp.json` for one project, and keeps all other servers and settings. A project entry looks like this:

```json
{
  "mcpServers": {
    "atlassian": {
      "command": "atlassian-mcp",
      "args": ["--config", "~/.atlassian-mcp/credentials.json"],
      "disabled": false
    }
  }
}
```

For all your projects, `command` is the full path of the program. Do not add credentials to the entry. Check a project file for tokens of other tools before you commit it.

Setup does not set `autoApprove`, so Kiro keeps its default approval for each tool. Treat `jira_add_issue_comment`, `jira_update_issue_fields` and `jira_transition_issue` as write tools. `jira_authenticate` can carry a password in the tool call, so prompt before it when your policy controls allow that.

Close and reopen Kiro after setup.
