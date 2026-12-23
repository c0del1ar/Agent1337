# Phantom Purple Stage D.3.1 — Narrow File Selection & Output Filter Consistency

Captured from the native Wails production build of
`feat/design/phantom-purple-foundation` (WebKitGTK `webkit2_41`) using the
isolated fixture workspace `/tmp/phantom-d2-ws`.

## Capture index

| File | Surface | Notes |
|---|---|---|
| `01-workbench-900-selected-file.png` | Workbench Files — 900×800 | `deep/12-final.txt` (the final file in an expanded 12-file folder) is selected; internal tree scroll brings the selected row into view above the preview. |
| `02-workbench-760-selected-file.png` | Workbench Files — 760×800 | Same selected file after resize; internal tree scroll position remains valid and the selected row stays visible without page scroll jumps. |
| `03-workbench-520-selected-file.png` | Workbench Files — 520×800 | Floating 520px Workbench; selected final file remains visible inside the narrow tree region. |
| `04-output-toolbar-dark.png` | Output toolbar — dark | Token-based `All statuses`/`All levels` select treatment with custom chevrons; search occupies flexible width. |
| `05-output-toolbar-light.png` | Output toolbar — light | Moonlit Lilac equivalent. |
| `06-narrow-output-filter-layout.png` | Narrow Output filter layout — 520×800 | Search + filters stack intentionally; status/level selects remain reachable and inside the surface. |

## Notes

- Fixture folder `deep/` contains 12 synthetic safe text files
  (`01-note.txt` … `12-final.txt`); no production data or secrets.
- Selection visibility uses internal `.wb-tree` container scrolling only; it
  does not scroll the Workbench page or resize the tree/preview split.
- Selected-row scrolling runs only when selection changes or an initial
  Workbench file path is restored; unrelated folder expansion preserves
  user-controlled scrolling.
- Output filter markup reuses the Stage D.2.1 token-based select wrapper and
  `ChevronDownIcon`; existing labels, keyboard selection, and filtering
  behavior are preserved.
- **Visual review limitation:** screenshot pixels were not available to the
  model in this environment. Captures are from the real native build and
  interaction/extent/browser geometry checks were performed, but human
  pixel-level visual sign-off remains outstanding.
