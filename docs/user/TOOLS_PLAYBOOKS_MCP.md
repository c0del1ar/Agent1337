# Tools, chaining, Playbooks, MCP, and skills

## Tools

- The in-app **Library → Tools** catalog is backed by the compiled-in tool
  registry and is the source of truth for individual tool metadata (name,
  version, category, risk, parameters, MITRE mapping, required binaries,
  chain states). Documentation does not maintain a manual tool count.
- Tool **availability** reflects whether required external binaries are
  present on your machine; availability is binary readiness, never
  authorization.
- Every tool call — native or MCP — passes the Go gateway: schema validation,
  deny list, autonomy mode, risk gate, scope guard, and audit.
- Tool classes include scanners (async tasks with results/artifacts/logs) and
  utilities (inline results). Some tools are thin wrappers around external
  binaries; missing binaries produce an error naming the missing program.
- Offensive-class and verification tools are bounded: they require loaded
  program scope where declared, always gate for approval, and use fixed
  corpora/limits rather than arbitrary model-supplied commands or payloads.
- `shell_run` is subject to native-first redirects and the Security & Privacy
  deny/path rules.

For authoring a tool, see [../../DESIGN/TOOLS.md](../../DESIGN/TOOLS.md).

## Chaining

- Results from one task can feed another with a `task:<id>` reference in a
  target/URL parameter, provided the producing tool's manifest declares
  compatible `ChainStates` (for example, confirmed/open rows).
- The model sees bounded summaries; it can reference task IDs to chain
  without seeing raw output.

## Playbooks

- **Library → Playbooks** stores reusable tool chains.
- A playbook is a list of steps (tool + params). String parameter values may
  contain `{{N}}` placeholders, replaced at run time with the task ID of step
  `N` for chaining.
- Running a playbook **requires a registered project**; an optional
  conversation must belong to that project.
- Playbooks are validated/inspected through the backend before running, and
  execution goes through the same gateway as model calls (validation, modes,
  gates, deny list, scope, audit). A playbook is not a side channel.
- Playbook runs create a Run visible in **Operations → Runs**, with step
  progress events.

## MCP integrations

- **Settings → Connections** registers and manages MCP servers.
- **Library → Integrations** shows status, tools and diagnostics. Only allowed tools can be referenced in chat. Use **Open Connections** to configure the server.
- Supported transports: `stdio` (command/args/env), streamable-HTTP (`http`),
  and legacy SSE (`sse`) using a URL; HTTP/SSE servers may send headers for
  authentication.
- MCP tools join the model's tool manifest and are validated, gated, risk
  classified (default medium; configurable per tool), and audited by the
  gateway. Per-server tool allowlists and timeouts are supported.
- One-click presets and an import parser are available in Settings; server
  diagnostics, test connection, restart, and OAuth connect/disconnect are
  exposed there.
- MCP server configs (including env/header secret values) are stored in the
  local settings database (`mcp.servers`). Secret values are excluded from the
  audit log and never sent to the model.
- MCP **resources** become workspace attachments only through an explicit user
  action; they are not auto-injected into model context. MCP **prompts** can
  be rendered into the composer.

MCP servers are user-supplied code running with your local privileges; the
gateway still mediates every model call.

## Skills and wordlists

- Skills are Markdown procedures in `.skills/` under the workspace/project
  root. The model sees an index and calls `skill_load` for the full body.
- **Library → Skills** lists discovered skills with enable/disable toggles
  and usage counts. Reveal opens the selected skill’s location. Open .skills folder opens the catalog folder. Disabled skills are excluded from the index.
- **Managed wordlists** (`wl:<name>`) resolve server-side only inside
  `<workspace>/wordlists/`; `..`, absolute names, and escaping symlinks are
  rejected. These are operator-placed files — keep secrets out of that folder.
