# Workspaces, projects, and Authorized Scope

## Workspace vs project

Agent1337 has **one main workspace** and optional **projects** (registered
folders):

- The main workspace is `~/Agent1337` (or `AGENT1337_WORKSPACE`). It always
  contains the central SQLite database (`app.db`), the central audit log
  (`audit/`), logs, and workspace-level task data.
- A project is a storage/organization container with its own folder for
  project-scoped chats, task results, attachments references, and reports.
- Managed projects are created under `<workspace>/Projects/` with a marker
  file used for crash reconciliation (`.agent1337-project.json`) and an
  internal `.agent1337/` directory.
- You can register an existing folder as a project, but folders inside the
  main workspace or another project are rejected to avoid nested project
  ownership.
- Removing a project from the registry does not delete its folder; project
  history rows are cleaned up according to current behavior.

**A project is not an authorization boundary.** Creating or opening a project
grants no testing permission.

## Project context

Project/workspace context can steer the agent without changing gateway
policy:

- `AGENTS.md` (preferred) or `CLAUDE.md` in the project/workspace root is
  injected as instruction context. `AGENTS.md` wins over `CLAUDE.md` when
  both exist.
- Skills live in `.skills/` (`<name>/SKILL.md` or `<name>.md`). Only the skill
  index is kept in context; the model must call `skill_load` to read a full
  skill. Project skills take precedence over workspace/bundled skills for the
  same name.
- Bundled skills (authenticated-testing, report-writing, recon-methodology,
  scope-discipline, platform-reporting) are seeded copy-once into
  `<workspace>/.skills/` on startup; user edits are preserved.
- **Private/ephemeral sessions do not inject project instructions or the
  skills index.**

Instructions are guidance, not policy. The gateway still enforces scope,
deny lists, autonomy modes, and approvals.

## Authorized Scope

Authorized Scope is a per-project configuration of targets you are authorized
to test. Open it from the Project Workspace header/overview.

### Scope entries and matching

Supported entry kinds:

- `domain` — exact host.
- `wildcard_domain` — exactly one label under a domain (for example
  `*.example.com` matches `api.example.com`, not `a.b.example.com` and not
  the apex).
- `url` — host plus path prefix when a path is present.
- `cidr` — IP network.
- `mobile_app` / `other` — documentation of non-network assets; they never
  match network targets.

Exclusions always win over inclusions. Entries can be added manually or
synced from HackerOne.

### Bug Hunting Platform mode

- The global Bug Hunting Platform default is **off** (`bugbounty.enabled`).
- Per-project override is `inherit` (default), `on`, or `off`.
- Legacy scope configs with `guard=true` are treated as `on`.
- When effective mode is on and a project has a loaded scope, the scope guard
  blocks activity toward out-of-scope targets. No autonomy mode bypasses the
  scope guard.
- Some broad chained scanners declare `ScopeOmit`: out-of-scope targets are
  dropped per target and surfaced in the summary instead of rejecting the
  whole call; an all-targets-dropped call is still rejected.

### HackerOne scope sync

- Enter your HackerOne API token in **Settings → Bug Hunting Platform**
  (global token, stored in local settings, never pre-filled/displayed, never
  audited or shown to the model).
- Scope sync fetches structured program scopes and stores program metadata and
  entries in the project's scope config. Optional watch mode re-syncs
  periodically and records deltas.
- The token is a secret stored in local settings; treat the workspace
  database accordingly.

## Important boundaries

- **A project is not authorization.**
- **An observed asset does not automatically become an authorized target.**
- **Scope checks do not grant authorization.** They only enforce the
  boundaries you declared; you remain responsible for having permission.
- **The gateway remains authoritative.**
- Offensive-class tools require a loaded program scope and always park for
  approval — in every autonomy mode, including Full Access.
- Full Access does not bypass the scope guard, the global per-tool deny list,
  or the path deny list.
- `scope_add` lets the agent propose entries read from a platform page, but
  writing them is approval-gated and audited.

See [../../DESIGN/SECURITY.md](../../DESIGN/SECURITY.md) and
[ADR 0001](../adr/0001-offensive-tool-classes-require-scope.md) for the
enforcement contract.
