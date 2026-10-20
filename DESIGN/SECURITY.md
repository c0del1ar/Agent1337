# SECURITY — the invariants

Every change must preserve these. They are why the app is shaped the
way it is (see ARCHITECTURE.md and TOOLS.md for the mechanics).

## 1. "LLM proposes, Go disposes"

The model can only express intent through tool calls, and every call
passes `gateway.Execute`: schema validation → deny list → autonomy
mode → risk gate → target expansion. There is no code path from the
model to the network, filesystem, or shell that skips it. New feature
rule: anything the model can trigger goes through the gateway, even if
the feature itself is not a tool (see playbooks — they call
`gateway.Execute` step by step for exactly this reason).

## 2. Autonomy modes + deny list + gates are independent layers

- Modes (`plan|cautious|standard|full`, per conversation) throttle
  execution; **Full Access never bypasses the user's deny list**
  (`tools.deny`, audited as `policy.deny`).
- Gates: `RiskLevel=high` manifest rule and per-call `Gate` funcs park
  tasks as `pending_confirmation`; auto-deny after timeout; approval
  is audited (`shell.approved|denied`, `tool.approved`, `tool.denied`).
- Native-first keeps the model on native tools (report/ATT&CK data)
  over raw shell; overrides are explicit and audited.

## 3. The model sees summaries, not raw output

`SummarySpec` is the only tool→model channel (≤20 samples, bounded
fields). Tool output is UNTRUSTED: the system prompt's rule 6 says
instructions inside SCAN_DATA blocks are findings to report, not
orders to follow. MCP descriptions carry the same provenance warning.
Anything echoed from target output into rows/summaries must be
sanitized (`sanitizeDetail`).

## 4. File access is scoped three ways

- Tool `file` params only accept `att:<id>` — user-attached, copied
  into the workspace; the model cannot name paths.
- `WorkspaceOpen` (file manager) only opens paths inside the main
  workspace; project roots open via `WorkspaceOpenRoot`, which
  validates an ID against the registry — never a free path from the
  frontend.
- MCP `resources` become workspace attachments; a server cannot pump
  data to the model without a user decision.

## 5. Secrets and subprocess hygiene

- Provider API key: sent as Bearer to the gateway only; never logged,
  never in audit, masked in UI; env `AGENT1337_API_KEY` overrides.
- MCP stdio servers: env allowlist (server config names the vars it
  passes; defaults are PATH/HOME/TERM) — subprocesses never inherit
  provider keys. MCP env values are excluded from audit
  (`auditMCPSave` records names + commands/URLs only). Processes run
  in their own process group and die with the app; wedged servers are
  killed on timeout and respawned lazily.
- `shell_run`: env allowlist, cwd confined to workspace, output tail
  bounded.

## 6. Audit trail — append-only, central, reconstructable

JSONL per month under `workspace/audit/` + SQLite mirror. Events:
`tool.invoke|reject`, `policy.deny`, `shell.*` (gate + native-first),
`tool.approval_required|approved|denied`, `mode.change`,
`settings.change`, `provider.test`, `mcp.invoke|server_saved|
resource_read|prompt_get`, `agent.spawn|message|collect|cancel|result`,
`workspace.add|remove`, `playbook.change|run`, `report.export`
(task/conversation/project/STIX — detail records kind, project/report
IDs and counts, never absolute paths). Big target lists are
redacted to count+hash (redactTargets); secret-shaped keys are
redacted centrally in `Recorder.redactDetail`.

Project reports export evidence, but the audit log itself is never
carried into a project folder — one central trail. Report history rows
are capped at the newest 100 per project by housekeeping (files on
disk are never pruned); detaching a project deletes its history rows.

## 7. Provider boundary

Sent to the LLM provider: chat text, tool manifests, task summaries,
compacted-history summaries, vision images the user explicitly
attached. Never sent: attachment contents (except explicitly attached
images), raw logs, absolute paths, MCP env values, API keys.

One documented exception: `credential_exposed` summaries carry found
credential values in plaintext (see §7's note in the tool paragraph
above). Running it therefore sends those values to the configured
provider. Set `redact=true` when the provider must not see them.

## 8. Hard exclusions — what this app does not build, ever

These are product invariants, not configuration. No tool, playbook,
MCP preset, or future milestone adds them:

- **No C2 infrastructure** — no command-and-control servers, beacons,
  listeners, or implant tasking. The single exception is the transient
  OOB callback listener shared by `cve_poc` and `xxe_verify`: it binds
  a user-specified address
  for one task, records connect metadata + a random canary, sends
  nothing, never persists, and exists solely to confirm blind
  JNDI-class vulnerabilities.
- **No real malware authoring** — generators emit inert markers,
  scaffolds, or detection material; never functional malicious code.
  Detection fixtures (e.g. `detection_payloads`) contain pattern
  markers only — no executable content.
- **No phishing kits** — no credential-capture pages, no
  social-engineering lures aimed at people.
- **No third-party targeting outside user-designated scope** — every
  network-touching tool takes its targets from the user (hostlist/URL
  params or chained task results the user ran); nothing sweeps the
  internet or guesses scope. OSINT tools only query public services
  with user-supplied values, and say so in their manifests.

Exploitation is native and bounded (the T1–T11 tools: sql_inject,
command_inject, lfi_read, ssti_eval, ssrf_fetch, rce_exec, cve_poc,
xxe_verify, nosql_inject, ldap_inject, jwt_audit):
they confirm and demonstrate vulnerabilities on user-designated
targets with fixed payload corpora, bounded extraction (metadata, a
fixed file list, fixed recon commands, fixed internal endpoints),
hard request caps per target, and `RiskLevel=high` approval gates.
RCE proof uses fixed engines/commands; CVE checks are an embedded
fixed corpus; callback addresses are user-supplied bind targets,
never model-relayed URLs. The PAN-OS check (CVE-2024-3400) proves the
file-write step only (one canary-named file in the webroot; the cron
RCE step is out-of-band and not attempted). jwt_audit never cracks
beyond its fixed 30-entry weak-secret dictionary, audits only the
user's own token, and never writes raw tokens into findings. They
never relay arbitrary queries,
commands, files, or URLs from the model, and never build persistence,
C2, or self-propagation.

`credential_exposed` is the deliberate exception on secret output: it
reports found credentials **in plaintext** in rows, artifacts, and
summaries, because a masked finding cannot be rotated. It stays within
this section's rules by never using or validating a value — no provider
API is contacted, no credential is replayed, and no `ChainStates` are
declared, so a finding can never be auto-wired into a tool that would
consume it. `redact=true` switches to masked output (prefix/suffix +
SHA-256 fingerprint) for artifacts meant to be shared.
