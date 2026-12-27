# Claude Code MCP Configuration

Run `atlassian-mcp setup` and select Claude Code. See the [README](../README.md#install).

- **All your projects:** setup calls `claude mcp add --transport stdio --scope user atlassian -- <program> --config ~/.atlassian-mcp/credentials.json`. The `claude` command must work in your terminal. Setup first reads the existing entry with `claude mcp get atlassian`, which can start that server for a moment.
- **One project:** setup adds this entry to `<project>/.mcp.json` and keeps all other servers:

```json
{
  "mcpServers": {
    "atlassian": {
      "command": "atlassian-mcp",
      "args": ["--config", "~/.atlassian-mcp/credentials.json"]
    }
  }
}
```

Do not add credentials to the entry. Check the project file for tokens of other tools before you commit it.

Route `jira_add_issue_comment`, `jira_update_issue_fields` and `jira_transition_issue` through write-tool approval. `jira_authenticate` can carry a password in the tool call, so prompt before it when your policy controls allow that.
