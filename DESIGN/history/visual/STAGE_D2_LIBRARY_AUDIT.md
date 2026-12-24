# Stage D.2 — Library Workspace Audit & Migration Map

> **Historical record.** This document records a completed stage of the Phantom Purple visual migration. The exhaustive native capture sets it references were retired during F.5 documentation consolidation; only the curated synthetic showcase in `docs/screenshots/showcase/` is retained. Keep this for engineering context; it is not an active implementation instruction.

Audited at `feat/design/phantom-purple-foundation` / `f84658f` before CSS
migration. Scope: Library Workspace (Tools, Playbooks, Integrations). No
backend, runtime, gateway, scope, provider, MCP, or credential behavior is
changed.

## 1. Component tree & current styling ownership

`App.tsx` renders `LibraryWorkspace` inside the central chat tile when the
Library rail destination is active. Root: `.library-workspace` with:
- `.library-head` (`ops-head`, `ops-eyebrow`, `ops-title`, `ops-sub`).
- `.library-tabs` (`project-ws-tabs ops-tabs`) — Tools / Playbooks / Integrations.
- `.library-body` → three `.library-panel` children (hidden/active).

Section components:
- `ToolsLibrary.tsx` → `.library-split` (catalog list / selected detail).
- `PlaybookLibrary.tsx` → `.library-split` (saved workflow list / inspector,
  configuration, validation, connected workflow steps).
- `IntegrationsLibrary.tsx` → `.integrations-library` (provider section,
  custom provider list, MCP server list with tools/diagnostics disclosure).

Legacy ownership:
- `shell.css` lines ~8056–8981 own all Library/Playbook/Integration selectors.
- `compositor.css` owns unrelated Settings PlaybookGraph `.pb-node`/`.pb-graph-*`
  selectors and custom-provider Settings rows.
- `premium.css` owns Settings provider master-detail selectors.
- No existing Phantom Library rules; tabs currently reuse legacy
  `.project-ws-tabs` only because `.pp-ops` scope is absent.

## 2. Nested-surface audit

| Area | Current problem | Target |
|---|---|---|
| Library shell | Legacy header uses mono uppercase eyebrow + large ops banner; tabs not on shared Phantom tab rule; body panels flow | Compact Phantom header, shared underline tabs, flat canvas flow within compositor tile |
| Tools inventory | Toolbar inputs are boxed controls in a tinted catalog column; rows use category/status pills; detail is a stack of inset boxes | Editorial catalog with hairline rows, selected filament, dot + label availability, compact metadata; flat detail with identity → availability → inputs/parameters → restrictions |
| Tool detail | `.library-availability-note`, `.library-meta-item`, `.library-req-item`, `.library-param-item`, `.library-disclosure` are all bordered/tinted boxes; optional schema open by default | Flat sections, hairline definitions, progressive disclosure (optional params + manifest collapsed), single technical inset for JSON only |
| Playbooks | Workflow steps `.pb-workflow-step` and inputs `.pb-field` are bordered cards; validation/dependency rows are boxes; no pre-execution summary | Connected vertical workflow sequence with numbered nodes/connectors, flat fields separated by hairlines, inline pre-run summary, warning rail for missing project/dependency issues, flat validation list |
| Integrations | `.integrations-section` cards, `.integration-row` inset cards, custom-provider cards, tool/diag boxes | Flat section flow with hairline-separated rows, flat status dot+label, actions aligned in-row; one inset well for MCP tools/diagnostics technical data |

## 3. Migration map (before CSS edits)

| Component / file | Root scope | Markup/behavior additions (no backend changes) | CSS ownership |
|---|---|---|---|
| `LibraryWorkspace.tsx` | `.library-workspace.pp-library` + `data-library-tab` | Root markers only; header/tabs copy preserved | §14 `.pp-library`; extend existing `.pp-ops` tab selector group with `.pp-library` |
| `ToolsLibrary.tsx` | `.library-split.pp-library-tools` | Add privilege filter (`Any/Standard/Elevated`); search also matches kind/risk/inputKind/binaries; dynamic inventory count; optional parameter disclosure collapsed; section title "Availability & requirements" | `.pp-library .pp-library-tools` |
| `PlaybookLibrary.tsx` | `.library-split.pp-library-playbooks` | Per-playbook background `playbookInspect` state for truthful row state (`Valid`/`Needs attention`/`Dependency unavailable`/`Unavailable`); `Project required` row metadata; pre-execution summary (project/conversation/steps/validation). No run or validation semantics changed | `.pp-library .pp-library-playbooks` + `.pb-*` within scope |
| `IntegrationsLibrary.tsx` | `.integrations-library.pp-library-integrations` | Scope marker only; provider/MCP states, actions, masked credential copy, tools/diagnostics behavior preserved | `.pp-library .pp-library-integrations` |
| Evidence/other shared | unchanged | — | Extend shared `.project-inline-error` selectors in §13 with `.pp-library` instead of duplicating alert styles |

## 4. Backend contracts preserved

- Tools: `ToolList` / `ToolAvailabilityAll` / `ToolAvailability` are dynamic
  registry/backend reads. Availability is binary readiness only, never
  authorization. `gateway.Execute` remains the only execution path; Library
  actions only seed conversation/workflow text.
- Playbooks: `PlaybookList/Inspect/Validate/Save/Delete/Run` unchanged.
  Registered project mandatory; conversation optional and project-scoped;
  `PlaybookRun → Run → Tasks → Operations` intact; backend revalidation remains
  authoritative at execution; no new LLM dependency.
- Integrations: `ProviderGet/Test`, `CustomProvidersList/Activate/Deactivate`,
  `MCPSettings/Save`, `MCPServerTools/Diag/Test/Restart` unchanged. Credential
  encryption/masking/omission semantics remain backend-authoritative; UI never
  pre-fills or displays raw secrets.
- Required existing Go tests: `integrations_binding_test.go`,
  `phase4_security_test.go`, `custom_provider_binding_test.go`,
  `secrets_binding_test.go`, `internal/mcp/redact_test.go` cover credential
  replacement/omission/masking; no Go changes planned.

## 5. Fixture & screenshot plan

- Reuse isolated `/tmp/phantom-d1-ws` base plus a D.2 copy with safe fake
  Playbooks (`playbooks.list`), fake provider endpoint/key values, and fake MCP
  server entries (no production secrets; UI masks them).
- Tool availability fixture: normal PATH for satisfied required/alternative
  binary tools; restricted PATH launch for truthful unavailable states.
- Capture 23 required native states in `the retired Stage D.2 capture set `
  (Tools 7, Playbooks 6, Integrations 6, Responsive 4), plus dark/light
  representative equivalents.
- Browser layout audit at 1908/1440/900/760/520 for overflow, filters, detail
  reachability, schema readability, and configuration adaptation.

## 6. Tests to add/verify

- Tools privilege filter + richer search + optional schema collapsed + root
  scope marker + structural no-direct-execution assertion.
- Playbook row state/pre-run summary structure, project required/optional
  conversation/run association (existing).
- Integrations root marker and existing real status/secret-redaction/MCP/
  provider activation tests.
- Library shell markers/tab navigation and existing narrow containment test.

## 7. Native fixture & capture notes

- Isolated fixture copy: `/tmp/phantom-d2-ws` (from Stage D.1 workspace
  copy), with safe fake custom providers/keys, three saved Playbooks, and
  three MCP server definitions. No production secrets or real user data.
- Restricted-PATH launch (`PATH=/tmp/empty-bin`) produced the truthful
  `07-tool-unavailable.png` state; normal PATH produced satisfied
  required/alternative binary states.
- Playbook launch was verified by a real completed Playbook Run in the
  fixture database and viewed in Operations (`13-playbook-launch-operations.png`).
- **Observed backend defect (not changed under Stage D.2 scope):** on a fresh
  native launch, persisted `mcp.servers` is not loaded by the MCP manager:
  `main.go` calls `mcp.New` followed by `Refresh` without an initial `Reload`,
  so Integrations showed "No MCP servers configured" despite valid saved
  config. For screenshot fidelity the fixture MCP JSON was saved once through
  Settings → MCP (`MCPSettingsSave` triggers `Reload`), then servers were
  enabled/disabled through the real Integrations switches. This should be
  addressed in a later backend fix rather than hidden in the UI.
- Controls and states were verified through the native AT-SPI tree (roles,
  labels, actions, extents) plus browser computed-style/overflow audits; no
  screenshot pixels were available to the model in this environment, so
  human visual sign-off is explicitly outstanding.
