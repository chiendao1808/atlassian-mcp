# Decisions

Decision records preserve lasting product, architecture, data ownership,
security, compatibility, and validation choices that future work must inherit.

Use `docs/templates/decision.md`. Task-local implementation choices remain in
the active execution plan and do not require a separate decision.

An installed consumer begins with no fabricated decisions. Add local decision
documents here as real choices are accepted, then index them in this file.

- [0001: One Binary, Two Modules](0001-one-binary-two-modules.md)
- [0002: Session-Scoped Jira Basic Auth](0002-session-scoped-jira-basic-auth.md)
- [0003: Shared TLS Module CA Files](0003-shared-tls-module-ca-files.md)
- [0004: Jira Credential Env Fallback](0004-jira-credential-env-fallback.md)
- [0005: Automatic Jira Authentication On Startup](0005-jira-auto-authenticate-on-startup.md)
- [0006: Shared Basic Auth Primitives With Separate Confluence Session](0006-shared-basic-auth-confluence-session.md)
- [0007: Jira Version Selection and 10.7 Access-Token Authentication](0007-jira-version-and-pat.md)
- [0008: Settings File, Setup Command and Installer Transition](0008-file-config-and-setup.md)
