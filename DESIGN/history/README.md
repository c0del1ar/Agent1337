# DESIGN history

This directory preserves completed engineering records that are no longer
active implementation instructions. They are kept for technical context:
decisions, measurements, audits, and the reasoning that shaped the current
system.

## Index

| Directory | Contents |
|---|---|
| [visual/](visual/README.md) | Phantom Purple visual migration records (Stage A/B through Stage E), CSS consolidation history, and the superseded Obsidian Solid UI specification |

## Policy

- Active design references live directly in the parent `DESIGN/` directory
  (see [../README.md](../README.md)).
- Historical records must not contradict active contracts without an explicit
  note; when a historical decision is superseded, the active document is the
  source of truth.
- The exhaustive native screenshot capture sets referenced by these records
  were retired during F.5 documentation consolidation. Historical documents
  retain the fact that those captures were performed, but only the curated
  synthetic showcase in [docs/screenshots/showcase/](../../docs/screenshots/showcase/)
  is retained in the current tree.
- Git history still contains the original files and captures; this directory
  does not rewrite history.
