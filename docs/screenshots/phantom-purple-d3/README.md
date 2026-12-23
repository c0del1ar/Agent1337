# Phantom Purple Stage D.3 — Contextual Workbench

Captured from the native Wails production build of
`feat/design/phantom-purple-foundation` (WebKitGTK `webkit2_41`) using the
isolated fixture workspace `/tmp/phantom-d2-ws`. Desktop captures are
1908×1027; narrow captures use the floating native window at 900×800,
760×800, and 520×800 (existing Wails minimum-size hint remains unchanged;
floating resize used for narrow acceptance).

## Capture index

| File | Surface | Notes |
|---|---|---|
| `01-workbench-files-dark.png` | Workbench Files — dark | Project-scoped lazy file tree with folders, inline type/size, containment note, and preview canvas. |
| `02-workbench-files-light.png` | Workbench Files — light | Moonlit Lilac equivalent. |
| `03-workbench-file-tree-selected.png` | File tree with selected file | `notes/` expanded with tree connector/indentation; `notes/scope.md` selected with preview. |
| `04-workbench-text-preview.png` | Text preview | `README.md` rendered as inert bounded text in the single preview well. |
| `05-workbench-image-preview.png` | Image preview | `evidence/screenshot.png` from a safe synthetic 640×360 fixture image. |
| `06-workbench-binary-preview.png` | Unsupported/binary preview | `evidence/capture.bin` rendered as bounded hex/ascii with truncation notice. |
| `07-workbench-output-workspace.png` | Output workspace | Task origin/status/facts, log filter controls, and bounded 300-line log tail well. |
| `08-workbench-bounded-text-preview.png` | Bounded long text preview | `notes/long-output.txt` over 256 KiB with backend truncation message. |
| `09-workbench-artifacts-inventory.png` | Artifacts inventory | Flat artifact rows with kind/size/tool/date/path and provenance; `scope.md` selected. |
| `10-workbench-artifact-preview.png` | Artifact preview | `screenshot.png` selected with image preview and Task/Run/project provenance. |
| `11-workbench-entered-from-task.png` | Workbench entered from Task | Header reads `From task · Task t_01MAH0K6DQ29P8QKFEFSNSDKZ9 · discover_hosts`. |
| `12-workbench-entered-from-run.png` | Workbench entered from Run | Header reads `From run · Run run_01MAH0K6DJSPYAA2DPTM76NK7D`. |
| `13-workbench-return-navigation.png` | Return navigation | After Return from Task-origin Workbench, the originating Task detail drawer is restored. |
| `14-workbench-terminal-deferred.png` | Deferred Terminal | Intentional deferred state explaining no interactive PTY/OS shell and pointing to gateway `shell_run`/Playbooks. |
| `15-workbench-narrow-900.png` | Narrow Workbench — 900×800 | Tree stacks above preview; tabs and header remain reachable. |
| `16-workbench-narrow-760.png` | Narrow Workbench — 760×800 | Stacked editorial tree + preview; zero horizontal overflow. |
| `17-workbench-floating-520.png` | Floating Workbench — 520×800 | Narrow floating compositor; controls and selected file remain inside the surface. |

## Fixture and verification notes

- Fixture project files are synthetic and non-secret: `README.md`,
  `notes/scope.md`, `notes/observations.txt`, a >256 KiB `notes/long-output.txt`,
  a generated 640×360 `evidence/screenshot.png`, `evidence/capture.bin`, and
  `evidence/bad.png`.
- Seeded fixture artifacts are tied to the real `Surface Recon` task
  `t_01MAH0K6JHCAHENK8Z07GB71JE` and Run
  `run_01MAH0K6DJSPYAA2DPTM76NK7D`; synthetic log lines exercise the bounded
  log tail.
- Native AT-SPI verified `Return to Task …` and `Return to Run …` labels,
  origin restoration, tab controls, and 520px control extents. All Workbench
  filesystem/task/artifact access remained read-only and project-scoped.
- **Visual review limitation:** screenshot pixels were not available to the
  model in this environment. Captures are from the real native build and
  interaction/geometry/state checks were performed, but human pixel-level
  visual sign-off remains outstanding.
