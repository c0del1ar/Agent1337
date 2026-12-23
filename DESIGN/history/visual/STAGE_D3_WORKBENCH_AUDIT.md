# Stage D.3 — Contextual Workbench Audit & Migration Map

> **Historical record.** This document records a completed stage of the Phantom Purple visual migration. The exhaustive native capture sets it references were retired during F.5 documentation consolidation; only the curated synthetic showcase in `docs/screenshots/showcase/` is retained. Keep this for engineering context; it is not an active implementation instruction.

Audited at `feat/design/phantom-purple-foundation` / `b0cc980` before Stage
D.3 edits. Local branch matches `origin/feat/design/phantom-purple-foundation`;
the only untracked files are the pre-existing `.codebase-memory/` and
`.github/hooks/`. No backend, execution, filesystem-containment, or navigation
semantics are changed except restoring the originating Task drawer on Return.

## 1. Component tree & styling ownership

`App.tsx` keeps Workbench as a contextual full-canvas overlay inside the
central compositor canvas (`workbench` request state, `workbenchSeq`,
`openWorkbenchProject`, `openWorkbenchForTask`). The underlying tile,
workspace, project tab, Run selection, theme, and sidebar state remain mounted
while the overlay is open.

`WorkbenchPanel.tsx` owns:
- Shell: `.workbench-overlay` (rendered inside `.compositor-canvas`),
  `.workbench-head`, `.workbench-head-main`, `.workbench-back`,
  `.workbench-title-block`, `.workbench-origin`, `.workbench-tabs`,
  `.workbench-body`.
- `FilesPane` + `FilePreviewView`: `.wb-pane-grid`, `.wb-side-pane`,
  `.wb-pane-head`, `.wb-breadcrumb` / `.wb-crumb*`, `.wb-file-list` /
  `.wb-file-row`, `.wb-main-pane`, `.wb-preview*`, `.wb-hex-*`.
- `OutputPane` + `TaskOutputDetail`: `.wb-task-row`, `.wb-filter-row`,
  `.wb-output-detail`, `.wb-task-head`, `.wb-task-facts`, `.wb-task-actions`,
  `.wb-counter-row`, `.wb-output-toggle`, `.wb-output-section`,
  `.wb-log-list` / `.wb-log-line*`, `.wb-results-table*`, `.wb-results-foot`.
- `ArtifactsPane`: `.wb-artifacts-layout`, `.wb-artifact-row`, `.wb-artifact-*`,
  `.wb-related-grid`, `.wb-related-pane`, `.wb-related-row`, related reports
  and findings/evidence links.
- `TerminalPane`: `.wb-terminal-deferred`.

Entry points (all preserved):
- Project header `Workbench` button → Files, origin `project`.
- Project Workspace Reports row `Workbench` → Artifacts, origin `report`.
- Project Workspace Runs / Operations `RunsPanel` → Output, origin `run`.
- Task Detail Drawer `Workbench` → Output, origin `task`.
- Task Detail Files tab artifact action → Artifacts, origin `artifact`.
- Finding detail `Workbench` → Files, origin `finding`.
- Evidence task action `Open output in Workbench` → Output, origin `evidence`
  with task/finding ids.

Legacy styling ownership:
- `shell.css` lines ~8985–9716 own every Workbench selector, including
  `@container (max-width: 900px)` and `@media (max-width: 900px)` rules.
- `phantom.css` currently has only Stage C overlay chrome overrides
  `.workbench-overlay` and `.workbench-head` (surface/head only).
- No existing `.pp-workbench` scoped Workbench rules.

## 2. Backend and security contract audit

Audited `workbench_binding.go` and `workbench_binding_test.go`:
- `WorkbenchFiles`: registered project root only; cleans relative path;
  rejects absolute paths, drive/UNC/ADS-like names, traversal, NUL/control
  chars, `.agent1337-project.json`, `.agent1337/`; rejects symlinks/reparse
  points component-by-component and re-checks evaluation containment; hides
  symlinks/special files; bounds listings to 500 entries; returns safe
  project-relative paths.
- `WorkbenchFilePreview`: same path resolution plus contained open
  (`openWorkbenchContained`); text preview reads at most 256 KiB and returns
  invalid UTF-8/NUL as bounded binary; PNG preview validates size ≤ 5 MB,
  dimensions ≤ 8192 and ≤ 16M pixels; binary hex preview is limited to 4 KiB;
  HTML/SVG/Markdown remain inert text; path is always project-relative.
- `WorkbenchTask*`: proves task ownership through conversation workspace
  and/or Run project provenance, rejects contradictory provenance; logs are
  bounded tail (UI requests 300, backend cap 1000); results use the existing
  filtered result query with a bounded page (UI 100, backend cap 200).
- `WorkbenchArtifact*`: resolves artifact provenance through the owning task,
  requires the artifact path to resolve inside the registered project with no
  symlink/reparse escape, rejects external paths as unreadable, and uses the
  same bounded preview function. Paths are never absolute in Workbench.
- Workbench bindings are read-only and never execute tools, invoke the LLM,
  inject file/output content into model context, or create messages/tasks.

No backend capability is required for this migration. The existing lazy
`WorkbenchFiles(projectID, relPath)` contract supports an expandable tree by
requesting children on demand without a new binding.

## 3. Nested-surface & UX findings

| Area | Current issue | Target |
|---|---|---|
| Shell header | Stage C overlay surface exists, but header eyebrow is mono/uppercase, origin is a pill + mono string, title generic | Phantom sentence-case identity line, project/context breadcrumb, flat origin label with kind, Return/close right-aligned; shared underline tabs |
| Files | Single-directory browser with breadcrumb only; rows are sparse flat list; no hierarchy/tree connectors; file type implied only by icon; preview is a padded inset with head and meta | Lazy expandable project tree with indentation/connectors and expandable folder chevrons; editorial rows with inline type/size; selected filament; one preview surface with hairline header and one technical well |
| Preview | Text/image/hex each boxed separately; image frame and hex wrap add further borders; truncation note plain | One coherent preview area: hairline metadata header, single technical viewing surface (text/hex/image), human truncation/safety note |
| Output | Task facts are a bordered card; counters are pill cluster; output toggle uses legacy tabs; log list is a bordered well with mixed label styling; no task/run origin context beyond facts | Flat identity header with tool, status, run/task IDs, timestamp; facts as inline hairline definitions; logs/results as one technical inset well with clear level/warn/error distinction; preserve filters, paging, bounded tail |
| Artifacts | Related reports/findings sit in a striped two-pane grid of bordered rows (nested cards); artifact list uses pill chips; provenance facts boxed | Flat artifact inventory rows with inline kind/size/tool/date and selected filament; provenance as hairline definitions; related reports/findings as flat hairline rows in a quiet related rail, no per-row cards |
| Terminal | Deferred message centered in a narrow prose column; icon tile reads like an empty placeholder | Intentional editorial deferred state with clear reason, boundary list, and pointer to gateway `shell_run` / Playbook workflows; no fake prompt or input |
| Context & state | Workbench origin shown but Task drawer is closed when opening from Task and not restored on Return; switching tabs unmounts panes and loses scroll/search/selection | Restore originating Task drawer on Return/close for Task/FilesTab origins; keep visited panes mounted (hidden) so Files selection/tree, Output filters, and Artifacts selection survive tab switches; explicit origin labels and return labels; Escape continues to close |

## 4. Migration map (before edits)

| Component / file | Root scope | Markup/behavior changes | CSS ownership |
|---|---|---|---|
| `WorkbenchPanel.tsx` | `.pp-workbench` root on `workbench-overlay` | Add root scope marker; sentence-case context header; origin kind + label without pill; Return title/aria context; visited-pane retention wrappers | New Stage D.3 §15 under `.pp-workbench`; extend shared `.project-ws-tabs` group with `.pp-workbench` |
| Files (`FilesPane`) | `.wb-pane-grid` | Replace single-directory navigation with lazy expandable tree using existing `workbenchFiles` per directory; root loaded on mount; folder chevron/expanded state; nested lists for indentation/connectors; row type/size metadata; breadcrumb reflects active folder; selected file filament; refresh reloads expanded dirs; preserve initialPath preview expansion; preserve containment note and states | `.pp-workbench` file tree/tree connectors/row/preview rules |
| Preview (`FilePreviewView`) | `.wb-preview` | Keep same data fields; style as one preview surface with metadata header, single technical well for text/image/hex, inline binary/truncation notices; image width/height dimensions to avoid layout shift where available? use CSS max constraints | `.pp-workbench .wb-preview*` overrides |
| Output (`OutputPane`, `TaskOutputDetail`) | `.wb-pane-grid` | Keep contracts/filters/paging; flat task identity + facts hairline grid; counter/history inline; logs/results one inset well; output toggle uses shared Phantom tabs; warning/error semantic lines; preserve task/run actions | `.pp-workbench .wb-output-*` / `.wb-log-*` / `.wb-results-*` rules |
| Artifacts (`ArtifactsPane`) | `.wb-artifacts-layout` | Keep provenance/preview/report/finding actions; flat related rows; provenance hairline facts; artifact list editorial rows with inline type/size/tool; selected filament; detail header; preserve this Run marker as inline text | `.pp-workbench .wb-artifact-*` / `.wb-related-*` rules |
| Terminal (`TerminalPane`) | `.wb-terminal-deferred` | Keep deferred semantics/copy; restyle as intentional editorial state with boundary list; no inputs or fake terminal | `.pp-workbench .wb-terminal-deferred` |
| `App.tsx` | Workbench state | Track originating task drawer for Task/FilesTab entries; `closeWorkbench` restores prior drawer and clears on explicit navigation; Escape uses same close path; underlying workspace untouched | — |
| Tests | `Phase4LibraryWorkbench.test.tsx`, new Workbench tests | Add tree expansion/selection, loading/error/empty, text/binary/image preview, stored state across tabs, context restore, run/finding origins, responsive CSS ownership assertions | Keep legacy shell.css rules intact; update assertions to Phantom ownership where appropriate |

## 5. Security & functional invariants

- All file/task/artifact access remains through project-scoped read-only
  bindings; frontend never constructs filesystem paths.
- Tree expansion only calls `workbenchFiles(projectId, relativeDir)` for paths
  returned by the backend; no absolute paths or direct filesystem APIs.
- Preview size/kinds/truncation and inert HTML/SVG/Markdown behavior unchanged.
- No new tabs, no Terminal execution/PTY, no gateway bypass, no LLM injection,
  no backend feature.
- Existing origin/return navigation, task/run/finding/report/evidence links,
  Escape hierarchy, and underlying compositor state preserved.

## 6. Fixture & screenshot plan

- Extend isolated fixture project `/tmp/phantom-d2-ws/project` with safe
  non-secret files (`README.md`/text notes, nested `docs/`, `image.png`,
  `sample.bin`, long text, unsupported PNG extension/fallback) and persisted
  artifacts owned by the existing Surface Recon Tasks / Run. Keep usernames,
  hosts, credentials, and tokens synthetic.
- Capture native Wails screenshots in `the retired Stage D.3 capture set `:
  Files dark/light + selected file tree + text/image/binary previews, Output
  workspace + long/bounded output, Artifacts inventory + preview, Task entry,
  Run entry, Return navigation, Terminal deferred, and narrow 900/760/520
  layouts.
- Audit DOM/style geometry at 1908/1440/900/760/520 for overflow, action
  visibility, tree/preview reachability, and nested-surface flatness.

## 7. Verification plan

- Extend Workbench frontend tests; preserve all existing Stage A/B/C/D tests.
- `npm test`, `npm run build`, `npx tsc --noEmit`,
  `npm audit --audit-level=high`, `git diff --check`, native `wails build`.
- Backend bindings unchanged; run targeted Workbench Go tests and full Go
  suite if needed for regression confidence.
