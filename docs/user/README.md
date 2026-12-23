# Agent1337 user documentation

These guides describe how Agent1337 actually behaves in the current
repository. For product overview and architecture, start at the root
[README.md](../../README.md) and [DESIGN/README.md](../../DESIGN/README.md).

## Guides

| Guide | Covers |
|---|---|
| [GETTING_STARTED.md](GETTING_STARTED.md) | Installation/availability, first-run setup, workspace creation, first mission |
| [PROVIDERS.md](PROVIDERS.md) | Built-in Developer API and custom OpenAI-compatible providers, connection testing, key storage |
| [PROJECTS_AND_SCOPE.md](PROJECTS_AND_SCOPE.md) | Workspace layout, projects, project context, Authorized Scope, Bug Hunting Platform mode |
| [CHAT_AND_AUTONOMY.md](CHAT_AND_AUTONOMY.md) | Chat/composer, agent workflows, autonomy modes, tasks, approvals, deny lists |
| [TOOLS_PLAYBOOKS_MCP.md](TOOLS_PLAYBOOKS_MCP.md) | Tool catalog, chaining, Playbooks, MCP servers, skills, wordlists |
| [BROWSER_AND_PLATFORMS.md](BROWSER_AND_PLATFORMS.md) | Browser sessions, browser families, platform login windows, browser tool behavior |
| [FINDINGS_EVIDENCE_REPORTS.md](FINDINGS_EVIDENCE_REPORTS.md) | Assets, findings, evidence, Workbench, reports, STIX export |
| [DATA_PRIVACY_TROUBLESHOOTING.md](DATA_PRIVACY_TROUBLESHOOTING.md) | Local data locations, privacy expectations, private sessions, troubleshooting |

## Safety boundaries to keep in mind

- **A project is not authorization.** Projects are storage/organization
  containers.
- **An observed asset does not automatically become an authorized target.**
- **Scope checks do not grant authorization.** You must have authorization to
  test targets; the scope guard only restricts activity to what you declared.
- **The gateway is authoritative.** The model's intent never bypasses
  validation, deny lists, approval gates, or scope enforcement.
- **Full autonomy mode does not bypass the global deny list**, the path deny
  list, the scope guard, or offensive-class scope/approval gates.
- **High-risk operations can require approval** and park as
  `pending_confirmation`.

For keyboard shortcuts and screen layout, see
[../UI_UX_BEHAVIOR_MAP.md](../UI_UX_BEHAVIOR_MAP.md). For curated synthetic
screenshots, see [../screenshots/README.md](../screenshots/README.md).
