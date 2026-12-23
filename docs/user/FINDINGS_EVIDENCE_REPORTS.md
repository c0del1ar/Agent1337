# Findings, assets, evidence, Workbench, and reports

## Project Workspace

A project workspace organizes investigation output:

- **Overview** — Authorized Scope status/definition/enforcement, project facts,
  recent activity, report/storability states.
- **Chats** — project-scoped conversations.
- **Runs** — project-scoped runs, task/agent/gate timelines, parent/child
  links, and Workbench entry.
- **Assets** — project-scoped discovered assets/observations with provenance,
  edges, coverage, and related findings/evidence.
- **Findings** — structured findings, lifecycle transitions, evidence links,
  affected assets, markdown export, and retest history.
- **Reports** — project report history, HTML/STIX export, and report
  comparison.

Membership in a project is not authorization, and an observed asset does not
automatically become an authorized target.

## Assets and findings

- Assets represent observed/investigated targets and services with
  provenance. Findings can be linked to an asset by value or explicit affected
  asset relationships; cross-project asset IDs are rejected.
- Findings support severity (`critical`, `high`, `medium`, `low`, `info`),
  optional CVSS vector and Bugcrowd VRT ID, CWE, confidence, affected asset,
  body markdown, remediation markdown, evidence references, source tool, and
  platform metadata.
- Finding lifecycle states are explicit and transition-validated:
  `draft → submitted → triaged → resolved | duplicate | not_applicable |
  informative`. Terminal states have no automatic reopen path; recreate the
  finding if a state was wrong.
- Lifecycle transitions and retests are recorded as finding history. Findings
  can be exported as Markdown using `hackerone`, `bugcrowd`, or `generic`
  templates (rendered preview or file export into the project `Reports/`
  folder), and exports are recorded in report history/audit.

## Evidence

- Findings reference evidence identifiers (tasks, traffic, attachments, etc.)
  stored on the project. The finding detail view resolves evidence
  **metadata** by default; revealing detailed evidence content is a separate
  explicit user action.
- Traffic evidence may be redacted/revealed deliberately in the UI. Evidence
  resolution is project-scoped.

## Contextual Workbench

The Workbench is a project-contained, **read-only** overlay for inspecting
project artifacts:

- **Files** — bounded lazy tree and text/binary/PNG previews. Symlinks/reparse
  points and internal metadata (`.agent1337-project.json`, `.agent1337/`) are
  blocked; previews are bounded (text up to 256 KiB, PNG up to 5 MiB with
  dimension/pixel caps, binary hex first 4 KiB).
- **Output** — project tasks filtered by Run or all project tasks, with
  bounded logs/results, search/filter/pagination, and task/run links.
- **Artifacts** — generated artifacts with provenance (task/run/conversation/
  tool/status), bounded preview, and links to related reports/findings.
- **Terminal** — explicitly deferred/contained; no unrestricted OS shell or
  interactive PTY is exposed in Workbench.

Workbench bindings do not execute tools, call the LLM, or inject file/output
content into model context.

## Reports

- Export HTML reports per task, conversation, or project. Project reports
  include evidence and ATT&CK coverage/hardening content as rendered by the
  current report renderers.
- Export a project STIX 2.1 bundle (`*.stix.json`) derived from collected IOC
  data/artifacts.
- Every export writes a `report.export` audit event.
- Report history is stored per project (newest 100 rows per project kept by
  housekeeping; files on disk are not pruned). Detaching a project removes its
  history rows.
- The Reports tab supports comparing two snapshots (techniques
  gained/lost, detection transitions, task/counter/state deltas).

For exhaustive UI surface behavior, see
[../UI_UX_BEHAVIOR_MAP.md](../UI_UX_BEHAVIOR_MAP.md).
