# Phantom Purple Stage D.2 — Library Workspace

Captured from the native Wails production build of
`feat/design/phantom-purple-foundation` (WebKitGTK `webkit2_41`) using an
isolated fixture workspace copy at `/tmp/phantom-d2-ws`. Desktop captures are
1908×1027; narrow captures use the native window resized while floating
(Wails' 880px minimum-size hint is unchanged).

## Capture index

| File | Surface | Notes |
|---|---|---|
| `01-tools-inventory-dark.png` | Tools library, dark | Dynamic registry inventory with search, category/availability/privilege filters, and dynamic count. |
| `02-tools-inventory-light.png` | Tools library, light | Moonlit Lilac equivalent. |
| `03-tool-detail-metadata.png` | Tool detail — metadata | Port Scan identity, availability/authorization note, metadata, and action semantics. |
| `04-tool-parameter-schema.png` | Tool detail — parameter schema | Optional parameters disclosure expanded; required inputs and constraints remain readable. |
| `05-tool-required-binary.png` | Tool detail — required binary | Template Scan with `nuclei` satisfied. |
| `06-tool-alternative-binary.png` | Tool detail — alternative binary | Hash Crack with `hashcat|john` alternatives and "one alternative required". |
| `07-tool-unavailable.png` | Tool detail — unavailable | Restricted-PATH launch (`PATH=/tmp/empty-bin`): Template Scan Unavailable and `nuclei` Missing. Binary absence is not authorization. |
| `08-playbook-inventory.png` | Playbooks inventory | Saved workflows with truthful row state and `Project required` metadata. |
| `09-playbook-detail-workflow.png` | Playbook detail — workflow | Surface Recon connected two-step workflow with required/optional inputs and dependencies. |
| `10-playbook-configuration.png` | Playbook configuration | Validated Surface Recon configuration with project required and project-scoped conversation. |
| `11-playbook-validation-error.png` | Playbook validation error | Incomplete Port Sweep; backend validation reports missing required `targets` for step 1. |
| `12-playbook-execution-preview.png` | Pre-execution summary | Project, conversation, steps, and validation summary before Run playbook. |
| `13-playbook-launch-operations.png` | Operations after launch | Actual Playbook Run `run_01MAGWXZQXJWH03RFH5ZDNPR5Q` created and completed from the Library, viewed in Operations run detail. |
| `14-integrations-overview.png` | Integrations overview | Custom model provider active, configured custom endpoints list, and real MCP server states (two connection errors, one disabled). |
| `15-model-provider-details-light.png` | Model provider details, light | Moonlit Lilac equivalent of the provider section. |
| `16-mcp-server-details.png` | MCP server details | Fixture remote/stdio servers in real error states and the disabled server in Disabled state; no fabricated health. |
| `17-integration-error-state.png` | Integration error state | Real failed Test on `fixture_remote` with connection-refused error. |
| `18-diagnostics-view.png` | MCP diagnostics | Diagnostics disclosure showing transport, target, offline state, last error, and stderr tail. |
| `19-credential-replacement.png` | Credential replacement | Settings → API & Provider with active `Local Fixture Endpoint`; stored API key is never pre-filled, and the replacement field shows the "leave blank to keep" placeholder. |
| `20-library-900.png` | Responsive Library — 900×800 | Narrow stacked Library layout; sidebar collapsed; Tools active. |
| `21-library-760.png` | Responsive Library — 760×800 | Narrow stacked Library layout; sidebar collapsed; Tools active. |
| `22-playbook-configuration-narrow.png` | Responsive Playbook configuration — 760×800 | Surface Recon configuration/pre-execution controls in the stacked narrow layout. |
| `23-integration-detail-narrow.png` | Responsive Integration detail — 520×800 | Floating native window; active custom provider, custom endpoint list, and MCP section empty state at 520px. |
| `24-library-760-light.png` | Responsive Library light — 760×800 | Moonlit Lilac representative narrow equivalent. |

## Fixture and capture notes

- Fixtures were created in `/tmp/phantom-d2-ws` from the Stage D.1 isolated
  workspace copy. All credentials are non-production placeholders
  (`sk-fixture-not-real-9f2a`, `Bearer fixture-not-real-token`,
  `FIXTURE_TOKEN=fixture-not-real-env`); no production secret or real user data
  was copied into the fixture.
- Tools availability was exercised by launching the native app with
  `PATH=/tmp/empty-bin` for `07-tool-unavailable.png`, and normal PATH for
  satisfied requirements.
- Playbook launch in `13-playbook-launch-operations.png` is a real completed
  run in the isolated fixture database, not a mock.
- **Known backend limitation observed (not changed in Stage D.2):** on a fresh
  native launch the persisted `mcp.servers` setting is not loaded by the MCP
  manager before the initial `Refresh` — `main.go` constructs `mcp.New` and
  calls `Refresh` without an initial `Reload`, so the Integrations MCP section
  can show "No MCP servers configured" despite saved configuration. To produce
  truthful MCP screenshots without changing backend code, the fixture MCP JSON
  was saved once through Settings → MCP (which calls `MCPSettingsSave` →
  `Reload`), then servers were enabled/disabled through the real UI switches.
  This is reported as a deferred defect, not masked as expected behavior.
- **Visual review honesty:** the captures are real native Wails window
  screenshots and were validated through the native AT-SPI tree (roles,
  labels, actions, geometry) plus programmatic computed-style/overflow audits.
  The capture environment did not provide image pixels to the model for a
  human visual inspection pass, so final human visual sign-off remains
  outstanding rather than being claimed.
