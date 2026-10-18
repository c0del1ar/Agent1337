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
| `InputKind` | Guides UI forms and docs: `network` (host/URL targets), `file` (user-attached samples), `none`. |
| `Params` | Shared by LLM manifest, gateway validation, and UI forms. Types: `string`, `int` (min/max), `bool`, `enum`, `hostlist` (CIDR/IP/hostname list, expanded and capped by `MaxTargets`), `url` (http/https enforced), `file` (**only** `att:<id>` — the model can never name a filesystem path), `json` (array/object passed through; the tool validates the shape — see §5). |
| `Gate` | Per-call risk classification (e.g. `shell_run` uses `shellrisk`). Level `high` → approval. Logic lives in the tool: the registry must not know what a "dangerous command" is. |
| `NativeFirst` | When the model reaches for `shell_run` but a native tool exists (`nmap` → `port_scan`), the gateway rejects and redirects, unless the user enabled the override in Settings (audited). The pair list belongs to the tool, not the routing layer. |
| `ChainStates` | Which result states other tools may consume via `task:<id>` (§4). Empty means legacy `live`/`open`. |
| `MitreID/Name` | Feeds the ATT&CK coverage matrix in reports. |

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

The eleven exploitation tools are also consumers: they take full URLs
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
fixed 30-entry dictionary.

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
5. Chain integration: if adding a NEW consumable state, update the
   consumers' expectations and the system prompt's chaining table
   (`internal/agent/context.go`), and the gateway's `chainStatesFor`
   path handles the rest from the manifest.
6. No changes needed in the agent loop, UI, or reports — manifests
   flow everywhere automatically. That is the point.
