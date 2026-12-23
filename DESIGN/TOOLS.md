# TOOLS — how to add one, how they relate, how output flows, and why

Everything a tool is lives in `internal/registry` (the manifest), one
file per tool in `internal/tools`, and the execution contract through
`gateway.Execute`. This doc is the authoring guide: the manifest
anatomy, the output design, how tools chain into each other, and the
reasons behind the rules.

## 1. The manifest — `registry.Tool`

A tool is data first. The model sees the manifest (name, description,
params), the gateway enforces it, and the UI renders forms from it.
One source of truth; nothing is hand-written in prompts.

```go
func PortScan() *registry.Tool {
    return &registry.Tool{
        Name: "port_scan", Version: "1.0.0",
        Category:  "service",          // discovery | service | web | shell | binary | hardening | analysis | utility
        Kind:      registry.KindScanner, // scanner (tasked, async) | utility (inline, sync)
        RiskLevel: registry.RiskMedium,
        InputKind: registry.InputNetwork,   // network | file | none
        MitreID:   "T1046", MitreName: "Network Service Discovery",
        ChainStates: []string{"open"},       // see §4
        MaxTargets:  512,                    // hostlist expansion cap
        Params: []registry.Param{
            {Name: "targets", Type: registry.ParamHostlist, Required: true, ...},
            {Name: "ports", Type: registry.ParamString, Default: "top1000", ...},
        },
        Run: runPortScan,
    }
}
```

Field-by-field, with the *why*:

| Field | Why it exists |
|---|---|
| `Kind` | `scanner` tools create tasks (async, worker pool, artifacts). `utility` tools run inline in the gateway and return their summary immediately — for things that are fast and local (list_results, workspace_info, todo_read/todo_write, ask_user). |
| `RiskLevel` | The uniform gate policy (O-2). `high` → the gateway parks the task as `pending_confirmation` until the user approves, **as a manifest rule, not a model decision**. `info` = read-only inside the app; `medium` = actively touches targets (the default for anything networked). |
| `Offensive` | Toolset-extension waves only (ADR 0001). Declares the offensive tool class: requires a loaded program scope (rejected with `class.block` otherwise, all modes) and always gates for approval — the class overrides both `Gate` verdicts and `ModeFull` gate-clearing, and forces `high` semantics even if the manifest says lower. Existing tools never set this. |
| `ScopeOmit` | Toolset-extension waves only (ticket #69). Changes scope-guard semantics for this tool from reject-the-call to filter-per-target: out-of-scope targets are DROPPED before execution (the list reaches the tool via `Extra["scope_omitted"]` and surfaces in the summary notes; the invoke audit records the count), and in-scope targets run. If every target is dropped, the call is still rejected. For broad chained scanners where one stale host must not kill the whole scan. |
| `InputKind` | Guides UI forms and docs: `network` (host/URL targets), `file` (user-attached samples), `none`. |
| `Params` | Shared by LLM manifest, gateway validation, and UI forms. Types: `string`, `int` (min/max), `bool`, `enum`, `hostlist` (CIDR/IP/hostname list, expanded and capped by `MaxTargets`), `url` (http/https enforced), `file` (**only** `att:<id>` — the model can never name a filesystem path), `json` (array/object passed through; the tool validates the shape — see §5). |
| `Gate` | Per-call risk classification (e.g. `shell_run` uses `shellrisk`). Level `high` → approval. Logic lives in the tool: the registry must not know what a "dangerous command" is. |
| `NativeFirst` | When the model reaches for `shell_run` but a native tool exists (`nmap` → `port_scan`), the gateway rejects and redirects, unless the user enabled the override in Settings (audited). The pair list belongs to the tool, not the routing layer. |
| `ChainStates` | Which result states other tools may consume via `task:<id>` (§4). Empty means legacy `live`/`open`. |
| `MitreID/Name` | Feeds the ATT&CK coverage matrix in reports. |

**ParamURL contract.** The gateway delivers every `ParamURL` param to
`Run` as a `[]string` (it splits comma/newline input, expands `task:<id>`,
validates http/https + host, and dedupes). Tools must read `url` params
only through `internal/tools/urls.go`: `singleURLParam(params, key)` for
single-target params (returns one validated URL; rejects missing, empty,
invalid, or multiple values instead of picking the first) and
`urlParams(params, key)` for list-valued params (accepts the gateway
`[]string` plus the legacy direct-call comma/newline string form). Do not
hand-roll another ParamURL parser.

## 2. Execution contract

```go
Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error)
```

- `in.Params` — already validated/expanded by the gateway: `hostlist`
  is a `[]string` of canonical hosts, `file` is an absolute path inside
  the workspace, everything else is type-checked.
- `in.Workdir` — the task's private folder
  `…/Results/<date>/<id>.tmp` (renamed to `<id>` on completion). Write
  ALL artifacts here; nothing outside it.
- `in.Extra` — gateway-injected context (workspace path, conversation
  results) so tools never touch the store directly.
- `ev` — `Emitter{Log, Counter, Progress, Row}`: progress to the UI,
  counters, and result rows. The tool has no idea Wails/DB/LLM exist.

Return `registry.Output{Summary, Artifacts}`.

### Output design — the part that matters most

**Raw tool output never reaches the model.** The model (and the task
card UI) see only:

```go
type SummarySpec struct {
    Tool     string
    Status   string            // completed | completed_with_errors | failed | …
    Counters map[string]int64  // e.g. {"open": 3, "closed": 97}
    Samples  []string          // ≤20 lines, e.g. "1.2.3.4 80 open"
    Notes    []string          // caveats, degradation warnings
    Fields   map[string]any    // tool-specific bounded data (e.g. shell stdout tail ≤4KB)
}
```

Rules, and why:

1. **Samples and Fields are bounded by the tool.** 20 samples, tails
   capped. An unbounded summary would blow the context budget the
   compaction system manages.
2. **`Row` is the unit of result data**: `{Target, Port, State, Detail,
   DurMS, Extra}`. `State` is a short lowercase verb from the tool's
   vocabulary (`live`, `open`, `found`, `responded`, `candidate`,
   `confirmed`, `banner`, `error`, …). The gateway chains on these
   states (§4) and reports group by them — pick states that read as a
   finding, not a log line.
3. **Artifacts** are files written into `Workdir`, declared as
   `{Name, Kind(text|jsonl|log|summary), Entries, SizeBytes}`. Raw data
   lives here; users open them from the task drawer (hex/preview).
4. **`summary.json`** written into the Workdir at completion carries
   Samples/Notes/Fields; the gateway reads it back for the model's tool
   result. This is why a finished task's summary survives restarts.

Report HTML (`internal/report`) is built from the same data: rows per
task, counters, ATT&CK matrix from the manifests, hardening checklists
from `Category`.

### Emitter counter contract

Emitter counters are additive. Emit per-event deltas, never a running
total after the loop. TaskSummary reads accumulated database counters:
`taskmgr` overwrites `Summary.Counters` with the emitter snapshot and
stores it in `task_counters`, so a per-attempt `ev.Counter("attempts", 1)`
plus a post-loop `ev.Counter("attempts", total)` doubles the ledger value.
If a counter is only emitted once after the loop, keep it that way; do not
also emit it incrementally.

## 3. How tools work end to end

1. Model (or playbook, or dev tool runner) calls `gateway.Execute`.
2. Gateway resolves the tool, **validates params**, expands targets
   (`att:<id>` → workspace file, `task:<id>` → chained results, CIDR →
   hosts, canonicalizing IPv6), checks the deny list, the autonomy
   mode, the gate — **then** submits to `taskmgr` (scanner) or runs
   inline (utility).
3. `taskmgr` runs the tool on the worker pool, batches emitter output
   into SQLite + `task.log` + UI events, finalizes the Workdir, writes
   `summary.json`.
4. The agent loop reads back a capped summary as the tool result; the
   task ledger keeps the conversation's task list visible to the model
   across turns.

Everything is audited at the gateway (`tool.invoke`), not inside tools.

## 4. How tools relate — chaining

Producers declare `ChainStates`; consumers reference a producer task
with `task:<task_id>` in any `targets`-like param. The gateway expands
it to that task's rows whose state matches the CONSUMER's expectations:

The authoritative producer→state list lives in `ChainTable`
(`internal/agent/chaining.go`) — `TestChainStatesDocumented` keeps it
in sync with the manifests; do NOT hand-copy it here.

| Producer | Consumable state |
|---|---|
| discover_hosts | `live` |
| port_scan | `open` |
| web_fuzz | `found` |
| http_probe | `responded` |
| web_vuln_probe | `candidate` |
| service_banner | `banner` |
| whois_lookup | `registered` |
| dns_records | `resolved` |
| cert_transparency | `subdomain` |
| username_profile | `account` |
| web_search | `result` |
| email_osint | `custom_domain` |
| github_profile | `repo` |
| wayback_urls | `url` |
| subdomain_takeover | `candidate`, `dangling` |
| ip_geo | `located` |
| social_links | `social` |
| telegram_lookup | `channel`, `account` |
| bluesky_profile | `profile` |
| gravatar_profile | `profile`, `account` |
| urlscan_search | `scan` |
| ripe_stat | `prefix` |
| vuln_fingerprint | `critical`, `high`, `medium`, `low` |
| cve_lookup | `critical`, `high`, `medium`, `low`, `unknown` |
| blocklist_check | `listed` |
| robtex_intel | `pdns` |
| keybase_lookup | `proof`, `account` |
| gitlab_profile | `project` |
| dockerhub_profile | `repo` |
| devto_profile | `article` |
| hackernews_profile | `story`, `comment` |
| mastodon_profile | `link` |
| sql_inject | `confirmed`, `metadata` |
| command_inject | `confirmed`, `cmd_output` |
| lfi_read | `confirmed`, `file_read` |
| ssti_eval | `confirmed`, `engine` |
| ssrf_fetch | `confirmed`, `redirect_only` |
| rce_exec | `confirmed`, `cmd_output` |
| cve_poc | `confirmed` |
| xxe_verify | `confirmed`, `file_read` |
| nosql_inject | `confirmed` |
| ldap_inject | `confirmed` |
| jwt_audit | `confirmed` |
| php_session_uaf | `confirmed`, `cmd_output` |
| forminator_upload | `confirmed`, `write_confirmed`, `cmd_output` |
| mainwp_register | `confirmed`, `admin_session` |
| nextjs_middleware_bypass | `confirmed`, `bypass` |
| vite_fs_bypass | `confirmed`, `file_read` |
| n8n_form_file_read | `confirmed`, `file_read` |
| grafana_path_traversal | `confirmed`, `file_read` |
| node_brotli_trigger | `confirmed` |

The nineteen exploitation tools are also consumers: they take full URLs
(`task:<id>` chained from web_vuln_probe's `candidate` state or given
directly), because an injection point is a URL plus a parameter, and
their output rows are themselves chainable — e.g. a `confirmed`
sql_inject URL feeds a follow-up run on the same point. The escalation
pair chains deeper: ssti_eval's `confirmed`/`engine` output feeds
rce_exec (same URL + param), and cve_lookup / exploit_intel findings
supply cve_poc's named-CVE filter. xxe_verify's blind-OOB mode shares
cve_poc's callback semantics (a literal target-reachable IP:port the
transient listener binds for the task only); jwt_audit takes a single
endpoint plus the user's own token — it audits, never cracks beyond its
fixed 30-entry dictionary. php_session_uaf takes the page URL plus an
optional list of LFI parameter names; its payload and session-path
corpus are fixed, and a 5xx during the paced upload is only a crash
indicator, never a confirmation. forminator_upload takes a WordPress
page URL and reproduces CVE-2026-15748 (Forminator Forms <= 1.56.1):
one tool-built forged field record, one file from a fixed MIME-bypass
corpus, then the file is located through the public media REST endpoint
by its per-run canary. Its states are mutually exclusive — `confirmed`
plus `cmd_output` when the fixed recon commands executed and a second
canary verified the chain, `write_confirmed` when the file was located
but is inert (served as source or neutralised by .htaccess), and
`unlocated` when nothing appeared in the media library. The located
file is only fetched from the target's own host: if WordPress reports a
`source_url` on a different host (a site configured with another
hostname than the one you scanned), the write is still reported as
`write_confirmed` with that reason, and the URL is not fetched. Re-run
against the host the site is configured for to get the execution
evidence. mainwp_register
takes a WordPress site URL plus ONE administrator login name (never a
wordlist) and reproduces the MainWP Child < 6.1.2 passwordless
registration bypass: it POSTs `function=register` with a public key it
generates and whose private half it discards, and reports `confirmed`
plus `admin_session` only when the site issued authentication cookies
AND those cookies opened administrator-only pages that stay closed
without them. Cookie values are never stored or quoted.
grafana_path_traversal takes a Grafana base URL and reproduces
CVE-2021-43798: a fixed thirteen-level `../` sequence under
`/public/plugins/<id>/` walks out of the plugin directory, because
that static route never normalises dot segments. Both corpora are
fixed — the bundled plugin ids and the same well-known system files —
so the model chooses only the target. Confirmation is differential:
`plugin.json` must return 200 carrying that plugin's own id (which
also proves the route exists and the target is Grafana), a control
traversal to a per-run random nonexistent path must return no file
signature, the real traversal must return 200 content matching the
file's signature, and a second plugin id must return byte-identical
content while the repeated control stays closed. If the control leaks
a signature the response does not depend on the path, so nothing is
claimed; if the plugin route is absent the target is never claimed.
nextjs_middleware_bypass takes a Next.js application URL and reproduces
CVE-2025-29927: it sends one fixed `x-middleware-subrequest` value — the
middleware file name repeated five times, which is Next.js's internal
recursion depth — to protected paths. There is no payload and no
credential: the model may name paths (each starting with `/`) but never
a host or a full URL, and a value carrying a scheme, `..`, or a control
character is rejected outright rather than cleaned. Confirmation is a
three-way differential per path: the baseline must be protected
(401/403 or a redirect to a login page), a depth-one control value must
stay protected, and the depth-five value must return 200 content that is
neither a login form nor a soft-404 page, then the hit is re-verified.
A site that opens for any header value is reported as a different
mechanism and never claimed as this CVE; the Next.js version is not
claimed because fingerprinting is unreliable.
vite_fs_bypass takes a Vite dev server URL and reproduces CVE-2025-30208
by appending one fixed query suffix (`?raw??` or `?import&raw??`) to an
`@fs` URL. It carries no payload and no credential, and the model cannot
name a file: the corpus is a fixed list of well-known system files
(`/etc/passwd`, `/etc/os-release`, `/etc/hosts`, `/etc/hostname`), so
only the target is user-chosen. Confirmation is differential — the plain
`@fs` URL must be blocked with 403, the bypass must return 200 content
matching that file's signature, and a second suffix syntax plus a
repeated baseline must reproduce it. A server whose plain `@fs` URL
already serves the file has no gate at all and is reported as `ungated`,
never as this CVE.
n8n_form_file_read takes an n8n Form Webhook endpoint URL and reproduces
CVE-2026-21858 ("Ni8mare"): n8n's form webhook calls
`prepareFormReturnItem()`/`copyBinaryFile()` on `req.body.files` without
first checking that the request is `multipart/form-data`, so a JSON body
carrying a client-controlled `filepath` makes the server read and return
that file unauthenticated. The tool sends one fixed JSON body and reads
the same fixed corpus of well-known system files as vite_fs_bypass —
there is no payload, no command, no credential, and no way for the model
to name a file or a body field; the endpoint is the only thing it
chooses. Confirmation is differential: a negative control naming a
per-run-random nonexistent path must return no file signature (proving
the body drives the read), a real corpus path must return 2xx content
matching that file's signature, and a second read plus a repeated
control must reproduce it with identical content. A control that already
yields a signature means the response does not depend on the path sent,
so nothing is claimed. The n8n version is not claimed; the affected
range is `>= 1.65.0 < 1.121.0`.
node_brotli_trigger takes a LOOPBACK lab URL and reproduces
CVE-2026-111497 — an out-of-bounds write in Node.js's Brotli decoder —
following the upstream PoC's own boundary: targets must be `127.0.0.1`,
`::1` or `localhost`, and a hostname that resolves outside loopback is
rejected. The tool builds the one fixed malformed stream and checks it
against the PoC's SHA-256 before sending, so the model never supplies a
payload, command, URL or callback. Three fixed transports cover the
upstream lab matrix: `framed` (4-byte length-prefixed TCP with a
two-stage trigger, the reference record/stock-node service on port
3000), `http_body` (chunked POST body with `Content-Encoding: br` for
body-parser labs), and `http_fetch` (a transient local origin, alive for
one attempt, that the target fetches — the same shape as cve_poc's
transient listener, but it only serves this one response). Confirmation
is differential: the lab's health check must pass first, then four
post-trigger checks must all fail. A patched build rejects the stream
(`ERR …`, `ERR__ERROR_FORMAT_BLOCK_SWITCH`, or a decompression error)
and stays healthy, which is reported as `rejected`; a target that
neither dies nor rejects is `survived`; a lab that is already unhealthy
before the attempt is an error, never a confirmation. The upstream RCE
profiles (exact Node v24.9.0 worker images) are deliberately not
implemented — their proof depends on binary offsets and allocation
order for one specific image — so this tool claims availability impact
only, and the prompt tells the model never to describe a confirmed run
as remote code execution.

Consumer kinds differ:

- **Hostlist consumers** (port_scan, discover_hosts, …) get bare hosts.
  A chained URL (`http://[::1]:8080/a`) is decomposed to its hostname —
  ports have their own params.
- **URL consumers** (http_probe, web_fuzz) get full URLs, scheme/port
  preserved; bare hosts become `http://host` (IPv6 bracketed).

This is how the model chains ("scan what discover_hosts found") without
ever copying hundreds of IPs, and how playbooks chain deterministically
(`{{N}}` slots expand to `task:<id>`). Design intent: **results flow
forward through state-filtered references, never through free text.**

Tools also relate *weakly* through the model: the system prompt's
batching and chaining rules tell the agent to run independent tools in
parallel and to wait for dependencies. That behavior is prompt-level
policy; the gateway stays the enforcement point.

## 5. Interaction tools — `todo_read`, `todo_write`, `ask_user`, `skill_load`

These four are the exception to "a tool only touches its own Workdir":
they carry conversation state, read project files, and (for `ask_user`)
block the turn. They are still ordinary manifests (`Kind: utility`,
`RiskLevel: info`, `InputKind: none`) — the effects are supplied by the
gateway through `Input.Extra`, so the tool files themselves never import
the store, the UI, or the agent loop.

| Tool | Effect | Injected as |
|---|---|---|
| `todo_read` | reads this conversation's task list | `Extra["todo_list"]` (`registry.TodoListFunc`) |
| `todo_write` | replaces the whole list (`[]` clears it) | `Extra["todo_save"]` (`registry.TodoSaveFunc`) |
| `ask_user` | emits `chat:ask`, blocks until the user answers | `Extra["ask_user"]` (`registry.AskFunc`) |
| `skill_load` | reads one `.skills/` playbook on demand | `Extra["skill_roots"]` (`[]string`) |

Wiring: `main.go` calls `gw.SetInteraction(agentRT)`; `gateway.utilityExtra`
binds the closures to the conversation id. Without a conversation the
closures are absent and the tools reject with "tidak tersedia" — a build
with no agent runtime must not let the model believe it asked something.

Why the list lives in `settings` under `todo.<convID>` rather than a new
table: it is one small document written whole, read whole, and deleted
with the conversation. `BuildContext` also re-injects it every turn as a
TASK LIST block, so a plan survives compaction without the model having
to call `todo_read` just to remember it.

`ask_user` is orchestrator-only. A worker has no user turn (`emit=false`)
and holding a worker slot while a human reads a question is exactly the
runaway the worker caps exist to prevent; the worker is told to put the
question in its final report instead. The blocking mechanism mirrors MCP
elicitation: emit an event, wait on a channel, let the answer come back
as a normal tool result. `chat:ask_closed` clears the card when the
answer arrives, the timeout (`askUserTimeout`, 10 min) hits, or the turn
is stopped.

`ParamJSON` exists for `todo_write.todos` and `ask_user.options`: the
gateway passes arrays/objects through untouched (decoding a JSON string
if the provider sent one) and the tool validates the shape. A manifest
that uses it should carry a `Schema` fragment so the model sees the
item structure.

### Project instructions and skills

Two context sources sit alongside the interaction tools:

- **Project instructions** (`internal/agent/instructions.go`) — the first
  of `AGENTS.md` / `CLAUDE.md` found in each root is injected as a user
  message right after the system prompt, capped at 8 KB per file and
  12 KB total. The block states explicitly that the file cannot override
  the tool manifest, approval gates, or the "findings come from tool
  results" rule, so a hostile instruction file is a documented
  non-vector rather than a prompt-injection path.
- **Skills** (`internal/skills`) — `<root>/.skills/<name>/SKILL.md` or
  `<root>/.skills/<name>.md`, with an optional `---` header carrying
  `name`/`description`. Only the index (name + one-line description)
  goes into the system prompt; `skill_load` returns the body, capped at
  20 KB. This is progressive disclosure: a growing playbook library costs
  one line per skill per turn, not its full text.

Both are resolved from `Gateway.RootsFor(convID)` — the conversation's
project folder first, then the main workspace — so `ContextProvider`
gains an optional `ProjectRoot func(convID string) (string, bool)`.
`skill_load` only ever receives that resolved root list; the model
supplies a skill name, never a path.

## 6. Checklist for a new tool

1. Write the manifest in `internal/tools/<name>.go`: honest
   `RiskLevel` (medium default for anything touching a target; `high`
   if destructive/credential-bearing), tight `Params`, `ChainStates`
   if results are worth chaining, `MitreID` if it emulates a technique.
2. `Run` writes rows + bounded summary + artifacts into `Workdir`.
   Sanitize anything echoed from target output.
3. Register it (the registry refuses duplicates at startup — that's the
   guard for accidentally shadowing a built-in).
4. Tests, matching house expectations: determinism (same input → same
   rows), fuzzer for the params parser, an IPv6-loopback case if the
   tool touches network targets, and a race run if it spawns goroutines.
5. Chain integration: declare `ChainStates` in the manifest and add the
   tool to `ChainTable` in `internal/agent/chaining.go` — the system
   prompt renders the table from that data, and
   `TestChainStatesDocumented` fails if the manifest and the table
   drift apart. The gateway's `chainStatesFor` path handles the rest
   from the manifest.
6. No changes needed in the agent loop, UI, or reports — manifests
   flow everywhere automatically. That is the point.
7. **Cross-platform files & compile gate.** A `_GOOS.go` / `_GOOS_GOARCH.go`
   filename is for a genuinely platform-specific implementation file
   (`computer_linux.go`, `hardening_windows_windows.go`) and creates an
   implicit build constraint; leave those names alone. Shared tests must
   not use an implicit platform suffix—Go silently skips them on other
   OSes. Put platform-specific tests in a neutral filename with an
   explicit `//go:build` constraint; remember an explicit build tag does
   not cancel an implicit filename constraint. Run all three gates for
   platform-sensitive changes:
   ```bash
   go run ./cmd/gooslint .
   GOOS=windows CGO_ENABLED=0 go build ./...
   GOOS=darwin CGO_ENABLED=0 go build ./...
   ```
   The filename lint and both full-module cross-compiles run in CI's early
   lint job.
8. **ParamURL params** go through the shared dual-type reader in
   `internal/tools/urls.go` (`singleURLParam` / `urlParams`); the gateway
   delivers `[]string`. Never read a single-target URL with a string-only
   assertion or pick `[0]` out of multiple entries.
9. **Emitter counters** are additive: emit per-event deltas, never a
   running total after the loop. `TaskSummary` reads accumulated database
   counters.
10. **Tests** reuse `internal/testutil`: `WaitTerminal` (DB-backed wait;
    fails on failed/canceled with the real reason), `WaitTerminalAny` only
    when asserting failure, and `AuditHasEvent` /
    `AuditHasEventForTool` (per-line JSONL field match, never substring).

## 7. The binary wrapper pattern

A **binary wrapper** delegates execution to a specialist program installed
on the operator's machine (hashcat, nuclei, ...) — for jobs where a native
reimplementation isn't realistic. It is still an ordinary registry tool: it
rides the same modes, gates, audit, and scope guard; there is no side
channel. The pattern (ticket #64, helpers in `internal/tools/wrapper.go`):

1. **Declare** the required programs in the manifest (`Tool.Binaries`).
   An entry may carry alternates separated by `|` (`"hashcat|john"` —
   any-of within the entry; entries are all-of). The **gateway enforces
   the declaration centrally**: a call to a tool with `Binaries` set
   fails with an error naming the missing program, even if `Run`
   forgets to check. Calling `RequireBinaries` in `Run` is the second
   guard, for direct use outside the gateway; `PickBinary` picks the
   first present alternative when the engine choice matters.
2. **Check presence first** when running the binary directly:
   `RequireBinaries(toolName, binaries...)` fails with an error that
   names the binary (the operator installs it; the model must never
   guess around it).
3. **Parse into structured rows**: run through
   `RunWrapped(ctx, ev, workdir, binary, args, parse)` — stdout becomes
   `Row`s like any native tool (feeds task_results, findings, reports,
   ATT&CK); stderr streams to the task log, and its tail — sanitized —
   accompanies a non-zero exit as `BinaryExitError`. Partial rows are
   returned even on failure.
4. **Subprocess hygiene** (SECURITY.md §5, same policy as MCP stdio and
   `shell_run`): the wrapped binary runs **inside the task `Workdir`**
   and inherits **only** `PATH`, `HOME`, and `TERM` — never the app's
   environment, so provider keys and settings never reach a subprocess.
5. **Register the native-first pairing** so the model is steered away
   from raw shell: the wrapper's constructor calls
   `nativefirst.Register(tool, why, binaries...)`, making
   `shell_run hashcat ...` redirect to the wrapper (override in Settings
   still applies, audited). Every registered target must exist —
   `TestNativeFirstToolsExist` enforces it.
6. **Declare a native sibling when one exists**:
   `NativeFirst: SiblingNativeFirst("native_tool")` redirects wrapper
   calls to the native tool for as long as it is registered. When no
   native equivalent exists (the usual reason a wrapper earns its
   place), omit this.
7. **Sanitize what the binary emits**: `RunWrapped` sanitizes the stderr
   tail; the `parse` callback owns the same duty for anything it copies
   from a stdout line into `Row` fields (§6 rule 2 — target output is
   untrusted).

The pairing table lives in `internal/nativefirst`; `Register` appends an
always-match rule for the wrapped binary and is called at startup only.

## 8. The in-process listener registry — the statefulness exception

Tools are stateless: everything they touch arrives via `Input`, results
leave via the `Emitter`, and a restart erases nothing that matters. The
C2-rehearsal arena (ticket #67: `listener_control` + `beacon_simulate`)
is the ONE deliberate exception — a package-level registry of live
simulation listeners a scanner can check in to by id. Its contract:

- 127.0.0.1 bind only; a token required per check-in (tokenless traffic
  is counted as noise, never as a check-in).
- Active TTL (default 30 min, max 2 h): the socket closes on time even
  with zero traffic; expired/dead listeners are deleted from the map.
- State is memory-only and dies with the app — an approved task that
  references a dead listener fails with a clear "start it again" error,
  never with fabricated check-ins. Beacon check-ins are fixed-header,
  empty-body GETs; the listener serves a fixed `ok` on the beacon path.
- **Serving (spec #71, ticket #73)**: a serve action hosts ONE
  simulation artifact per listener on a separate token-gated
  `/fetch/<id>` path — transfers stay distinct from check-ins so the
  T1105/T1071 evidence does not mix. The artifact is DATA: served
  verbatim (max 8 KB, one serve replaces the previous), never executed
  by anything in this app. Everything else in this contract — loopback
  bind, TTL, memory-only, restart honesty — is unchanged, and a
  hand-off one-liner in the serve summary carries the cross-machine
  scenario without the listener ever leaving loopback.

No other tool may hold process-scoped state — with ONE further deliberate
exception below (§9). If a future feature seems to need it, extend these
registries' contracts instead — don't spawn a third one.

## 9. The browser session registry — the second statefulness exception

The `browser_*` family (ADR 0002) drives ONE app-owned browser with a
**persistent profile** the user logs into via the Settings login window.
Unlike everything else in `internal/tools`, a browser session is live
process state — so it follows the same contract style as §8, implemented
in `internal/browser` and injected into tools as the
`registry.BrowserManager` interface via `Input.Extra["browser"]`
(injected into BOTH `utilityExtra` and `taskExtras`: gated `click`/`type`
park first and run later in the taskmgr worker with the same Extra):

- **Sessions are memory-only with an idle TTL** (default 15 min, max 2 h,
  setting `browser.idle_timeout_min`). A restart, idle expiry, or
  browser/relaunch kills them; the next call fails HONESTLY with
  "call browser_open first" — never fabricated page state. Logins are NOT
  process state: they live in the profile dir and survive restarts.
- **One tab per conversation** (`Input.ConvID` is the session key; the
  gateway now passes `ConvID` on both the utility path and to taskmgr
  workers). Browser windows visible by default; `browser.headless`
  setting can hide it.
- **Refs, not selectors**: `browser_snapshot` tags visible interactive/
  structural elements with `data-a1337-ref` and returns a compact
  role/name tree (≤ `max_chars`, ≤ 400 nodes, values truncated 200
  chars). `browser_click`/`browser_type` resolve a ref through the
  session's map; unknown/stale refs error immediately and honestly —
  the model re-snapshots instead of guessing locators.
- **Risk policy**: navigate/snapshot/screenshot = medium (flow in
  `standard`); click/type = high (park for approval — on a logged-in
  platform account a click can submit a report). Platform URLs are plain
  string params ON PURPOSE: the scope guard protects program targets,
  and the platform itself is not program scope (ADR 0002).
- **Secret hygiene**: the manager never reads or logs cookie values;
  screenshots (user evidence, 0600) and bounded snapshots are the only
  page-content exits; login is the user typing in the app's own login
  window — credentials never enter chat, params, or audit.
- **Two drivers behind one seam** (ADR 0003): chromium-family via
  go-rod/CDP (`driver_cdp.go`), firefox-family via a native WebDriver
  BiDi client (`driver_bidi.go`, gorilla/websocket). The snapshot JS is
  pure DOM walking — identical on both engines. Browsers are detected
  from installed binaries; `browser.binary` = auto (OS default first,
  then chromium-family, then firefox-family) or a pinned path. Profiles
  are per family (`browser-profile/<family>/`) — cookie stores are
  incompatible, so a login made in one family's window belongs only to
  that family's sessions. Input semantics differ honestly per driver:
  chromium types via `insertText`; firefox uses trusted keystrokes for
  short text and the prototype value-setter + `input`/`change` dispatch
  for long text (React/Vue-compatible). `web_crawl` stays CDP-only
  (go-rod) and errors honestly when only a Firefox-family browser
  exists. An old fork missing a BiDi command fails with an "update your
  browser" hint, never silent breakage.
- **Auth profiles ↔ browser session**: `browser_open` accepts the project's
  `auth_profile` alias (gateway-resolved, forced approval gate like every
  authenticated replay). Cookie-kind profiles become the session's cookie
  jar — applied per-host on navigation, with platform hosts (the login
  windows) excluded so the user's own platform login is never overwritten.
  Bearer/header profiles remain scanner-only (a browser cannot replay raw
  headers) and are rejected with guidance. Cookie values never reach the
  model, logs, or audit.
