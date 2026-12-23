# Phantom Purple Stage D.3.1.1 — Final Workbench Selection Visibility & Output Filter Layout

Captured from the native Wails production build of
`feat/design/phantom-purple-foundation` (WebKitGTK `webkit2_41`) using the
isolated fixture workspace `/tmp/phantom-d2-ws`.

## Capture index

| File | Surface | Notes |
|---|---|---|
| `01-selected-last-file-900.png` | Selected last file — 900×800 | `deep/12-final.txt` selected; complete row/selection treatment is inside the effective tree viewport with bottom margin. |
| `02-selected-last-file-760.png` | Selected last file — 760×800 | Same selection newly triggered at 760; complete row fully visible above the tree/preview boundary. |
| `03-selected-last-file-520.png` | Selected last file — 520×800 | Floating Workbench; complete row and filename visible with margin inside the effective tree viewport. |
| `04-output-inventory-toolbar-desktop.png` | Output task inventory toolbar — desktop | Search flexible width; compact 30px token-based status select with chevron. |
| `05-output-inventory-toolbar-520.png` | Output task inventory toolbar — 520×800 | Search compact (30px high, full width); status select below; inventory keeps remaining visible height. |
| `06-logs-filter-toolbar-desktop.png` | Logs filter toolbar — desktop | Search flexes into available width; level filter uses token-based select treatment. |
| `07-logs-filter-toolbar-narrow.png` | Logs filter toolbar — 520×800 | Logs search/level filters stack intentionally and remain reachable. |
| `08-output-toolbar-light.png` | Output toolbar — light | Moonlit Lilac representative; no gray native desktop select surfaces. |
| `09-workbench-selected-file-light-900.png` | Selected file — light, 900×800 | Moonlit Lilac representative for complete selected-row visibility. |

## Notes

- Fixture `deep/` contains 12 synthetic safe text files (`01-note.txt` …
  `12-final.txt`); no production data or secrets.
- Selection scrolling computes the intersection of the `.wb-tree` scroll
  container rect and all clipping ancestors (`overflow-y` hidden/clip/auto/
  scroll, excluding border widths), applies a minimal adjustment with a 4px
  edge margin, and runs in a post-commit animation frame. A small bottom
  padding preserves the margin when the last row is at maximum scroll.
- Selection scrolling is scheduled only for a new file selection or restored
  initial path; unrelated folder expansion, user scrolling, and layout-only
  changes do not re-trigger it.
- Stacked Output filter CSS keeps search at 30px height (`flex: 0 0 auto;
  width: 100%; height: 30px`) after the base search flex rule; task inventory
  rows and logs filter rows are independently owned by `.pp-workbench`.
- **Visual review limitation:** screenshot pixels were not available to the
  model in this environment. Captures are from the real native build and
  interaction/extent/browser geometry checks were performed, but human
  pixel-level visual sign-off remains outstanding.
