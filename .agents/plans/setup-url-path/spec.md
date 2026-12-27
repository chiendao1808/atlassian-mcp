# Setup: server addresses and command lookup

Fix CR-001 and CR-002 from the bug brief on main at `1972f7eabb8efa5251d4168ed00427440f13f9ad`. The template decision below also covers outer whitespace. No open questions.

```json
{"planning_trace_version":1,"requirements":[
 {"id":"REQ-101","disposition":"change_required","acceptance":"Setup and all three clients send the same context path. In mixed paths keep every valid escape exactly as typed and encode the other text as Go does today."},
 {"id":"REQ-102","disposition":"regression_only","acceptance":"Apart from outer whitespace, unmixed targets stay unchanged. Invalid escapes still fail. Do not reject any previously accepted URL."},
 {"id":"REQ-103","disposition":"change_required","acceptance":"File and environment settings give the same targets. Show and save the address as entered."},
 {"id":"REQ-104","disposition":"change_required","acceptance":"Bind credentials to the normalized origin and exact escaped context below. Never keep, restore or offer a credential across different contexts."},
 {"id":"REQ-105","disposition":"change_required","acceptance":"Ship the request and credential changes together in one commit."},
 {"id":"REQ-106","disposition":"change_required","acceptance":"On Linux use PATH entries literally, including whitespace. An empty entry means the work folder."},
 {"id":"REQ-107","disposition":"unchanged","acceptance":"On Windows trim entries and skip empty ones as before."},
 {"id":"REQ-108","disposition":"regression_only","acceptance":"No screen text changes. Preserve setup-defects REQ-201 and REQ-202: matching contexts, raw Jira and Confluence IDs, encoded Bitbucket endpoints, dots and query encoding."},
 {"id":"REQ-109","disposition":"change_required","acceptance":"Ignore whitespace around the whole address for requests and comparison, including a trailing space from a team template. Do not change validation or stored text."}
]}
```

**Identity.** Ignore scheme and host case, default port spelling, numeric port padding and trailing literal slashes. Raw spaces and `é` match `%20` and `%C3%A9`, including before `%2F`. Distinguish scheme, host, port, path case, `/` vs `%2F`, `%252F` vs `%2F`, `;` vs `%3B`, hex case and `A` vs `%41`, even in mixed paths. A spelling change can require another sign-in.

**Accepted limits.** A user whose saved mixed URL worked only at the decoded path must correct it. Linux still cleans `link/../other` before following the link. Windows still finds entries with outer spaces that some shells miss.
