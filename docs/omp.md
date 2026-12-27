# OMP MCP Configuration

Run `atlassian-mcp setup` and select OMP. See the [README](../README.md#install). Setup writes `~/.omp/agent/mcp.json` for all your projects or `<project>/.omp/mcp.json` for one project, and keeps all other servers and settings. A project entry looks like this:

```json
{
  "mcpServers": {
    "atlassian": {
      "type": "stdio",
      "command": "atlassian-mcp",
      "args": ["--config", "~/.atlassian-mcp/credentials.json"]
    }
  }
}
```

For all your projects, `command` is the full path of the program. Do not add credentials to the entry. Check a project file for tokens of other tools before you commit it.

Setup ignores OMP profiles and the variables `OMP_PROFILE`, `PI_PROFILE`, `PI_CODING_AGENT_DIR` and `PI_CONFIG_DIR`.

If `disabledServers` in `~/.omp/agent/mcp.json` contains `"atlassian"`, setup warns you but does not change the list. To enable the server, run `/mcp enable atlassian` in OMP.

Close and reopen OMP after setup.

## Old installer

The deprecated installers select OMP with `--agents omp` or `-Agents Omp`. The Bash version needs `jq`. They refuse a conflicting `atlassian` entry unless you add `--replace` or `-Replace`, and refuse files that are not valid UTF-8 JSON.
