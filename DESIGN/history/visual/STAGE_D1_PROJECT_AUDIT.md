# Stage D.1 — Project & Investigation Workspace Audit

> **Historical record.** This document records a completed stage of the Phantom Purple visual migration. The exhaustive native capture sets it references were retired during F.5 documentation consolidation; only the curated synthetic showcase in `docs/screenshots/showcase/` is retained. Keep this for engineering context; it is not an active implementation instruction.

Audited at `feat/design/phantom-purple-foundation` / `9832288` before Stage D.1
edits. No backend, scope, gateway, lifecycle, evidence, or report behavior is in
scope.

## 1. Component tree & current styling ownership

`App.tsx` mounts `ProjectWorkspace` inside the central chat tile (with its
existing tile header/action boundary). `ProjectWorkspace` owns:

- Project shell: `.project-workspace`, `.project-ws-head`, `.project-ws-tabs`,
  `.project-ws-body`.
- Tabs: Overview, Chats, Runs (shared `RunsPanel` → `.pp-runs`), Assets,
  Findings, Reports.
- Overview: scope posture + `ScopeEvaluate` target check, project facts,
  active/recent work.
- Suspense modals: `ScopePanel`, `ReportCompareModal`.

Child surfaces:

- `ProjectAssetsPanel` (`pp-project-assets` target): inventory/filter/sort +
  selected asset detail, provenance/coverage, related findings (compact
  `EvidenceList`), related assets.
- `ProjectFindingsPanel` (`pp-project-findings` target): filter/sort/list +
  finding detail/editor, lifecycle transition, history/retests, supporting
  `EvidenceList`.
- `EvidenceList`: metadata-first evidence rows; explicit traffic/attachment
  reveal; redacted headers, bounded bodies; used in findings and asset detail.
- Reports section inside `ProjectWorkspace` + `ReportCompareModal`.

Legacy styling ownership:

- `shell.css` (~lines 5887–7340) owns every project/asset/finding/evidence
  selector. There are no project overrides in `premium.css`/`compositor.css`
  beyond global `.pill`, report-compare modal, and responsive rules.
- Existing Phantom rules: `.pp-ops .project-ws-tabs` shares tab language with
  Operations; `.pp-runs` already migrated in Stage A/B; Stage C modal surface
  covers `ReportCompareModal` chrome.

## 2. Nested-surface / hierarchy findings

| Area | Current problem | Target |
|---|---|---|
| Project shell | Header has a 34px icon tile, large padded banner feel; tab counts are pill chips; body background sits inside a card-like tile | Compact editorial header, plain icon, subtle floating Project Details disclosure, hairline tab underline, flat surface / flow sections |
| Overview | Every section is `.project-panel` with border + radius + background; facts and target results are inset boxes | Sections separated by hairlines; inline definition metrics; flat scope status dot + label; target result rows with status nodes; editorial recent rows |
| Assets | Inventory/detail sit inside panel + inset detail card; every asset row has bordered kind chip; provenance rows and related-finding blocks are each bordered cards | One exploration surface: flat inventory rows with a detail pane separated by hairline; kind as inline icon/label; provenance as hairline rows; related findings as flat rows + compact evidence; one inset only for metadata/technical output |
| Findings | List rows are bordered cards; detail pane is an inset card; description/remediation/lifecycle/asset rows each add more borders; severity/confidence/state are pill clusters | Flat editorial list with selected filament; detail column separated by hairline; severity (semantic dot + label) visually distinct from confidence (hollow marker + muted label); flat prose, lifecycle band, evidence rows; one technical disclosure/inset |
| Evidence | Each evidence row is a bordered card; compact rows add another inset; expanded detail nests bordered `pre` blocks inside an inset | Hairline-separated metadata-first rows; expanded detail is one inset well with internal hairline sections and borderless pre/body blocks; confidentiality behavior unchanged |
| Reports | History rows are `.project-report-card` file cards; header buttons outweigh discovery | Clean report-history list (checkbox/date/file/tasks/path/actions) with hairline rows and one comparison inspector (`ReportCompareModal`); export actions secondary |
| Report comparison | Coverage cards, technique rows, and tables have legacy card/inset styling inside the modal | Flat modal body: coverage summary as inline definition row, hairline tables/lists, semantic deltas; modal surface/header from Stage C remains |

## 3. Migration map (before edits)

| Component / file | Root scope | Markup changes | CSS ownership |
|---|---|---|---|
| `ProjectWorkspace.tsx` | `.project-workspace.pp-project` + `data-project-tab={tab}` | Root markers; Reports row classes/actions wrapper; overview unscoped class additions only where semantic | New Stage D.1 §13 under `.pp-project`; extend existing `.pp-ops` tab rules with `.pp-project` selector rather than duplicating |
| `ProjectAssetsPanel.tsx` | `.project-assets-panel.pp-project-assets` | Inventory header + row main/meta structure showing last seen; reorder detail to identity → observation context → related findings → related assets → coverage/provenance; explicit section labels | `.pp-project .project-assets-panel` block in §13 |
| `ProjectFindingsPanel.tsx` | `.project-findings-panel.pp-project-findings` | Add `pp-severity`, `pp-confidence` markers; reorder detail to identity → affected assets → description → evidence → remediation → lifecycle → technical details → history/retests while preserving all actions/text/classes | `.pp-project .project-findings-panel` block in §13 |
| `EvidenceList.tsx` | `.evidence-list.pp-evidence-list`; item kind modifier | Root/row classes + kind modifier; no reveal/redaction logic changes | `.pp-evidence-list` block in §13; expanded detail one inset well |
| `ReportCompareModal.tsx` | existing modal | Replace inline 11px footer button size with token size; no logic changes | `.report-compare-modal` internals in §13 |
| `RunsPanel` / `.pp-runs` | existing | No markup change | Ensure project-run wrapper has no card padding/border inside §13 |
| Legacy sheets | untouched | — | Document remaining ownership in `CSS_CONSOLIDATION.md`; no deletion because consumers remain unmigrated outside this stage |

## 4. Security & behavior invariants (must remain)

- Backend `ScopeEvaluate` / `authorizedScopeStatus` remain the only scope
  authority. Project, chat, or observed asset never authorizes a target; the
  explicit copy stays visible in Overview and asset detail.
- Assets/findings async request guards and project reset behavior unchanged.
- Finding lifecycle transitions, edit/save/delete, confidence/severity
  separation, event/retest history unchanged.
- Evidence lists never fetch traffic/attachment bodies until explicit reveal;
  sensitive headers redacted by default; body preview bounded; project ID
  passed on every fetch; no LLM injection introduced.
- Report export HTML/STIX, open, compare selection (max 2), retry/error/empty
  states unchanged.
- Cross-navigation: Overview → ticks/tabs; Asset → Finding; Finding → Asset;
  Finding → originating Task/Workbench; Evidence provenance → Task/Workbench;
  Project → Reports; report → project context.
- No new tabs/destinations; all existing labels/roles/test hooks preserved.

## 5. Verification plan

- Extend tests with semantic markers/class assertions only where useful; all
  existing project/assets/findings/evidence/report tests must pass unchanged.
- Browser computed-style audit at 1908×1027, 1440×900, 900×800, 760×800:
  no nested panel borders/cards, no overflow, selected states, list/detail
  responsiveness, dark/light token colors, evidence reveal/redaction.
- Native Wails production build; capture dark/light Overview, Assets/detail,
  Findings/detail + evidence reveal, Reports, empty/error, narrow, tab nav.
- Compare against Stage A/B/C screenshot sets; manual visual sign-off honesty.
