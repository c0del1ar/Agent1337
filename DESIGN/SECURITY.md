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

## 4. File access is scoped four ways

- Tool `file` params accept an attached file/folder reference (exact
  filename, `folder/rel-path`, or `att:<id>`) — the model cannot name
  arbitrary paths.
- They also accept an absolute path the USER typed literally in this
  conversation (`internal/gateway/usertyped.go`). Authorization comes
  only from `messages.role = 'user'` content: assistant text and tool
  output never widen the set, so injected instructions cannot open
  files. Accepted forms are the exact typed path and paths beneath a
  typed directory; the parent of a typed path is not implied, and home
  or a volume root is never a blanket grant. The `paths.deny` list still
  wins, checked on the cleaned path and on the symlink target.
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
- `shell_run`: env allowlist, cwd confined to attachments plus
  user-typed paths (§4), output tail bounded.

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
credential values in plaintext (see the note at the end of §8). Running
it therefore sends those values to the configured provider. Set
`redact=true` when the provider must not see them.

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

Exploitation is native and bounded (the T1–T19 tools: sql_inject,
command_inject, lfi_read, ssti_eval, ssrf_fetch, rce_exec, cve_poc,
xxe_verify, nosql_inject, ldap_inject, jwt_audit, php_session_uaf,
forminator_upload, mainwp_register, nextjs_middleware_bypass,
vite_fs_bypass, n8n_form_file_read, grafana_path_traversal):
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
user's own token, and never writes raw tokens into findings.
php_session_uaf reproduces php2shell with a tool-built payload and a
fixed session-path/LFI-parameter corpus; its deliberate upload stall
can crash the target, so a 5xx or reset during the upload is reported
only as a crash indicator — the UAF is never claimed as proven
black-box, and confirmation requires the canary plus command output.
forminator_upload reproduces CVE-2026-15748 on a user-supplied
WordPress page: it submits the form with one tool-built forged field
record and one file from a fixed MIME-bypass corpus, locates the stored
file through the public media REST endpoint using a per-run canary
(no path guessing, no directory listing), and reports `confirmed` only
when the fixed recon commands actually executed and a second
independent canary reproduced the chain. A located-but-inert file
(served as source, or neutralised by .htaccess) is reported as
`write_confirmed` — never as RCE. The uploaded filename and payload are
tool-built; the model chooses only the page URL. mainwp_register
reproduces the MainWP Child < 6.1.2 passwordless-registration bypass
with a single tool-built register POST: the RSA key pair is generated in
memory and only the public half is sent, the private half is never
returned or stored, and the `server` field (dashboard URL) is deliberately
omitted because the chain does not need it and it would leave a bogus URL
in the target's options. The login name comes from the user (one name,
not a wordlist — no credential guessing). Confirmation requires the
plugin's own register=OK response, authentication cookies actually issued,
those cookies opening administrator-only pages, and the same pages NOT
being open without them. Cookie values are never persisted or quoted in
findings (names only), and the tool performs no post-exploitation and no
cleanup of the target. nextjs_middleware_bypass reproduces
CVE-2025-29927 with a single fixed header value — the middleware file
name repeated five times, the recursion depth Next.js itself uses — and
no payload at all: it never sends a command, a file, or a credential,
and never POSTs. The only model-supplied value is a list of paths; each
must start with `/`, and a value carrying a scheme, `..`, or a control
character is rejected rather than sanitised, so the host can never come
from the model. Confirmation is differential and three-way: the baseline
must be protected, a depth-one control value must stay protected, and
the depth-five value must return real protected content that is neither
a login form nor a catch-all page, reproduced on a second attempt. A
site that opens for any header value is reported as a different
mechanism, never as this CVE, and the version is not claimed.
vite_fs_bypass reproduces CVE-2025-30208 with a fixed query suffix
(`?raw??` / `?import&raw??`) on an `@fs` URL. It has no payload and no
credential, and the file corpus is fixed to well-known system files —
the model chooses only the target, so this is not a file-relay path and
it never reads application secrets such as `.env` or key material.
Confirmation is differential: the plain `@fs` URL must be blocked with
403, the bypass must return content matching that file's signature, and
a second suffix syntax plus a repeated baseline must reproduce it. A
server whose plain `@fs` URL already serves the file has no gate at all
and is reported as ungated, never as this CVE. n8n_form_file_read
reproduces CVE-2026-21858 with one fixed JSON body and no payload: n8n
calls `copyBinaryFile()` on `req.body.files` without checking that the
request is `multipart/form-data`, so the `filepath` in that body is
read. The body shape is tool-built and the file corpus is the same
fixed list of well-known system files — the model chooses only the
endpoint, so this is not a file-relay path, it cannot name a body field,
and it never reads the n8n database, config, or encryption key that the
real chain would need. Confirmation is differential and includes a
negative control: a per-run-random nonexistent path must return no file
signature, a real corpus path must return 2xx content matching that
file's signature, and a second read plus a repeated control must
reproduce it with identical content. A control that already yields a
signature means the response does not depend on the path sent, so
nothing is claimed, and the version is not claimed.
grafana_path_traversal reproduces CVE-2021-43798 with a fixed
13-level `../` sequence on the `/public/plugins/<id>/` static route,
which never normalises dot segments. Two corpora are fixed: the plugin
ids Grafana ships by default and the same list of well-known system
files — the model chooses only the target, so it can never name a file
or a plugin. Confirmation is differential and four-layered: the plugin
manifest must return 200 with that plugin's own id (proving the route
and the product), a per-run-random nonexistent path must yield no file
signature (proving the response depends on the path sent), a corpus
path must return 200 content matching that file's signature, and a
SECOND plugin id must return byte-identical content with the control
still closed. A host without the plugin route is reported as not this
target, and a control that already yields a signature means nothing is
claimed.

They never relay arbitrary queries,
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
