# Offensive tool classes require loaded scope and default to high risk

The gateway already layers safety (operating modes, per-tool risk levels, approval gates) and treats program scope as a per-project opt-in — global scope enforcement was deliberately removed (PLAN/07, S9). As the toolset expands into red-team-class capabilities, that default would let the most destructive tool population run unimpeded in `full` mode on projects that never configured scope. Decision: tools introduced from the toolset-extension effort onward that belong to an offensive tool class must have a loaded program scope (the gateway blocks otherwise, at prompt time via a system-prompt block and again at execution time), and the class always parks for approval — enforced in the gateway regardless of what the manifest or a `Gate` func claims, because a class is platform policy, not a per-call risk classification. Once scope is loaded, class targets are evaluated against it regardless of the project's guard flag (the glossary's "restricted to targets inside a loaded program scope"). The existing tool population keeps its current behavior.

## Considered Options

- **Status quo (per-tool opt-in scope)** — rejected: the new classes accumulate silent danger; the operator must remember to configure scope per project or nothing stops them.
- **Mandatory scope for every tool** — rejected: reverses the deliberate S9 decision and breaks benign general-purpose use (file identification, OSINT) on projects without a program.

## Consequences

Offensive-class tools are inert in projects without program scope; the cheap mitigation is one-click scope sync from HackerOne. When implemented, `DESIGN/SECURITY.md` must be updated to describe the class-level rule alongside the existing layers.
