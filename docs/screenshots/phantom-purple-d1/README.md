# Phantom Purple Stage D.1 — Project & Investigation Workspace

Captured from the native Wails production build (`webkit2_41`) of
`feat/design/phantom-purple-foundation` against isolated workspaces derived
from the existing local profile copy. No backend, schema, scope, finding, or
evidence behavior was changed in the product.

| File | Surface | Notes |
|---|---|---|
| `01-overview-dark.png` | Project Overview dark | 1908×1027, project workspace inside compositor (chat solo), compact header, flat scope/activity sections, inline facts, recent rows. |
| `02-overview-light.png` | Project Overview light | Moonlit Lilac, toggled through the real rail control. |
| `03-overview-project-details.png` | Project details disclosure | Floating storage-path disclosure; does not expand the header into a banner. |
| `04-assets-dark.png` | Assets inventory dark | Editorial exploration list + flat detail pane; observed-asset ≠ authorized-target note visible. |
| `05-assets-light.png` | Assets inventory light | Moonlit Lilac equivalent. |
| `06-asset-detail-provenance.png` | Asset detail with provenance | Scrolled detail: observation context, related findings, related assets, coverage and provenance. |
| `07-findings-inventory.png` | Findings inventory | Flat list with severity + confidence visually distinct; flat detail pane and lifecycle/evidence sections. |
| `08-finding-detail-evidence.png` | Finding detail with evidence | Evidence rows and reveal actions visible. |
| `09-evidence-revealed.png` | Evidence metadata + explicit reveal | Traffic detail revealed, request headers expanded while sensitive values remain `[redacted]` until explicit reveal. |
| `10-reports-history.png` | Reports history | Hairline report rows with comparison checkbox, report metadata, and secondary Open/Workbench actions. |
| `11-narrow-project-760.png` | Narrow project workspace | 760×800; sidebar collapsed, layout stacks, tabs remain reachable. |
| `12-narrow-project-520.png` | Narrow project workspace | 520×800 floating window; single-column flow, no horizontal page overflow. |
| `13-project-tab-navigation.png` | Project tab navigation | 900×800; underline tabs with active Findings section preserved. |
| `14-empty-assets.png` | Empty assets state | Project with no observations; plain invitation to run discovery. |
| `15-empty-reports.png` | Empty reports state | Project with no exported reports; single primary export action. |
| `16-error-reports.png` | Report-history error state | Isolated error fixture; inline alert band with Retry, no card wrapper. |
| `17-error-findings.png` | Findings error state | Isolated error fixture; inline alert band with Retry. |

## Fixture notes

- The rich investigation fixture lives only in `/tmp/phantom-d1-ws` (copy of the
  existing local profile plus staged asset edges/coverage, linked findings,
  lifecycle/retest history, a captured traffic flow, bounded attachment
  evidence, and two report snapshots). The real workspace and production code
  paths are untouched.
- Empty states use `/tmp/phantom-d1-empty-ws` (project-scoped investigation
  rows removed). Error states use `/tmp/phantom-d1-error-ws`, where the
  isolated database's reports/findings tables are made unavailable after app
  startup so the UI's existing recoverable error paths can be captured.
- `880px` is the Wails native minimum width (`main.go:303`). The 760, 520, and
  900 captures were produced by resizing the floating window through
  Hyprland while keeping the production build and its window hints unchanged.
- All captures use `import -window` against the native client area; no mock
  rendering or browser screenshot was used for this set.

Compare with `docs/screenshots/phantom-purple-c/`,
`docs/screenshots/phantom-purple-b1-2/`, and `docs/screenshots/phantom-purple-b1/`.
