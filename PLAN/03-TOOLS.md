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
| S9 | `web_fuzz` | Path/directory fuzzing from an embedded wordlist | See §3.1d; required by the native-first gate (`11` §2b) |
| S10 | `shell_run` | Run any shell command as an audited task | See `11` §2; high risk requires user confirmation; not a sandbox |
| S11 | `file_identify` | Format by magic bytes, arch from headers, file hashes (raw), entropy + packed hint | M-A vertical (PLAN/10 M-A); read-only, sample via `att:<id>`; never executes the sample |
| S12 | `strings_extract` | Printable strings (ASCII + UTF-16LE opt) with IOC classification (URL/IP/domain/email/path) | M-A vertical (PLAN/10 M-A); read-only, sample via `att:<id>` |
| S13-S18 | binary analysis suite | `entropy_scan`, `pe_analyze`, `elf_analyze`, `crypto_identify`, `disasm_view`, `diff_binary` | M-B; see §3.1f |

`shell_run` is listed here because the native-first gate (`11` §2b) needs to
know when a shell call is genuinely unavoidable — but it is a special case,
not a peer of S1-S9: it is the one tool whose body is never sanitised. See
`11` §2 for the risk classification, §5a for what shipped in M-1, and §5b for
the native-first gate that shipped in M-1b.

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

### 3.1d `web_fuzz` (native-first prerequisite)

| # | Tool | Function | Note |
|---|---|---|---|
| S9 | `web_fuzz` | Enumerate hidden paths/directories on a web server from an embedded wordlist; reports status, size and redirect target | Plain HTTP, **no browser** — fuzzing needs thousands of cheap requests, not JS render |

**Why it is in the MVP:** the native-first gate (`11-SHELL-AND-MULTIAGENT.md`
§2b, decision Q10) rejects `ffuf`/`gobuster`/`dirb`/`dirbuster`/
`feroxbuster`/`wfuzz` in the shell and redirects the model to `web_fuzz`. If
`web_fuzz` did not exist, the gate would tell the model to call a tool the
gateway rejects as unknown → a live deadlock between `shell_run` and the
gateway. `web_fuzz` is therefore a **prerequisite of M-1b**, not a
parallel nice-to-have.

**Soft-404 calibration.** A server that answers `200` to every path would
otherwise mark the entire wordlist as found. Before fuzzing, the tool issues
one request per base URL to a random path that cannot exist
(`zz-agent1337-probe-<12 hex>`) and treats any response whose **status code
and body length both match** that baseline as not-found. The counter
`soft_404` and a summary note state how many hits were discarded this way,
so a report never silently claims 100% coverage of a catch-all server.

Deliberate limits: body is read up to 1 MiB and only its length is used
(status + length is the calibration signature — a content hash would require
downloading whole responses); redirects are not followed by default, so a
`30x` is itself a finding.

### 3.1e `file_identify` / `strings_extract` (M-A, binary domain)

First two RE tools (full catalogue: `10` §2.2, milestone M-B). Both are
scanner-kind tasks (artifacts + report + task card work unchanged), take a
`sample` param of type `file` that the gateway resolves ONLY from
`att:<attachment_id>` (user-attached file, ≤256 MB), and never execute the
sample. `file_identify` reports magic format, arch, raw-file
SHA-256/SHA-1/MD5, entropy with a packed hint; artifacts `identify.json`.
`strings_extract` writes `strings.txt` (capped 100k lines) + `iocs.json`.

### 3.1f M-B binary analysis tools (PLAN/10 §2.2)

| # | Tool | Function | Note |
|---|---|---|---|
| S13 | `entropy_scan` | Per-window + per-section Shannon entropy map → encrypted/compressed regions | Window default 4096; threshold 7.2/8; sections read from ELF/PE headers |
| S14 | `pe_analyze` | PE32/PE32+ headers, sections, import table, TLS callbacks, W+X section detection | `debug/pe`; flags WX sections as suspicious rows |
| S15 | `elf_analyze` | Headers, sections, DT_NEEDED deps, symbols, mitigations (NX/PIE/RELRO/canary), Go buildinfo | `debug/elf`; mitigation rows feed the report |
| S16 | `crypto_identify` | Algorithm detection from embedded constants: AES S-box, MD5/SHA-1/SHA-256/SHA-512, Blowfish, CRC-32, RSA/EC DER OIDs, Ed25519 base point | Signature scan with offsets; absence is explicitly not proof of absence |
| S17 | `disasm_view` | Compact per-function x86/x86-64 disassembly (decode-only) | `golang.org/x/arch/x86`; functions from symtab/dynsym or entry point; `filter` regex + caps |
| S18 | `diff_binary` | Two-sample diff: format/machine/size/hash, section tables, dependencies, first differing byte | Same-family/patch-diff triage |

All six: `RiskLevel=info`, `InputKind=file`, sample via `att:<id>` only,
decode/parse only — never execute (mutation of the read-only rule is the
thing tests must keep failing).

### 3.1g M-C pentest & red team tools (PLAN/10 §2.1)

| # | Tool | Function | Note |
|---|---|---|---|
| S19 | `vuln_fingerprint` | Match observed banner/version against a small, dated, embedded CVE base → CANDIDATES | `RiskLevel=info`, no network; base version shown in output (§5 freshness rule) |
| S20 | `ssh_audit` | Server algorithms from ONE connection (version + KEXINIT read, handshake never completed); each algo rated strong/ok/weak/deprecated | Own KEXINIT wire parser — no probing storms (§0) |
| S21 | `smb_enum` | SMB2 Negotiate probe (own parser: dialect, signing, encryption) + share enumeration via guest/anonymous or ONE credential | `go-smb2`; never password spraying |
| S22 | `ldap_enum` | rootDSE + user/group search, anonymous or one bind | `go-ldap/v3`; entry caps |
| S23 | `web_vuln_probe` | Canary DETECTION (SQL error echo, XSS reflection, open redirect, header injection, LFI paths) | **RiskLevel=high** (O-2) → manifest gate; hard caps: 8 req/target, 32 targets; never exploitation |
| S24 | `password_audit` | OFFLINE dictionary audit of user's own unsalted hashes (md5/sha1/sha256) vs embedded list + variants | **RiskLevel=high** (O-2) → manifest gate; no network at all |

### 3.1h M-D obfuscation & hardening tools (PLAN/10 §2.3)

| # | Tool | Function | Note |
|---|---|---|---|
| S25 | `string_encode` | Encode literals (base64/hex/rot13/XOR) → paste-ready Go source | Utility, info; pure text |
| S26 | `obfuscate_go` | Build the user's Go module with garble (seed reproducible) → obfuscated.bin + manifest (seed, hashes) | **RiskLevel=high** (gate); garble must be in PATH — never downloaded; the catalogue item is the SANCTIONED exception to Q9 |
| S27 | `pe_entropy_pack` | Compress a sample into .pack (gzip+manifest+sha256) + paste-ready extraction stub | **RiskLevel=high** (gate); deliberate limit: no runtime unpacker / self-executing binary (§3e) |
| S28 | `hardening_linux` | Local checklist: file perms, sysctl, sshd config, firewall/auditd presence | Read-only local; pass/fail/warn/skip rows |
| S29 | `hardening_windows` | Local registry checks: LSA PPL, SMB signing, UAC, NTLMv2, RDP NLA, wuauserv | Real checks on Windows; skip template elsewhere (build-tag split) |
| S30 | `hardening_web` | Security headers + cookie flags on user targets | One GET per target, defensive |
| S31 | `config_audit` | sshd/nginx/apache config vs hardening rules, remediation advice | Sample via att:<id>; content-based type detection |
| S32 | `compliance_report` | Aggregate all conversation tasks → findings + mitigation status (JSON + HTML to workspace Reports/) | Utility; uses ConversationResults incl. Detection + Category |

### 3.1i M-E threat & malware analysis tools (PLAN/10 §2.4)

| # | Tool | Function | Note |
|---|---|---|---|
| S33 | `ioc_extract` | IOCs from logs/files: md5/sha1/sha256, URLs, IPs, domains, emails, paths — deduped with counts | Hash matching long→short with masking (no double-count) |
| S34 | `decode_encoder` | Multi-layer auto decode (base64/hex/rot13/URL, ≤8 layers), per-layer scheme + preview | Heuristic rot13 detection (vowel ratio); never executes the result |
| S35 | `log_analyze` | SSH auth / web access / syslog: brute-force sources, success-after-failures, user enumeration, 4xx scanning, sensitive paths, per-minute spikes | Content-based format detection |
| S36 | `pcap_summary` | Classic pcap + pcapng (EPB): hosts, protocols, top talkers, DNS queries, HTTP requests | Ethernet link only; read-only triage, not Wireshark |
| S37 | `yara_lite` | YARA-LIKE subset scanning: literal + hex `??` wildcards (mask-based), any/all/N of them, `$id` and/or | Embedded dated generic rules; subset disclosed in output |
| S38 | `mitre_map` | Conversation tasks → ATT&CK techniques with detection coverage; unrated surfaced | Uses manifest MitreID + user detection ratings |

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
| web_fuzz | T1595.003 Active Scanning: Wordlist Scanning |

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

### S9 — `web_fuzz`

| Param | Type | Required | Default | Limit |
|---|---|---|---|---|
| `targets` | url | yes | — | ≤ 8 base URLs |
| `wordlist` | enum `small,default` | no | `default` | embedded, not from user disk |
| `base_path` | string | no | `""` | prefix for every word, e.g. `/app` |
| `extensions` | string | no | `""` | e.g. `.php,.html`; each word is tried bare **and** with each extension |
| `status_filter` | string | no | `200,204,301,302,307,401,403` | comma-separated 100–599 codes, or `all` |
| `match_size` | int | no | −1 | −1 = off; else exact body-length match |
| `follow_redirects` | bool | no | false | max 3 hops |
| `timeout_ms` | int | no | 8000 | 500–30,000 |
| `concurrency` | int | no | 20 | 1–50 |
| `max_requests` | int | no | 2000 | 1–20,000 |

Output per hit: `{url, word, status, size, kind}` where `kind` carries the
redirect location or content type.

Artifacts: `fuzz-report.txt`, `fuzz-report.jsonl`.

Summary: `{"requests": n, "found": n, "errors": n, "soft_404": n}` plus a
`status_<code>` counter per observed status code, + 20 samples. Notes record
that calibration is active and how many hits it discarded; when
`max_requests` truncates the run, a note says so instead of letting the
report imply full wordlist coverage.

Status/size/extension strings are validated inside `Run` (rejected with an
error), so a malformed `status_filter` never reaches the network.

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
