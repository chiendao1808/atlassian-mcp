# Save setup without credentials

A user can save connection settings for every selected product now and add credentials on a later `atlassian-mcp setup` run. This changes setup, not startup authentication. The numbered requirements correspond one-to-one to AC-1 through AC-16 in the optional-token brief, in order. Decisions below settle the interaction. No open questions.

```json
{"planning_trace_version":1,"requirements":[
 {"id":"REQ-001","disposition":"change_required","acceptance":"For Jira 10.7 and Bitbucket without a held token, Enter or whitespace at the initial token prompt skips immediately to the next product or step 3. No menu or network request."},
 {"id":"REQ-002","disposition":"change_required","acceptance":"Explain the skip and rerun before input. Report no check and no saved token immediately after skipping, without password or agent sign-in advice."},
 {"id":"REQ-003","disposition":"change_required","acceptance":"After HTTP 401 or 403, Enter at retry opens the four token options below. Continuing saves neither the rejected token nor an earlier saved token it replaced."},
 {"id":"REQ-004","disposition":"change_required","acceptance":"Save otherwise valid settings with either or both tokens absent. Keep URLs, Jira version, project key, CA files, TLS settings and explicit Bitbucket user. Register selected agents and exit 0 absent other failures."},
 {"id":"REQ-005","disposition":"change_required","acceptance":"Relax only required-token checks during setup save. All other validation still blocks save, including an unavailable CA file with verification enabled on the same tokenless product."},
 {"id":"REQ-006","disposition":"change_required","acceptance":"Rerun loads the saved connection values without error or saved-token row for an omitted token. Step 2 asks again. Another skip works; a valid answer is checked, saved and enables that module at next startup."},
 {"id":"REQ-007","disposition":"regression_only","acceptance":"Offer a matching environment token first. Declining permits empty input and a new offer on rerun."},
 {"id":"REQ-008","disposition":"regression_only","acceptance":"Enter at replacement keeps the saved token. Changing server or Jira version drops the held credential; never send it to the changed target. Allow skipping. Returning to the original binding restores the saved credential unless rejected or removed."},
 {"id":"REQ-009","disposition":"change_required","acceptance":"After saving, name each configured token product missing its token and explain unavailability, rerun and restart, even with no registered agent."},
 {"id":"REQ-010","disposition":"change_required","acceptance":"Only suggest a request for an eligible configured product on successful registration. Skip tokenless products, including Jira ahead of authenticated Bitbucket."},
 {"id":"REQ-011","disposition":"change_required","acceptance":"With only token products and all tokens missing, save, register and exit 0. Show each note and no example. The server starts with no business tools and reports no Atlassian business module enabled."},
 {"id":"REQ-012","disposition":"regression_only","acceptance":"Template products can skip without a probe too. Entered credentials retain network, certificate and redirect handling. Continue without checking retains the entered token."},
 {"id":"REQ-013","disposition":"change_required","acceptance":"Explain in setup and current product docs that tokens are optional to save but required to use those modules. No token submission via agent chat or tools. No change to environment requirements."},
 {"id":"REQ-014","disposition":"regression_only","acceptance":"Never expose typed, rejected, saved or environment tokens in output or errors. A rejected or declined token is not written on save."},
 {"id":"REQ-015","disposition":"unchanged","acceptance":"A missing token disables only that module at startup. With --config there is no environment fallback."},
 {"id":"REQ-016","disposition":"unchanged","acceptance":"Legacy Jira and Confluence retain their existing prompts, password menu, skip behavior and closing advice."}
]}
```

## Decisions and exact copy

**DEC-001.** Keep token acquisition help. Only on initial input without a saved token, append these lines (the prompt ends with a space):

```text
  Press Enter to leave it out. Run setup again to add a token.
  Token:
```

On either skip route print `  Not checked. No token is saved.` followed by a newline. Keep `  New <product> token (press Enter to keep the saved one): ` for replacement.

**DEC-002.** Keep rejection text and `  Token (press Enter for other options): `. An empty retry opens this menu with the current leading blank line and a trailing prompt space:

```text
  1. Enter the token again
  2. Change settings
  3. Continue without a token
  4. Stop without saving
  Choose [1]:
```

Default/1 retries, 2 returns to settings, 3 skips, 4 cancels (130, no file changes). Password menu unchanged.

**DEC-003.** Validate a setup-only file copy with independent copies of affected product structs. Substitute a non-secret validation value only for blank Jira 10.7 or Bitbucket tokens. Never encode, display or send it. Preserve version 1 encoding: absent Jira token key, empty Bitbucket token string.

**DEC-004.** In product order, print a blank line then the following for each missing token, substituting `Jira` or `Bitbucket` for `<product>`:

```text
<product> will not work without a token. Run setup again to add one.
Then reopen your agents. The server reads settings only at startup.
```

Keep the password note and general rerun command unchanged.

**DEC-005.** Keep the first eligible example: configured legacy Jira or Jira with a token → `Show my open Jira issues.`; configured Confluence → `List the Confluence spaces.`; configured Bitbucket with a token → `List the open pull requests in <repository>.` Otherwise omit the whole `Ask your agent:` step, not the reopen step. A retained unchecked token counts as present.

**DEC-006.** Skips are session-only. Revisiting step 2 with unchanged settings does not ask again. A skip is not a failed check and does not add a `Not checked` summary entry. Saving after rejecting a replacement and choosing 3 drops the earlier token too. No new remove action for working tokens.

**DEC-007.** Apply the same save/use distinction to setup prerequisites, step 2, examples, rerun, troubleshooting, templates, both token tool guides and architecture. Keep environment/CI, server, tool contracts, template format, installers and password flows unchanged. No new dependency or migration.
