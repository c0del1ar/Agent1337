# 03 — Tool Registry & Tool Specifications

> Draft v1.1 · 2026-10-01 · Updated 2026-10-02

## 1. Philosophy

Tools are the application's execution capability. The list is fixed
(compiled-in), defined by the developer, with no dynamic plugin mechanism —
consistent with the closed-source positioning. Since PLAN/11, the registry
also contains `shell_run`, which runs any OS command under audit.

Every tool follows the same pattern so it can be reused in three places
without duplication:

1. **LLM runtime** — manifest → function-calling schema.
2. **Gateway** — JSON Schema for argument validation.
3. **UI** — render the parameter form from the same definition.

```
Tool Definition (one source)
   ├── LLM manifest (name, description, params)
   ├── JSON Schema (gateway validation)
   └── UI ParamForm (field type, default, limits)
```

## 2. Tool anatomy

```go
// internal/registry/manifest.go
type Tool struct {
    Name        string        // snake_case, stable (never rename)
    Version     string        // semver; bumped when behaviour changes
    Category    string        // discovery | service | web | utility
    Kind        Kind          // KindScanner (async, becomes a task) | KindUtility (sync)
    Description string        // 1–2 sentences, for the LLM
    Params      []Param       // seen by LLM + UI + gateway
    Limits      Limits        // hard numeric caps
    MitreID     string        // ATT&CK technique emulated (purple)
    MitreName   string
    Run         RunFunc
    Summarize   SummarizeFunc
}

type Param struct {
    Name        string
    Type        ParamType    // string | int | bool | enum | hostlist | url
    Required    bool
    Default     any
    Description string       // for the LLM: when and in what format
    Enum        []string     // for type enum
    Min, Max    *int64        // for type int
}

type RunFunc func(ctx context.Context, in Input, ev Emitter) (Output, error)
type Input struct {
    TaskID      string
    Params      map[string]any   // already schema-validated
    Attachments []Attachment     // user target files
    Workdir     string           // task artifact folder
}
```

`Emitter` is the interface to the task manager for progress/log/counter. A
tool knows nothing about Wails, the LLM, or SQLite — only `ctx`, input, emitter.

## 3. Categories & MVP tool list

### 3.1 Scanner tools (async → task)

| # | Tool | Function | Note |
|---|---|---|---|
| S1 | `discover_hosts` | ICMP/TCP/UDP ping sweep + ARP (one subnet) | Pure-Go fallback without privilege |
| S2 | `port_scan` | TCP connect scan + SYN if privileged (optional) | Top-ports + custom range |
| S3 | `http_probe` | HTTP(S) probe: status, title, server, tech | Framework detection (Laravel/WordPress) via fingerprint |
| S4 | `tls_inspect` | Certificate: expiry, SAN, weak cipher, protocol | Per host:port |
| S5 | `dns_enum` | Subdomain enum from an embedded wordlist | Configurable resolver |
| S6 | `service_banner` | Grab TCP banners (SSH, FTP, SMTP, Redis…) | Strict timeout |
| S7 | `dns_axfr` | Attempt a full zone transfer | Success = critical misconfiguration finding |
| S8 | `web_crawl` | Same-host crawl with an internal headless browser | See §3.1b |

### 3.1b `web_crawl` (browser render)

| # | Tool | Function | Note |
|---|---|---|---|
| S8 | `web_crawl` | Same-host crawl with internal headless Chromium (go-rod): render JS, collect links/titles/forms, optional screenshots | Uses a browser already on the user's system (env / PATH / Playwright cache); never downloads one automatically |

**Non-goal deviation note (`00-OVERVIEW.md` §5):** Chromium here is not an
*external scanner wrapper*; it is an **internal render engine**,
distributed/detected like the system WebView. Beyond that, the entire crawl
logic (BFS, dedup, depth/page limits, extraction) is the application's own
Go code. Screenshots are saved as PNG under `pages/`.

The **`url`** param type: only `http`/`https` scheme, host required (shape
validation; no scope — see `07-SECURITY.md` S9).

### 3.1c Purple team mapping (MITRE ATT&CK)

Every tool declares `MitreID`/`MitreName` — the technique it emulates. This
is the foundation of the purple workflow: each task can be rated
**detected / not_detected / unknown** + a rule ID by the blue team
(`07-SECURITY.md` S12), and the conversation report renders a **detection
coverage matrix** (emulation vs detection) as the primary deliverable.

| Tool | Technique |
|---|---|
| discover_hosts | T1018 Remote System Discovery |
| port_scan | T1046 Network Service Discovery |
| service_banner | T1592.002 Software Discovery |
| http_probe | T1595.002 Vulnerability Scanning |
| tls_inspect | T1590.004 Network Security Configuration |
| dns_enum | T1590.002 Gather Victim DNS Information |
| dns_axfr | T1590.002 (zone transfer — critical misconfiguration) |
| web_crawl | T1595.002 Vulnerability Scanning |

### 3.2 Utility tools (sync, fast, not a task)

| # | Tool | Function |
|---|---|---|
| U1 | `read_input` | Read a user target file → ID + line count + 5-line sample |
| U2 | `list_results` | List artifacts of earlier tasks in the conversation |
| U3 | `workspace_info` | Workspace info: path, disk space |

> **Design note:** `TaskInterface()` is **not a tool**. The task manager
> automatically creates a task and a card whenever a scanner tool runs — the
> model does not need to "open an interface". `WriteOutput` is also not a
> tool: writing artifacts is part of task completion.

### 3.3 Post-MVP tool list (not MVP scope)

`reverse_ip` (needs an external API → separate privacy decision),
`ssl_scanner` details, `smb_enum`, `snmp_walk`, `password_policy_check`,
`kerberoast`-adjacent checks. See `10-ALLINONE-TOOLKIT.md` for the wider
four-domain catalogue (pentest, reverse engineering, obfuscation, analysis).

## 4. Detailed MVP specifications

Each tool: **purpose, params, output, artifacts, summary, common errors.**

---

### S1 — `discover_hosts`

**Purpose:** find live hosts in a subnet/IP list.

| Param | Type | Required | Default | Limit |
|---|---|---|---|---|
| `targets` | hostlist | yes | — | ≤ 4,096 IPs (after CIDR expansion) |
| `method` | enum `icmp,tcp,udp` | no | `icmp` | — |
| `probe_port` | int | no | 44345 | 1–65535 |
| `timeout_ms` | int | no | 1000 | 100–10,000 |
| `concurrency` | int | no | CPU×2 | 1–512 |

Output per host: `{ip, alive, rtt_ms, method}`.

Artifacts:
- `live-hosts.txt` — one IP per line (compatible with other tools' input).
- `live-hosts.jsonl` — full metadata.

Summary: `{"scanned": n, "live": n, "no_response": n, "errors": n}` +
a 20-IP live sample.

**Privilege behaviour:** check raw-socket capability at startup; if absent →
ICMP degrades to TCP ping, logging `degraded` in the task log. A "Run as
admin" hint is informational only, never silently auto-elevated.

---

### S2 — `port_scan`

**Purpose:** scan TCP ports on a list of hosts.

| Param | Type | Required | Default | Limit |
|---|---|---|---|---|
| `targets` | hostlist | yes | — | ≤ 512 hosts |
| `ports` | string | no | `top1000` | `top100`, `top1000`, `full`, `N-M`, `list` |
| `timeout_ms` | int | no | 1500 | 100–10,000 |
| `concurrency` | int | no | CPU×2 | 1–1024 |
| `mode` | enum `connect,syn` | no | `connect` | `syn` needs privilege; auto-fallback |

Output per (host, port): `{ip, port, state, service, banner}`.

Artifacts: `open-ports.txt` (`ip:port service`), `open-ports.jsonl`,
`closed-unknown.jsonl` if requested via `include_closed` (default false).

Summary: `{"hosts": n, "open_ports": n, "filtered_or_closed": n, "errors": n}`.

**Rate safety:** default delay 0 (internal LAN); a `rate_limit_pps` option
exists for slow networks.

---

### S3 — `http_probe`

**Purpose:** probe HTTP(S) services on host:port; identify the framework.

| Param | Type | Required | Default | Limit |
|---|---|---|---|---|
| `targets` | hostlist | yes | — | ≤ 2,048 URLs/hosts |
| `ports` | string | no | `80,443,8080,8443` | ≤ 16 ports |
| `https_only` | bool | no | false | — |
| `timeout_ms` | int | no | 5000 | 500–30,000 |
| `follow_redirects` | int | no | 3 | 0–5 |
| `concurrency` | int | no | CPU×2 | 1–256 |
| `detect_framework` | bool | no | true | Laravel/WP/etc |

Output per target: `{url, status, title, server, tech[], framework, security_headers{}, tls: bool}`.

Artifacts: `http-report.txt` (human), `http-report.jsonl`.

Summary: `{"targets": n, "responded": n, "frameworks": {"laravel": 3, "wordpress": 1}}` + samples.

**Fingerprinting** uses static signs that can be extended without new scan
behaviour: cookie `XSRF-TOKEN` + `laravel_session` → Laravel; header
`X-Powered-By` + path `wp-login.php` → WordPress; etc.

---

### S4 — `tls_inspect`

| Param | Type | Required | Default | Limit |
|---|---|---|---|---|
| `targets` | hostlist | yes | — | ≤ 1,024 hosts |
| `ports` | string | no | `443` | ≤ 8 ports |
| `timeout_ms` | int | no | 5000 | — |
| `concurrency` | int | no | CPU×2 | 1–256 |

Output: `{host, port, subject_cn, issuer, not_after, days_left, sans[], protocol, cipher, self_signed, expired, weak_cipher}`.

Artifacts: `tls-report.txt`, `tls-report.jsonl`.

Summary: `{"checked": n, "expired": n, "expiring_30d": n, "self_signed": n, "weak": n}`.

---

### S5 — `dns_enum`

| Param | Type | Required | Default | Limit |
|---|---|---|---|---|
| `domain` | string | yes | — | any domain |
| `wordlist` | enum `small,default` | no | `default` | embedded, not from user disk |
| `resolver` | string | no | system | custom resolver IP:port |
| `concurrency` | int | no | 64 | 1–256 |

Output: `{name, ips[], cname, state}`.

Artifacts: `subdomains.txt`, `subdomains.jsonl`.

Summary: `{"checked": n, "found": n, "no_record": n, "errors": n}` + 20 samples.

**Embedded wordlist** (small/default) — part of the binary, not a user file,
so tool behaviour is consistent across installations.

---

### S5b — `dns_axfr`

| Param | Type | Required | Default | Limit |
|---|---|---|---|---|
| `domain` | string | yes | — | zone to transfer |
| `resolver` | string | no | system | DNS server IP:port (default :53) |
| `timeout_ms` | int | no | 10000 | 500–60,000 |

Output: records of the leaked zone (`{name, type, value, ttl}`).

Artifacts: `axfr-zone.txt`, `axfr-zone.jsonl` (written only on success).

Summary: `{"transferred": 0|1, "records": n}`. A successful transfer is a
critical misconfiguration finding; a refusal is the healthy case.

---

### S6 — `service_banner`

| Param | Type | Required | Default | Limit |
|---|---|---|---|---|
| `targets` | hostlist | yes | — | ≤ 512 hosts |
| `ports` | string | no | `22,21,25,110,143,3306,6379,8080` | ≤ 32 ports |
| `timeout_ms` | int | no | 3000 | 200–15,000 |
| `concurrency` | int | no | CPU×2 | 1–256 |

Output: `{host, port, service, version, banner, protocol}`.

Artifacts: `banners.txt`, `banners.jsonl`.

Summary: `{"probes": n, "grabbed": n, "errors": n}` + 20 samples.

---

### S7 — `web_crawl`

| Param | Type | Required | Default | Limit |
|---|---|---|---|---|
| `targets` | url | yes | — | ≤ 16 URLs |
| `max_depth` | int | no | 2 | 0–5 |
| `max_pages` | int | no | 25 | 1–200 |
| `same_host` | bool | no | true | — |
| `screenshot` | bool | no | false | — |
| `timeout_ms` | int | no | 10000 | 1000–30,000 |
| `concurrency` | int | no | 4 | 1–8 |

Output per page: `{url, status, title, links, forms[], depth, screenshot}`.

Artifacts: `crawl-report.txt`, `crawl-report.jsonl`, `pages/*.png` when
`screenshot=true`.

Summary: `{"pages": n, "links_total": n, "errors": n, "screenshots": n}` + 20 samples.

---

### U1 — `read_input` (utility)

| Param | Type | Required |
|---|---|---|
| `attachment_id` | string | yes |

Output: `{attachment_id, filename, entries, sample: ["10.10.0.1", …(max 5)]}`.

No artifact. **File content is not sent to the model** — only metadata + the
first 5 lines.

### U2 — `list_results` (utility)

No params (optional `task_id`). Output: the artifacts of the active
conversation's tasks. For when the user says "show me the results from earlier".

### U3 — `workspace_info` (utility)

Output: `{workspace_path, db_size_bytes}`.

## 5. `hostlist` validation

`hostlist` is a special parameter type accepting:

1. **Attachment reference** (`att:<id>`) — a file of IPs/hostnames/CIDRs, one
   entry per line, `#` = comment.
2. **A direct CIDR** (`10.10.0.0/24`).
3. **A single IP/host.**
4. **A task reference** (`task:<id>`) — expands to that task's live/open results.

CIDR/hostlist expansion happens in the gateway (before execution) for shape
validation and `task:<id>` references. **No scope check** (removed —
`07-SECURITY.md` S9): any target the user provides is allowed as long as its
shape is valid.

The **`url`** type follows the same rules: `http`/`https` only, host
required, `task:<id>` supported.

## 6. Scanner tool output contract

All scanner tools return:

```go
type ScanOutput struct {
    Rows        []Row    // result rows (for the store / UI table)
    Counters    map[string]int64
    Artifacts   []ArtifactRef
}
```

- `Rows` are written to SQLite in batches (see `06-DATA-MODEL.md`) → the UI
  Results table queries this, not the text file.
- `Artifacts` are referenced by the task; the physical files are written by
  the task manager.
- Every tool writes `task.log` containing an execution summary for debugging.

## 7. Adding a new tool (developer process)

1. Define the manifest (params, limits, description).
2. Implement `Run` + `Summarize` in `internal/tools/<name>.go`.
3. Register it in `tools/register.go` (`RegisterAll`).
4. Add a unit test + a local test server.
5. The LLM manifest updates automatically — no manual step.

**New-tool review checklist** (developer-only):

- [ ] Params have Min/Max or an enum — no free `any`.
- [ ] All output goes through `Emitter`/`Output` — no `fmt.Println`.
- [ ] Respects `ctx` cancellation within ≤ 200 ms.
- [ ] Does not call an external binary (that goes through `shell_run`).
- [ ] Has a test with a local dummy server.
- [ ] Safe default limits for a 1,000-host LAN.
- [ ] The LLM description explains when to use it vs. its neighbours.
- [ ] If a native equivalent exists for a common external tool, the
      native-first pattern table (`11-SHELL-AND-MULTIAGENT.md` §2b) is updated.

## 8. Decisions

| # | Decision | Reason |
|---|---|---|
| T1 | One definition → LLM + gateway + UI | Single source of truth, no drift |
| T2 | `hostlist`/`url` shape-validated in the gateway | Clean values + chaining before execution |
| T3 | Embedded wordlists | Consistent behaviour; independent of the user's disk |
| T4 | SYN scan opt-in + connect fallback | Runs without admin, upgrades when privileged |
| T5 | `TaskInterface`/`WriteOutput` are not tools | The task manager is automatic; the model needn't "manage the UI" |
| T6 | Raw output never enters LLM context | Cost + injection (consistent with R2) |
| T7 | Native tools take priority over shell | Prompt is not a guarantee; enforced in the gateway (PLAN/11 §2b) |
