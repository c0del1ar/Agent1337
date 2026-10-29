# Offensive tool classes require loaded scope and default to high risk

The gateway already layers safety (operating modes, per-tool risk levels, approval gates) and treats program scope as a per-project opt-in — global scope enforcement was deliberately removed (PLAN/07, S9). As the toolset expands into red-team-class capabilities, that default would let the most destructive tool population run unimpeded in `full` mode on projects that never configured scope. Decision: tools introduced from the toolset-extension effort onward that belong to an offensive tool class must have a loaded program scope (the guard blocks otherwise, at prompt time) and default to RiskLevel high; the existing tool population keeps its current behavior.

## Considered Options

- **Status quo (per-tool opt-in scope)** — rejected: the new classes accumulate silent danger; the operator must remember to configure scope per project or nothing stops them.
- **Mandatory scope for every tool** — rejected: reverses the deliberate S9 decision and breaks benign general-purpose use (file identification, OSINT) on projects without a program.

## Consequences

Offensive-class tools are inert in projects without program scope; the cheap mitigation is one-click scope sync from HackerOne. When implemented, `DESIGN/SECURITY.md` must be updated to describe the class-level rule alongside the existing layers.
