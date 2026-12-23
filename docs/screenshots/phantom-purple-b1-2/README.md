# Phantom Purple Stage B.1.2 — Results Readability & Task Terminology

Captured from the native Wails build of `feat/design/phantom-purple-foundation`
(WebKitGTK `webkit2_41`) using the isolated profile copy `/tmp/phantom-b1-ws`.

| File | Surface | Notes |
|---|---|---|
| `01-results-normal-dark.png` | Task Detail — Results, normal drawer width | 600px drawer, fixed table layout fits without horizontal scroll; all 7 columns preserved (expand, Target, Port, Outcome, Detail, Time, Finding action); `Finding` stays on one line. |
| `02-results-normal-light.png` | Task Detail — Results, normal drawer width | Moonlit Lilac equivalent. |
| `03-results-narrow-dark.png` | Task Detail — Results, narrow drawer width | 520×820 native window (drawer ≈ 499px): compact labelled result rows (`Target`, `Port`, `Outcome`, `Detail`, `Time`, `Action`), no horizontal overflow. |
| `04-results-narrow-light.png` | Task Detail — Results, narrow drawer width | Moonlit Lilac equivalent. |
| `05-results-expanded-dark.png` | Expanded result row | Single inset detail surface with labelled facts and raw-JSON disclosure preserved. |
| `06-results-expanded-light.png` | Expanded result row | Moonlit Lilac equivalent. |
| `07-overview-dark.png` | Task Detail — Overview | Summary heading reads **Task summary** (single-task data); compact inline metrics and flat sections. |
| `08-overview-light.png` | Task Detail — Overview | Moonlit Lilac equivalent. |

All 8 captures were made against the final native build; the drawer uses the
same production components/CSS and real persisted task/result data.
