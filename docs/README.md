# Agent1337 documentation

Start with the root [README.md](../README.md) for the product overview. This
directory holds focused guides and references.

## Sections

| Section | Entry point | Purpose |
|---|---|---|
| User documentation | [user/README.md](user/README.md) | First-run setup, providers, projects/scope, chat and approvals, tools/MCP, browser platforms, findings/reports, privacy and troubleshooting |
| Developer documentation | [developer/DEVELOPMENT.md](developer/DEVELOPMENT.md) | Environment setup, Wails/Go/frontend workflow, tests, CI checks, contribution workflow |
| Wails v3 migration | [Blueprint](developer/WAILS_V3_BLUEPRINT.md) · [Design system](../DESIGN/WAILS_V3_DESIGN_SYSTEM.md) · [Plan](developer/WAILS_V3_IMPLEMENTATION_PLAN.md) · [Contracts](developer/WAILS_V3_CONTRACTS.md) · [Packaging](developer/WAILS_V3_M5_PACKAGING.md) | Wails v3 integration, platform acceptance and rollback to the v2 baseline. |
| Building and releases | [BUILDING.md](BUILDING.md) | Prerequisites, development build, current release-script behavior, optional signing, production distribution status |
| Architecture decisions | [adr/](adr/) | ADR 0001–0006: security, tool-action boundaries, browser sessions, lateral movement |
| Engineering-agent docs | [agents/](agents/) | Issue-tracker, triage-label, and domain-document conventions consumed by engineering skills |
| Screenshots | [screenshots/README.md](screenshots/README.md) | Curated synthetic showcase gallery (the only retained screenshot set) |
| UI behavior map | [UI_UX_BEHAVIOR_MAP.md](UI_UX_BEHAVIOR_MAP.md) | Current shells, destinations, overlays, keyboard controls, and state matrix |
| Windows desktop shell validation | [DESKTOP-SHELL-WINDOWS.md](DESKTOP-SHELL-WINDOWS.md) | Manual validation checklist for the Windows desktop shell features |

Related repository-root documents:

- [README.md](../README.md) — product landing page
- [CONTRIBUTING.md](../CONTRIBUTING.md) — contributor and pull-request workflow
- [AGENTS.md](../AGENTS.md) — engineering-agent instructions and CI parity rules
- [GLOSSARY.md](../GLOSSARY.md) — shared domain vocabulary
- [EULA-NOTICE.md](../EULA-NOTICE.md) — legal notice (Indonesian; see maintainer note in `DESIGN/ROADMAP.md`)
- [DESIGN/README.md](../DESIGN/README.md) — active architecture/security/design references and historical index
