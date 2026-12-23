# Phantom Purple Final Polish — Cross-Workspace Filter Control Consistency

Captured from the native Wails production build of
`feat/design/phantom-purple-foundation` (WebKitGTK `webkit2_41`) using the
isolated fixture workspace `/tmp/phantom-final-ws`. Desktop captures are
1908×1027; narrow captures are 760×800 and 520×800 using the floating native
window override (Wails' 880px minimum-size hint is unchanged).

## Capture index

| File | Surface | Notes |
|---|---|---|
| `01-operations-runs-filters-dark.png` | Operations Runs filters, dark | Status, trigger, and project filter selects share the `.pp-select-control` token treatment. |
| `02-operations-runs-filters-light.png` | Operations Runs filters, light | Moonlit Lilac equivalent. |
| `03-project-assets-filters-dark.png` | Project Assets filters, dark | Type filter and sort select in the shared filter language. |
| `04-project-assets-filters-light.png` | Project Assets filters, light | Moonlit Lilac equivalent. |
| `05-project-findings-filters-dark.png` | Project Findings filters, dark | Severity, status, type/source, and sort selects in the shared filter language. |
| `06-project-findings-filters-light.png` | Project Findings filters, light | Moonlit Lilac equivalent. |
| `07-narrow-findings-760.png` | Narrow Project Findings filters — 760×800 | Filter controls wrap within the viewport; no horizontal overflow. |
| `08-narrow-findings-520.png` | Narrow Project Findings filters — 520×800 | Filter controls stack/wrap within the viewport; no horizontal overflow. |

## Verification notes

- All native captures were checked through AT-SPI: filter controls expose
  accessible names, combo-box roles, enabled/focusable state, and extents
  inside the window.
- Browser computed-style audits at 1908/1440/900/760/520 confirmed transparent
  idle backgrounds, `appearance: none`, 30px height, custom chevrons, accent
  focus rings, and zero document/row overflow.
- Genuine form selects (Playbook configuration, finding editor/export/
  lifecycle) remain intentionally distinct inset `.input` surfaces.
- Visual pixel-level sign-off was not available in this environment; evidence
  is native captures plus AT-SPI and browser computed-style/geometry audits.
