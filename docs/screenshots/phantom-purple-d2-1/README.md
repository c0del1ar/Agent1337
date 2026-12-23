# Phantom Purple Stage D.2.1 — MCP Startup Recovery, Integration Presentation & Playbook Run Verification

Captured from the native Wails production build of
`feat/design/phantom-purple-foundation` (WebKitGTK `webkit2_41`) using the
isolated fixture workspace `/tmp/phantom-d2-ws`. Desktop captures are
1908×1027; narrow captures use the native window resized while floating.

## Capture index

| File | Surface | Notes |
|---|---|---|
| `01-integrations-overview-dark.png` | Integrations overview, dark | Custom provider active, configured custom endpoints, and MCP rows loaded from persisted config on a fresh native launch without opening Settings. |
| `02-integrations-overview-light.png` | Integrations overview, light | Moonlit Lilac equivalent. |
| `03-mcp-connected-state.png` | MCP connected state | `fixture_echo` is connected to a real local stdio fixture server, reports 1 tool, and its Tools disclosure lists the exposed tool. |
| `04-mcp-disabled-state.png` | MCP disabled state | `fixture_disabled` remains disabled and is not launched. |
| `05-mcp-error-collapsed.png` | MCP error, default state | Semantic Error status + short human summary + recovery guidance; the full backend error is not shown inline. |
| `06-mcp-expanded-diagnostics.png` | MCP expanded diagnostics | Diagnostics landmark/disclosure shows transport, target, offline state, tool count, and the full sanitized backend error. |
| `07-credential-replacement.png` | Credential replacement | Settings → API & Provider with active `Local Fixture Endpoint`; stored API key is never pre-filled. |
| `08-tools-filters-dark.png` | Tools filters, dark | Four labeled filters (Category, Availability, Kind, Privilege) in a compact token-based control group with custom chevrons. |
| `09-tools-filters-light.png` | Tools filters, light | Moonlit Lilac equivalent. |
| `10-narrow-integrations-actions-760.png` | Narrow Integrations actions — 760×800 | Wrapped/contained MCP actions; all controls remain inside the row and viewport. |
| `11-narrow-integrations-actions-520.png` | Narrow Integrations actions — 520×800 | Floating native window; Test/Tools/Diagnostics/Restart and the enable switch remain reachable without clipping. |
| `12-playbook-run-tasks.png` | Operations Run with associated Tasks | Real `Surface Recon` Playbook Run with two persisted scanner Tasks (`discover_hosts`, `port_scan`) linked by `run_id`. |

## Fixture and verification notes

- **Cold-start MCP verification:** after closing and relaunching the native app
  without opening Settings, `fixture_echo` (Connected), `fixture_remote`
  (Error), `fixture_stdio` (Error), and `fixture_disabled` (Disabled) all
  loaded from persisted `mcp.servers` through the startup `Reload` path.
- **Connected fixture server:** `/tmp/fixture_mcp_echo.py` is an isolated
  read-only stdio MCP server with no network or real credentials. It exposes
  `fixture_echo` and exists only in `/tmp` fixture setup, not in the repository.
- **Task-producing Playbook:** `Surface Recon` runs `discover_hosts` followed by
  `port_scan` (using `{{1}}` slot chaining). Run
  `run_01MAH0K6DJSPYAA2DPTM76NK7D` finished `completed` for project
  `ws_fixture` with two Tasks:
  - `t_01MAH0K6DQ29P8QKFEFSNSDKZ9` — `discover_hosts`, `run_id` matches the Run
  - `t_01MAH0K6JHCAHENK8Z07GB71JE` — `port_scan`, `run_id` matches the Run
  - both Tasks have `conversation_id = NULL` (project-scoped Run launched with
    optional conversation left empty), while the Run carries project
    `ws_fixture`, trigger `playbook`, playbook `pb_fixture_recon`.
- The earlier D.2 zero-task Run used `Payload Encoding Chain` → `encode_chain`, a
  utility step that completes inline without creating a Task; it was valid for
  that tool but not sufficient for Task-association evidence. No runtime
  semantics were changed.
- **Visual review honesty:** captures were verified through the native AT-SPI
  tree (labels, roles, landmarks, extents, actions), native database queries,
  and browser computed-style/action geometry audits. Screenshot pixels were not
  available to the model in this environment, so human pixel-level visual
  sign-off remains outstanding.
