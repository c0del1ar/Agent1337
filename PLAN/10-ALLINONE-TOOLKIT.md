# 10 — Product Direction: All-in-One Agentic Offensive & Security Toolkit

> Draft v1.1 · 2026-10-02 · supersedes the narrow "internal network scanner" assumption

## 0. Summary & scope limits (READ FIRST)

The product evolves from "internal network scanner" into a **general-purpose,
agent-orchestrated security toolkit**: one desktop application with a set of
Go-native tools for offensive security, reverse engineering, obfuscation and
defensive analysis — the AI picks and chains tools, it does not do the work.

**Principles that DO NOT change** (the application's DNA, mandatory):

1. **Native Go, compiled-in, no plugins.** Tools are deterministic Go
   packages; the list is fixed; no free shell inside native tools. (The AI
   may run shell; see `11-SHELL-AND-MULTIAGENT.md`.)
2. **Append-only audit** for every action; only the user can change security
   configuration (never the model).
3. **Local by default.** Data and files do not leave the machine except
   summaries sent to the LLM provider.


## 1. Domain model

Four domains, one application. Each domain may use tools from another
(e.g. pentest uses reversing to understand a target).

```
┌───────────────────────────────────────────────────────────────────┐
│                     Agent1337 (single Go binary)                   │
│                                                                     │
│  ┌─────────────┐  ┌──────────────┐  ┌─────────────┐  ┌──────────┐  │
│  │  PENTEST &  │  │   REVERSE    │  │ OBFUSCATION │  │  THREAT  │  │
│  │  RED TEAM   │  │  ENGINEERING │  │ & HARDENING │  │ ANALYSIS │  │
│  └──────┬──────┘  └──────┬───────┘  └──────┬──────┘  └────┬─────┘  │
│         │                │                 │              │        │
│         └────────────────┴────────┬────────┴──────────────┘        │
│                                   ▼                                 │
│                     Native tool registry (compiled-in)              │
│                                   ▼                                 │
│       Gateway (schema + audit + gate) → Task Manager → Artifacts     │
│                                   ▼                                 │
│                  Agent runtime (LLM picks & chains tools)            │
└───────────────────────────────────────────────────────────────────┘
```

**Key cross-domain design:** not four applications, but **one registry** with
growing categories (`network`, `web`, `recon`, `exploit`, `binary`, `crypto`,
`obfuscation`, `hardening`, `analysis`). Everything already built (task
manager, event batching, artifacts, reports, ATT&CK mapping, detection
rating) applies to every domain unchanged. Shell execution and sub-agents
(`11`) extend reach beyond native tools.

## 2. Tool catalogue per domain

> Format: name · function · ATT&CK mapping (where relevant) · risk.
> `[EXISTING]` = already implemented; otherwise a milestone proposal.
>
> Update 2026-10-04: the last nine catalogue tools (`snmp_walk`,
> `macho_analyze`, `sample_meta`, `unpack_hint`, `decompile_hint`,
> `dex_analyze`, `dotnet_analyze`, `sigma_check`, `hash_lookup`) are
> registered and tested. Still open from §2.3: `obfuscate_config`,
> `anti_debug_scaffold`, `binary_sign` (generator-style, follow the
> `string_encode` pattern); `apk_extract` remains a future companion to
> `dex_analyze`.

### 2.1 Pentest & Red Team

| Tool | Function | Note |
|---|---|---|
| `discover_hosts` `[EXISTING]` | Host discovery | T1018 |
| `port_scan` `[EXISTING]` | TCP connect scan | T1046 |
| `service_banner` `[EXISTING]` | Banner grab + version | T1592.002 |
| `http_probe` `[EXISTING]` | HTTP probe + fingerprint | T1595.002 |
| `tls_inspect` `[EXISTING]` | Certificate inspection | T1590.004 |
| `dns_enum` / `dns_axfr` `[EXISTING]` | DNS enumeration, zone transfer | T1590.002 |
| `web_crawl` `[EXISTING]` | Crawl + screenshots | T1595.002 |
| `web_fuzz` | Directory/path fuzzing from an embedded wordlist → hidden endpoints. **Must be native** (Q10) so results feed the report & matrix | T1595.003 |
| `vuln_fingerprint` | Match banner/version against a local CVE base (embedded) → candidate vulnerabilities | T1592 |
| `web_vuln_probe` | Static-sign web checks: SQLi echo, reflected XSS, open redirect, header injection, LFI paths — **detection, not exploitation** | T1190 |
| `smb_enum` | Enumerate SMB shares/users | T1135 |
| `ldap_enum` | Enumerate the LDAP directory (domain, users, groups) | T1087 |
| `ssh_audit` | KEX/cipher strength, version, SSH config | T1592 |
| `snmp_walk` | Compact MIB walk | T1602 |
| `password_audit` | Offline password strength test against the user's **own** hashes (embedded wordlist; nothing leaves the machine) | T1110.002 |

Note: `password_audit` is **offline** (hashes on the user's machine), not
credential stuffing against a service.

### 2.2 Reverse Engineering

| Tool | Function |
|---|---|
| `file_identify` | Format detection (magic), architecture, packed/unpacked, compiler hints |
| `strings_extract` | Strings + filters (regex, min length, unicode), URL/domain/IP/path detection |
| `entropy_scan` | Per-section entropy map → detects encrypted/compressed regions |
| `pe_analyze` | Headers, sections, imports/exports, TLS callbacks, resources, signature |
| `elf_analyze` | Headers, sections, dynamic symbols, GOT/PLT, RELRO/NX/PIE/canary |
| `macho_analyze` | Headers, load commands, entitlements, code signature |
| `dex_analyze` / `apk_extract` | Manifest, permissions, classes/methods, native libs |
| `dotnet_analyze` | .NET metadata, namespaces/types/methods summary |
| `disasm_view` | Compact per-function disassembly (Go disassembler engine) |
| `decompile_hint` | Compiler-pattern mapping (e.g. Go/Rust) → structural hints |
| `crypto_identify` | Algorithm detection from constants/tables (AES S-box, RSA hints) |
| `unpack_hint` | Detect common packers (UPX etc.) + unpack hints |
| `diff_binary` | Compare two binaries → section/import/symbol differences |
| `sample_meta` | Safe sample metadata (no execution) |

All RE tools are **read-only** — samples are never executed.

### 2.3 Obfuscation & Hardening

| Tool | Function |
|---|---|
| `obfuscate_go` | Orchestrate garble (artifact + seed + hash) |
| `obfuscate_config` | Package an encrypted config (AES-GCM) + loader helper |
| `string_encode` | Encode strings/constants (XOR/base64/custom) → paste-ready Go source |
| `anti_debug_scaffold` | Anti-debug/anti-VM scaffold for the user's own binaries (lab) |
| `pe_entropy_pack` | Light packer for the user's own binaries |
| `binary_sign` | Sign + verify (hash, manifest) |
| `hardening_linux` | Compact CIS checklist: permissions, sysctl, services, SSH |
| `hardening_windows` | Checklist: policy, services, SMB signing, LSA, firewall profiles |
| `hardening_web` | Security headers, TLS, cookie flags, CSP (defensive) |
| `config_audit` | Audit common configs (nginx/apache/sshd) → remediation report |
| `compliance_report` | Findings summary + mitigation status (joins purple) |

### 2.4 Threat & Malware Analysis

| Tool | Function |
|---|---|
| `ioc_extract` | Extract IOCs (IP/domain/URL/hash/path) from files/logs |
| `yara_lite` | Static-sign rule matching (embedded, YARA-like format) |
| `log_analyze` | Log analysis (auth/web/syslog): suspicious patterns, timeline |
| `pcap_summary` | PCAP summary: hosts, protocols, top talkers, DNS/HTTP (read-only) |
| `sigma_check` | Evaluate simple events against Sigma-style rules |
| `mitre_map` | Map findings to ATT&CK techniques (reuses the existing rating engine) |
| `hash_lookup` | Compute & compare hashes (offline, no external API) |
| `decode_encoder` | Detect + decode common encodings (base64/hex/rot/URL, multi-layer) |

All analysis tools are **read-only**; no sample execution.

## 3. Cross-domain architecture needs

| Aspect | Current state | What to add |
|---|---|---|
| Registry | one list, `MitreID` | expanded categories; `RequiresPrivilege`, `RiskLevel` (info/low/medium/high) in the manifest |
| Gateway | schema + audit | per-risk policy: `high` tools require explicit user confirmation (never the model) |
| Task manager | async scanner + sync utility | RE/analysis tools are usually **synchronous utilities** (file input, not network) |
| File input | attachments as targets | attachments as **binary samples/artifacts** (hash, metadata, sandbox read) |
| Artifacts | txt/jsonl/png | add `binary`, `sqlite`, `report` (html exists), `dot`/graph |
| Reports | ATT&CK matrix | per-domain report sections + **hardening checklist** + **coverage score** |
| Detection rating `[EXISTING]` | per task | unchanged; the purple bridge for every domain |
| UI | chat + task | **per-domain workspace** (tabs), sample upload, lightweight hex/disasm viewer |

**Open decisions (to settle before a large milestone):**

- **O-1: External tool execution.** The "native Go" model limits tools to
  what we write. Alternative: a second execution model running
  user-allowlisted binaries (e.g. `hashcat`, `radare2`, `john`) through an
  audited path. This **violates the current non-goal** and enlarges the
  misuse surface — it needs an explicit decision and its own security design
  (per-invocation confirmation, sandbox, audit). *Note: partially addressed
  by PLAN/11 `shell_run` (Q9 — external tools only as plain shell commands,
  no structured adapters).*
- **O-2: High-risk tools** (`web_vuln_probe`, `password_audit`,
  `anti_debug_scaffold`) — a uniform user-confirmation pattern.
- **O-3: CVE/wordlist databases** — embedded size vs. optional download
  (offline-first vs. freshness).

## 4. Milestones

### M-A (cross-domain foundation) — ✅ DONE, prerequisite for every domain

1. Manifest: expanded `Category` + `RiskLevel` + `RequiresPrivilege` +
   `InputKind` (network/file/none). ✅
2. Gateway: a confirmation gate for `RiskLevel=high`; audit the user decision. ✅
3. Attachments as sample files (not just targets) + a "Use as sample" button. ✅
4. New artifact kinds (`binary`, `report`) + a lightweight viewer (hex/metadata). ✅
5. Reports: coverage score + a hardening section. ✅
6. Vertical: `file_identify` + `strings_extract` (the M-B first two tools,
   pulled forward so the foundation has a runnable demo). ✅

**Demo M-A:** run `file_identify` + `strings_extract` on an uploaded file,
then export a report with hash + IOC + ATT&CK map. ✅ (reachable: attach a
sample → the model chains both tools → export the conversation report; the
file_identify task renders in the ATT&CK section and its identify.json
carries the raw-file hash; strings artifacts carry the IOCs.)

As-built decisions are recorded in §3b below.

### §3b. M-A as built (2026-10-03)

| Decision | Reason |
|---|---|
| `RiskLevel` measures system/abuse impact, not scan noisiness | Recon tools (`discover_hosts`, `port_scan`, DNS, `web_crawl`, `web_fuzz`) = `medium` (network-active); `tls_inspect` = `low` (plain client behaviour); read-only file tools = `info`. The O-2 tools (`web_vuln_probe`, `password_audit`, `anti_debug_scaffold`) land as `high` in their milestones — the gateway policy for `high` already exists, so adding them never requires touching the gateway. |
| Manifest gate reuses the shell confirmation mechanism verbatim | `RiskLevel=high` with no `Gate` func synthesises a `GateVerdict` in the gateway and parks the task as `pending_confirmation` — one approval path, one auto-deny timer, one UI, instead of a second mechanism for a second gate kind. |
| Audit events split by gate source: `shell.*` for Gate-func tools, `tool.*` for manifest-gated tools | The audit trail must not accuse "shell" for a tool that never ran a shell. The approver identity (`local-user`) is recorded the same way. |
| `ParamFile` accepts ONLY `att:<id>` — never a path | The model must never be able to point a file tool at arbitrary user files (`~/.ssh/id_rsa`, `/etc/shadow`). Resolution: attachment must be attached in THIS turn, must exist, ≤256 MB, path confined to the workspace. Mutation-verified: literal-path calls are rejected. |
| `file_identify`/`strings_extract` are scanner-kind tasks, deviating from §3's "sync utility" expectation | Utilities have no workdir → no artifacts → no report section → the M-A demo (report with hash + IOC) breaks. Scanner tasks reuse artifacts, logs, cancellation, and the report pipeline unchanged; local-file latency is negligible. |
| Sample hashes are raw-file hashes (`io.Copy`), attachment import fixed to match | The old importer hashed scanner-line output (with artificial `\n`, `\r`-stripped, line-length-limited) — not the file. `file_identify` reports hashes in an exported report; they must equal `sha256sum`. |
| Attachment `kind` (`targets`/`sample`) is presentation + model metadata, NOT access control | Access control lives in the gateway resolution rule (above). The column tags the chip icon, the BuildContext metadata line, and legacy rows default to `targets` (normalised on insert, since an explicit empty string would override the column DEFAULT). |
| Hex viewer: backend `ArtifactHex(path, offset, length)` reads ≤4096-byte windows, workspace-confined, read-only | The viewer runs in the UI process; confinement and the read-only contract (never parse, never execute) are enforced backend-side, same rule as `ArtifactPreview`. |
| Coverage score counts rated tasks, not detections | `2/3 rated · 1 detected` makes UNRATED work visible — the matrix alone looks equally "green" whether 1 of 20 or 20 of 20 tasks were rated. |
| Hardening section renders rows of `Category=hardening` tasks as a pass/fail/warn checklist | The section contract ships in M-A (so M-D tools need zero report changes); no hardening tool exists yet, so the section appears only when such a task does — no empty noise. |

### M-B (Reverse Engineering) — ✅ DONE, highest value for "all-in-one"

`file_identify` ✅ → `strings_extract` ✅ → `entropy_scan` ✅ →
`pe_analyze` ✅ / `elf_analyze` ✅ → `crypto_identify` ✅ →
`disasm_view` ✅ (compact) → `diff_binary` ✅.

**Demo M-B:** analyse a PE/ELF sample end-to-end from chat, metadata +
strings + entropy map artifacts, AI summary. ✅ (attach a sample → the
model chains identify/strings/entropy → pe/elf_analyze for structure →
disasm_view for the entry/main functions → diff_binary when two builds are
provided; every artifact lands in the exported report.)

### §3c. M-B as built (2026-10-03)

| Decision | Reason |
|---|---|
| Engines are stdlib `debug/elf` / `debug/pe` + `golang.org/x/arch/x86` | The §5 mitigation "start read-only + mature Go engines" taken literally: no hand-rolled parsers, no new execution surface. `x/arch` is the only new dependency of the milestone. |
| `disasm_view` is decode-only, stated twice (manifest + output notes) | The read-only rule is the domain's DNA; decoding without executing is the entire point, and linear-sweep limits (no data-flow) are disclosed rather than hidden. |
| Function selection: symtab → dynsym → entry point, plus a `filter` regex | Real samples are usually non-stripped enough for symtab; stripped ELF/PE fall back to the entry point. The filter makes "disassemble main.main" a one-call ask instead of paging through runtime functions (which also sorted main.main out of the first-N cap during testing). |
| `entropy_scan` maps per-WINDOW first, per-SECTION second | Windows work on any file; sections (when ELF/PE parses) answer the actionable question "which region is encrypted?" — both land in one artifact, threshold 7.2/8 disclosed. |
| `crypto_identify` scans byte signatures with offsets and reports absence honestly | Constants (AES S-box, MD5/SHA-1/SHA-256/SHA-512 init/K, Blowfish P-array, CRC-32 table, RSA/EC DER OIDs, Ed25519 base point) are cheap, high-precision signals. The notes explicitly say a miss is NOT proof of absence — obfuscated tables break the scan. |
| Mitigations read from structure, not guesses: NX = PT_GNU_STACK without PF_X, RELRO = PT_GNU_RELRO (full when DF_BIND_NOW), PIE = ET_DYN, canary = `__stack_chk_fail` symbol | Each flag maps to a checkable structural fact; the report says "not found" per fact instead of one vague "hardened: yes/no". |
| Test fixtures are real compiled binaries (`go build` locally, `GOOS=windows` cross-compile), skipped when no toolchain | Hand-crafted headers verify only that the parser accepts the crafted file; genuine Go/PE binaries exercise real section tables, symbols, and mitigation flags end-to-end. |

### M-C (Pentest & Red Team continued) — ✅ DONE

`web_fuzz` ✅ **shipped early** (pulled forward from M-C into Phase 6 as a
prerequisite of the native-first gate, `11` §2b / `03-TOOLS.md` §3.1d) →
`vuln_fingerprint` ✅ → `web_vuln_probe` ✅ → `smb_enum` ✅ /
`ldap_enum` ✅ → `ssh_audit` ✅ → `password_audit` ✅ (offline).

**Demo M-C:** directory fuzzing + endpoint detection, CVE candidate
fingerprint, findings report with severity. ✅ (web_fuzz chains into
vuln_fingerprint on the probed banners; ssh_audit/smb_enum findings land
in the report; web_vuln_probe needs user approval — by design.)

### §3d. M-C as built (2026-10-03)

| Decision | Reason |
|---|---|
| `web_vuln_probe` and `password_audit` are the first production `RiskLevel=high` tools | The O-2 pattern ships for real: both park as `pending_confirmation` via the M-A manifest gate before a single request/hash is touched. The model cannot run them without the user. |
| web_vuln_probe = canary detection with HARD caps (8 requests/target, 32 targets, passive payloads) | §0 anti-spam is enforced in code, not prompt: caps and the detection-only payload set (error echo, reflection canary, redirect probe, CRLF, classic traversal) are constants. Findings are labelled KANDIDAT — the tool reports, the human confirms. |
| ssh_audit reads the server's KEXINIT with its own wire parser — ONE connection, handshake never completed | Algorithm probing (a handshake per algorithm) is 50+ connections per host — a misuse surface and §0 problem. Reading the KEXINIT reply yields the complete offered list in one connect. Wire detail learned the hard way and tested: the packet body starts with the padding-length byte, not the message type. |
| vuln_fingerprint matches against a small, dated, embedded base and always says so | §5 freshness rule: the base version string (`embedded-base-2026-10`) appears in the output and report. Results are version-range CANDIDATES; "no match" is explicitly not "secure" — a small honest base beats a fake-complete one. |
| password_audit is fully offline with no network code at all | §0: password audit targets the user's own hashes on this machine. Supported: unsalted md5/sha1/sha256 (auto by length or `algo:hex`), salted crypt lines counted as skipped honestly. Embedded seed list (~170 classic entries + variants) — small and dated, results limited to dictionary hits. |
| smb_enum splits into a self-written Negotiate probe + `go-smb2` for share listing | The probe (dialect, signing, encryption caps) is one packet pair — own code, unit-testable; share enumeration needs real SMB2 session logic, so the mature pure-Go client covers it. Guest/anonymous by default; at most ONE user-provided credential — never spraying (§0). |
| ldap_enum uses anonymous bind by default via `go-ldap/v3`, entry caps at 500 | Anonymous visibility is itself the finding; caps keep one search from flooding the workspace. |
| Network-tool targets accept `[]string` from the gateway AND comma-strings from direct/dev calls | Direct tool invocation (dev mode, tests) bypasses gateway expansion; tools that segfault on the wrong type at that boundary produce useless errors. One shared `targetsParam` helper normalises. |

### M-D (Obfuscation & Hardening) — ✅ DONE

`obfuscate_go` ✅ → `string_encode` ✅ → `pe_entropy_pack` ✅ →
`hardening_linux` ✅ / `hardening_windows` ✅ / `hardening_web` ✅ →
`config_audit` ✅ → `compliance_report` ✅.

**Demo M-D:** obfuscate a sample binary + audit one Linux host's hardening,
remediation report. ✅ (obfuscate_go builds the user's module with garble +
seed + hash manifest behind user approval; hardening_linux runs the local
checklist; compliance_report emits the remediation/status deliverable to
workspace Reports/.)

### §3e. M-D as built (2026-10-03)

| Decision | Reason |
|---|---|
| `obfuscate_go` is the ONE sanctioned external-tool exception to Q9 | The §2.3 catalogue explicitly names garble ("orchestrate garble, artifact + seed + hash") — that named entry is the exception; Q9's no-adapter rule still governs everything else. Guardrails: garble must already be in PATH (honest error + install hint, never auto-download), source_dir confined to the workspace, deterministic argv (`garble -seed=<seed> build -o …`), manifest records seed + original/obfuscated sha256. |
| `pe_entropy_pack` ships as pack+manifest+STUB SOURCE — deliberately NOT a runtime packer | A full packer (rewritten PE sections / in-memory self-exec) is a malware primitive; the defensive value does not justify it. What ships: gzip+tar archive with sha256 manifest, plus a paste-ready Go extraction stub the user compiles and audits themselves. The limit is stated in the tool output, the manifest, and the generated stub. RiskLevel=high either way (T1027.002). |
| `obfuscate_go` and `pe_entropy_pack` are RiskLevel=high | Both produce evasion-adjacent artifacts for the user's own code — exactly the O-2 family. The M-A manifest gate parks them for user approval before anything runs. |
| hardening_linux/windows audit the LOCAL machine, read-only, and degrade to honest `skip` rows off-platform | The app runs on the user's host — "audit one Linux host" means reading that host (permissions, sysctl, sshd). Windows checks run via registry on Windows (build-tag split); on Linux they yield skip rows — a checklist TEMPLATE, never fake pass/fail. Remediation text ships in every row. |
| `config_audit` detects config TYPE from content, not filename | Users attach config files with arbitrary names (att:<id>); directive fingerprints (PermitRootLogin / server_tokens / ServerTokens) route to the right rule set. Rules are compact and honest — "no findings" notes say the rule set is compact, not CIS-complete. |
| `compliance_report` is a utility that writes Reports/ files, not a task | Aggregation is sync work over data the gateway already has; utilities have no task workdir, but workspace_path is in Extra — JSON + self-contained HTML land in workspace Reports/ (the M-A "report" artifact kind made real). |
| `ConversationResults` extended with Detection + Category | The purple join ("what did we do vs what was detected") needs the user's detection ratings and domain grouping; the gateway fills both from the task row + registry, so compliance_report (and list_results' ledger) stay store-free. |
| Gotcha recorded: a file named `*_windows.go` is implicitly GOOS=windows | The shared manifest for hardening_windows lived in hardening_windows.go and silently vanished from Linux builds (go list IgnoredGoFiles). Renamed to hardening_windows_shared.go; the build-tag split (_windows.go / _other.go) carries the platform code. |

### M-E (Threat & Malware Analysis) — ✅ DONE

`ioc_extract` ✅ → `decode_encoder` ✅ → `log_analyze` ✅ →
`pcap_summary` ✅ → `yara_lite` ✅ → `mitre_map` ✅.

**Demo M-E:** analyse a file + logs, extract IOCs, build a timeline, map to ATT&CK. ✅
(attach the sample/log/capture → ioc_extract + log_analyze run in the chain →
pcap_summary triages captures → yara_lite confirms signatures → mitre_map
summarises ATT&CK coverage for the engagement.)

### §3f. M-E as built (2026-10-03)

| Decision | Reason |
|---|---|
| All six tools are RiskLevel=info and never execute the sample | Domain DNA (§2.4: "All analysis tools are read-only; no sample execution") — decoding, matching, and parsing only; the decode tool even states that its output is never executed. |
| IOC hash extraction masks long→short | A 64-char hex string contains a 40- and 32-char substring; extracting in order sha256 → sha1 → md5 with masking of already-matched spans prevents one hash becoming three findings. |
| decode_encoder multi-layer with per-layer heuristics | rot13 is an involution — without a vowel-ratio heuristic the decoder loops to the layer cap; hex requires length ≥16 AND a hex letter so ordinary numbers don't decode. Both heuristics are visible in tests. |
| pcap_summary parses classic pcap AND pcapng EPB with its own wire code, Ethernet link only | No cgo/libpcap dependency; both formats' block/record structures are small enough for a bounded read-only parser. Other link types fail with an honest error instead of garbage output. |
| yara_lite supports a DISCLOSED subset (literal, hex + ?? wildcards via pattern/mask, any/all/N of them, $id and/or) | A full YARA engine (pe.*, for-loops, modules) is out of scope; the subset covers the common IOC rules and the limitation is printed in every output. Wildcards need pattern+mask pairs — matching a literal 0x00 byte against '??' as a plain zero byte was a real bug caught by the hex-wildcard test. |
| Embedded yara rules are generic and dated (`embedded-rules-2026-10`) | EICAR, UPX marker, PowerShell -enc, PHP eval(base64_decode), credential-dumping marker — safe to ship, honest to label; users pass their own rules text for targeted scans. |
| mitre_map joins manifest MitreID + user detection ratings (no new source of truth) | The rating engine stays user-owned; the tool only aggregates — and surfaces UNRATED techniques so coverage gaps are visible instead of implied-green. |
| log_analyze detects format from content (auth/web/syslog) and reports brute-force success-after-failures | The strongest triage signal in auth logs is an Accepted login from an IP that just failed 5+ times — it is its own finding kind, not just a failed-login count. |

### Cross-domain backlog (after M-E)

Per-domain playbooks (tool chains), a graph between findings, collaborative
workspaces, compact STIX import/export, plugins (still rejected).

## 5. Risks & mitigations

| Risk | Impact | Mitigation |
|---|---|---|
| Misuse of offensive tools | High | Audit + high-risk gate + legal documentation (EULA) + §0 limits |
| Scope explosion (4 domains at once) | High | Vertical per domain (M-A first, then one domain per milestone) |
| Weak RE tools without a mature engine | Medium | Start read-only + mature Go engines; compact disasm first |
| Stale CVE/wordlist base | Medium | Dated database releases + show the version in reports |
| Large binary (embedded data) | Low | Split data into optional, hash-verified release files |

## 6. Decisions

| # | Decision | Reason |
|---|---|---|
| P1 | Direction: general toolkit, 4 domains, AI orchestrates | Matches the product requirement (all-in-one agentic) |
| P2 | Tools stay native Go, compiled-in | Consistent DNA; audit & determinism for native tools |
| P3 | §0 scope limits are permanent | Legal & ethical; enforced by design |
| P4 | Purple/detection rating is the bridge across all domains | Unique value vs. a plain scanner |
| P5 | Cross-domain first (M-A), then one domain per milestone | Keep scope controlled |
| P6 | External tool execution (O-1) stays closed until an explicit decision; `shell_run` covers ad-hoc use | Non-goal still applies to structured adapters |
