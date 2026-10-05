# 08 — Roadmap & Execution

> Draft v1.1 · 2026-10-01 · Updated 2026-10-02

## 0. Execution principles

- Vertical functionality first (one tool end-to-end), then breadth (more tools).
- Every phase has a **runnable demo** — not just code that compiles.
- Testing accompanies every phase (see §5).

## 1. Phases

### Phase 0 — Foundation (weeks 1–2) ✅

**Goal:** a skeleton app running on 3 OSes.

- [x] Repo init: Wails v2 + React + TS + Vite, CI config.
- [x] `internal/store`: SQLite + migration 0001_init + backup.
- [x] Design tokens (`05-UI-DESIGN.md`) → `frontend/src/design/tokens.css`.
- [x] Shell UI: sidebar + chat area + composer (dummy, no LLM).
- [x] Keychain stub + basic settings (theme).
- [x] `slog` logging + audit skeleton.

**Demo:** app opens, dummy chat, theme switch, DB created.

### Phase 1 — Task pipeline without an LLM (weeks 3–5) ✅

**Goal:** task manager + one tool (`discover_hosts`) end-to-end.

- [x] Full task manager (lifecycle, workers, batching, ring buffer).
- [x] Registry + manifest + gateway (schema + limits).
- [x] Full `discover_hosts` implementation (ICMP + TCP ping fallback).
- [x] Task card + detail drawer (Overview/Logs first; basic Results/Files).
- [x] Event bus + typed wrapper `lib/wails.ts`.
- [x] Cancel + crash recovery.
- [x] **"Direct mode" dev**: a dev button "Run discover_hosts" without chat —
      using the same gateway→taskmgr path as production.

**Demo:** scan a local /24, live progress + log + artifact.

### Phase 2 — Agent + chat (weeks 6–8) ✅

**Goal:** conversation controls the Phase 1 pipeline.

- [x] LLM client (OpenAI-compatible, streaming, retry).
- [x] Agent loop (iteration cap, ledger injection, history budget).
- [x] Function calling + JSON fallback wiring; gateway wiring.
- [x] Utility tools: `read_input`, `workspace_info`, `list_results`.
- [x] Attachment flow (file dialog → copy to workspace → chat chip).
- [x] Param clarification UX (mini form).
- [x] Post-task summary (chat bubble + artifact buttons).

**Demo:** the full "scan hosts in this file" flow from chat, exactly the
example script in `00-OVERVIEW.md` §3.

### Phase 3 — Targets, more tools, chaining (weeks 9–11) ✅

- [x] Scope enforcement → **removed** (S9); targets are user-defined.
- [x] `port_scan`, `http_probe` (+Laravel/WP fingerprint), `tls_inspect`.
- [x] Full Results table (search/filter/sort/pagination).
- [x] Multi-tool chaining via `task:<id>`.
- [x] Full audit log + Settings → Privacy.

**Demo:** a multi-step request ("find live hosts, then check their HTTP")
runs as 2 chained tasks.

### Phase 4 — The rest + hardening (weeks 12–14) ✅

- [x] `dns_enum`, `service_banner`, `dns_axfr`, `web_crawl`.
- [x] Light theme + contrast audit.
- [x] Onboarding → **removed** (S10); `EULA-NOTICE.md` for distribution.
- [x] Signing/notarization scaffolding — real installers scripted
      (2026-10-04): NSIS (Windows) + signtool, DMG + notarytool/stapler
      (macOS), .deb + tarball (Linux); all secrets-gated, unsigned builds
      emit a hard warning. Real certificates still pending.
- [x] Perf pass: high volume (4,096 IPs), memory.
- [x] Security test checklist (`07-SECURITY.md` §10).
- [x] Automated E2E suite.

**Demo:** an installer per OS, the full MVP checklist (`00-OVERVIEW.md` §8).

### Phase 5 — Purple layer (weeks 15–17) ✅

- [x] MITRE ATT&CK mapping on every tool.
- [x] Per-task detection rating (detected/not_detected/unknown + rule + note).
- [x] Conversation HTML report with a detection coverage matrix.
- [x] Conversation-level and task-level report export.

### Phase 6 — Shell & multi-agent runtime (weeks 18–22) ✅

Per `11-SHELL-AND-MULTIAGENT.md`:

> **Ordering constraint (T8):** `web_fuzz` must ship **before or with
> M-1b**. The native-first table (`11` §2b) maps `ffuf`/`gobuster`/`dirb`/
> `feroxbuster`/`wfuzz` to `web_fuzz`; without the native tool the gateway
> rejects shell and points the model at a tool it then rejects as unknown —
> a loop between `shell_run` and the gateway. Q10 exists for this reason.

- [x] **`web_fuzz` native tool** — path fuzzing with soft-404 calibration
      (`03-TOOLS.md` §3.1d/S9). Prerequisite of M-1b.
- [x] **M-1:** `shell_run` tool + audit + risk classification + confirmation gate.
      Process-tree kill ships **here**, not in M-4 (see T9). Shipped:
      `shell_run` (`T1059.004`), `shellrisk` classifier, `Tool.Gate` evaluated in
      the gateway, `pending_confirmation` task state with approve/deny + 5-minute
      auto-deny, three audit events, and the confirmation UI. See `11` §5a for
      the decisions taken while building it.
- [x] **M-1b:** gateway native-first resolution (`11` §2b) + user override.
      Shipped: `internal/nativefirst` (the §2b table as ordered, testable data),
      `Tool.NativeFirst` evaluated in the gateway before the risk gate, reject +
      suggest on match, a user-only `shell.force_native_bypass` setting audited as
      `shell.native_override`, and the Settings toggle. Compound commands
      (pipelines etc.) deliberately fall through — see `11` §5b for the decisions
      and the mutation checks.
- [x] **M-2:** agent runtime — basic spawn (1 worker) + mailbox + collect.
      Shipped: `agents` + `agent_messages` tables (`0004`), store CRUD with
      mailbox/depth/result queries, `agent_spawn`/`agent_send`/`agent_collect` as
      dynamic manifests resolved through `gateway.AgentOp` (no task created — §3.5
      orkestrasi is not task management), workers running on their own conversation
      context in the background with tools bound to the **parent** conversation so
      findings land in the user's report, a persisted mailbox drained once per
      iteration, `collect` reporting running/terminal honestly, restart recovery
      that cancels *all* unfinished agents, and `agent.result` audited with report
      bodies stored as count + sha256 + preview. See `11` §5c for the decisions,
      the mutation checks, and the two bugs the ordering rules prevent.
- [x] **M-3:** parallel orchestrator (up to 10) + agent tree view + cancel tree.
      Shipped: caller identity in ctx (`internal/agent/caller.go`) so a
      worker's `agent_spawn` parents to that worker (per-worker turn
      context), `agent_ask` (synchronous, timeout, mailbox-based) +
      `broadcast`, `MaxConcurrentWorkers` 1 → 10 with an atomic
      check+insert (`spawnMu`), cancel-tree (subtree ctx inheritance) +
      `CancelAgent`/`StopTurn` + the Stop button, the agent tree UI over
      `store.ListAgentsByConversation` with per-node cancel, `agent:update`
      events, and per-worker parent-role-based lifecycle (see `11` §5d).
- [x] **M-4:** shell trace in reports. Shipped: per-task "Shell trace"
      section (command, exit, duration, risk pill + reason, gate decision,
      killed-by, cwd, embedded stdout/stderr tails with disclosed
      truncation) and an aggregate "Shell trace" table in the conversation
      report, both carrying the §1 non-determinism note. The env allowlist
      already landed with M-1 (§5 note); M-4 verified it needed nothing
      more. See `11` §5e.

### Phase 7 — Four-domain toolkit (post-MVP backlog)

Per `10-ALLINONE-TOOLKIT.md`:

- [x] **M-A:** cross-domain foundation. Shipped: manifest `RiskLevel`/
      `RequiresPrivilege`/`InputKind` on every tool; the unified gateway
      gate (`RiskLevel=high` → the same `pending_confirmation` mechanism as
      shell, audited as `tool.approval_required`/`tool.approved`/
      `tool.denied`); `ParamFile` samples resolved only from `att:<id>`
      (user-attached, workspace-confined, ≤256 MB); attachment `kind`
      column + sample import with raw-file hashing + the composer sample
      button; `ArtifactHex` hex/metadata viewer for binary artifacts;
      report coverage score + hardening checklist sections; and the M-A
      vertical `file_identify` + `strings_extract`. See `10` §3b.
- [x] **M-B:** reverse engineering. Shipped: `file_identify` +
      `strings_extract` (early, with M-A), `entropy_scan`, `pe_analyze`,
      `elf_analyze`, `crypto_identify`, `disasm_view`, `diff_binary` —
      all read-only, sample via `att:<id>` only. Engines: stdlib
      `debug/elf`/`debug/pe` + `golang.org/x/arch/x86` (PLAN/10 §5
      "mature Go engines"). See `10` §3c.
- [x] **M-C:** pentest & red team. Shipped: `web_fuzz` (early, Phase 6),
      `vuln_fingerprint`, `ssh_audit`, `smb_enum`, `ldap_enum`,
      `web_vuln_probe` (first RiskLevel=high tool in production — manifest
      gate live), `password_audit` (RiskLevel=high, fully offline). New
      deps: `go-smb2`, `go-ldap/v3`. See `10` §3d.
- [x] **M-D:** obfuscation & hardening. Shipped: `string_encode`,
      `obfuscate_go` (RiskLevel=high — orchestrates `garble` over the user's
      own module; the one sanctioned external-tool exception), `pe_entropy_pack`
      (RiskLevel=high — pack + manifest + compile-it-yourself stub, deliberately
      not a runtime packer), `hardening_linux`/`hardening_windows`/`hardening_web`
      (read-only checklists, honest `skip` rows off-platform), `config_audit`
      (config type detected from content, not filename; compact rule sets, not
      CIS), `compliance_report` (HTML + JSON cross-task status). See `10` §3e.
- [x] **M-E:** threat & malware analysis. Shipped: `ioc_extract`,
      `decode_encoder` (multi-layer), `log_analyze` (auth/web/syslog),
      `pcap_summary` (classic pcap + pcapng), `yara_lite` (subset matcher
      + embedded dated rules), `mitre_map` (ATT&CK coverage from manifests
      + detection ratings). All read-only. See `10` §3f.

### Post-MVP (backlog, non-committal)

Playbooks per domain (tool chains), re-run from drawer,
STIX-style import/export, graph between findings, multi-workspace, updater,
PDF/HTML report history, full IPv6.

Shipped from this backlog: re-run from drawer (P3), command palette +
provider:status heartbeat + iteration-cap "Continue" (2026-10-04), DB log
pruning + orphaned-workdir sweep + 24h housekeeping (2026-10-04), task
pause/resume (2026-10-04, supersedes M4 — see PLAN/04 §2/§7), the entire
remaining PLAN/10 catalogue (2026-10-04: `snmp_walk`, `macho_analyze`,
`sample_meta`, `unpack_hint`, `decompile_hint`, `dex_analyze`,
`dotnet_analyze`, `apk_extract`, `sigma_check`, `hash_lookup`,
`obfuscate_config`, `anti_debug_scaffold`, `binary_sign`) plus the
PLAN/09 client (developer API activation, credits display — gateway
build plan in the gateway repo, `../agent1337gateway/`), and
multi-workspace (2026-10-05, see below).

**Full IPv6 (2026-10-05).** The target pipeline is IPv6-capable end
to end. Discovery speaks ICMPv6 (dual-stack sockets in
`internal/tools/icmp.go`; capability is checked per family, so an
IPv6-capable host without ICMPv6 privileges degrades just the v6
targets to TCP ping). Hostlist entries are canonicalized
(`::1` ≡ `0:0:0:0:0:0:0:1` dedups; bracketed `[v6]`/`[v6]:port` forms
are accepted and normalized to the bare IP) and CIDR expansion stays
capped at /112. Chaining across the v4/v6 boundary works: URLs built
from bare v6 hosts get bracketed (`http://[::1]`), and
host-extraction from chained URLs drops brackets and port — the old
`host:port` form was silently rejected by the hostlist parser anyway,
so nothing that worked before stopped working. Port/service samples render
via `net.JoinHostPort`. `ioc_extract` now also extracts IPv6 literals
(full, `::`-compressed, and v4-mapped forms — the latter canonicalized
to dotted-quad, with a ParseIP filter so hex garbage like timestamps
never becomes an IOC). Loopback-v6 tests cover port_scan, http_probe,
service_banner, TCP-ping discovery, hostlist forms, chain forms, and
IOC extraction.

**Playbooks (2026-10-05).** Saved tool chains, re-runnable per
project without the model. Stored in the main settings DB
(`playbooks.list`); a playbook = ordered steps of {fixed registry tool,
params}. String params may hold `{{N}}` slots, substituted by the
runner with `task:<id>` of step N, so chaining rides the existing
gateway target expansion. Execution goes through `gateway.Execute`
step by step — validation, modes, deny lists, approval gates and
`tool.invoke` audit all apply; the runner waits for each task to reach
terminal state (an approval-pending step simply waits on the existing
approvals inbox; a paused task stops the run there). Definitions are
edited in Settings → Playbooks (per-step tool picker + JSON params);
runs start from the sidebar project row ("Run playbook" — creates a
chat bound to the project), progress flows via `playbook:step`
events, and definitions/runs are audited as
`playbook.change`/`playbook.run`. Agent-op and MCP tools are out of v1
scope. `ListTasksByConversation` gained an `id DESC` tiebreaker —
same-second tasks used to order unstably.

**Multi-workspace (2026-10-05).** One app, one DB — projects are data
roots, not app instances, so nothing restarts and no startup picker
exists. The registry lives in the main settings DB
(`workspaces.list`); a project = {id, name, path} whose folder gets the
standard layout (Results/Attachments/audit/logs). Conversations carry
`workspace_id` (migration 0007; empty = general "Tasks"). A
conversation bound to a project writes its task workdirs and imported
attachments under that project folder (`taskmgr.SetWorkspaceResolver`,
wired to `workspaceForConversation` in app.go; attachments resolve the
active conversation's project). The left sidebar now shows **Projects**
(add via folder picker, expandable with per-project New chat, remove
detaches WITHOUT deleting the folder) above **Tasks** (general +
conversations whose project was detached). Deliberately NOT isolated
per project: the DB rows and the central audit trail — evidence files
and reports are separated, the audit log stays in one place and is
append-only. Nested projects (inside the main workspace or inside
another project) are rejected; add/remove are audited as
`workspace.add`/`workspace.remove`. Each project row also has an
**Export report** action: `ProjectExportReport` aggregates every task
of every chat in the project into one self-contained HTML
deliverable — project-level ATT&CK coverage matrix, hardening
checklist, and shell trace, then task sections grouped per chat —
saved to `<project>/Reports/<name>-<timestamp>.html` (evidence lives
with the project) and opened in the browser. The renderer is
`report.RenderProject` (`internal/report/report.go`), reusing the
per-task machinery of the conversation report.

## 2. Completion criteria per phase

| Phase | Definition of "done" |
|---|---|
| 0 | `wails dev` runs on 3 OS; DB + theme work |
| 1 | A `discover_hosts` task from the dev UI: live progress, cancel, artifact, recovery |
| 2 | The overview example script runs fully via chat, no dev touch |
| 3 | Multi-tool + user-defined targets verified (including shape validation tests) |
| 4 | The full MVP checklist + signed installers on 3 OS |
| 5 | Detection matrix appears in an exported report |
| 6 | A shell command runs with audit + gate; two sub-agents run in parallel |
| 7 | One tool per domain runs end-to-end with a report section |

## 3. Team structure (assumed solo dev + review)

| Role | Responsibility |
|---|---|
| Lead dev | All implementation |
| External reviewer (part-time) | Security (injection, gating) & UX review |

With a larger team, a clean frontend/backend split is healthy from Phase 2+.

## 4. Key risks & mitigations

| Risk | Impact | Mitigation |
|---|---|---|
| Event volume freezes the WebView | High | Batching + virtualization since Phase 1; test 4k IPs |
| Function calling unstable on some providers | Medium | JSON fallback from the start; provider test matrix |
| Wails v2 limitations (e.g. drag-drop) | Medium | Detect early in Phase 0; fall back to a file dialog |
| Toolset reverse engineering | Medium | No secrets in the binary; see `07` §6 |
| Scope bug → scan outside authorisation | ~~Critical~~ | Scope removed (S9); replaced by audit + user policy |
| Runaway multi-agent (cost/latency) | High | Hard cap 10 active, depth 3, token budget, cancel tree |
| Shell misuse / damage | High | Audit + risk gate + EULA; documented as UX, not a sandbox |
| LLM token cost balloons | Medium | Summary-only; history budget; no raw log |
| SQLite on many user filesystems | Low | modernc pure Go; WAL mode |
| Burnout from scope creep | High | Non-goals held firmly; one domain per milestone |

## 5. Testing strategy

### 5.1 Pyramid

```
E2E (Wails + local test server)          ← few, critical paths
  ▲
Integration (gateway+taskmgr+tool, in-memory SQLite)
  ▲
Unit (schema, hostlist/url parse, summarizer, event batching)
```

### 5.2 Coverage targets (unit + integration)

| Module | Target |
|---|---|
| `gateway` (schema/shape) | ≥ 90% — security |
| `tools/*` | ≥ 80% |
| `agent` (loop, budget, sub-agents) | ≥ 80% |
| `taskmgr` | ≥ 75% (race tests `-race`) |
| `store` | migration round-trip 100% |
| shell risk classifier | ≥ 90% — gating correctness |

### 5.3 Local test server (for E2E)

The repo includes a local test setup: a dummy HTTP server, a dummy SSH
banner, a local DNS server for AXFR. E2E runs the real tools against these
fixtures; tests always use loopback targets.

### 5.4 CI (GitHub Actions, 3-OS matrix)

- `go vet`, `staticcheck`, `gofmt` check.
- `go test -race ./...`.
- `npm run build` + `tsc --noEmit`.
- `govulncheck` + `npm audit` (non-fatal first, fatal after beta).
- Per-OS build artifacts on tags.

## 6. Definition of Done (per PR)

- [ ] Unit/integration tests per the module targets.
- [ ] No `-race` violations.
- [ ] `gofmt`/`staticcheck`/`tsc` clean.
- [ ] The relevant PLAN document updated if behaviour changes.
- [ ] For a tool change: manifest + test + the `03-TOOLS.md` §7 checklist.
- [ ] New tools wire into the native-first pattern table where applicable.

## 7. Decisions

| # | Decision | Reason |
|---|---|---|
| E1 | Vertical slice first (`discover_hosts`) | The biggest technical risk (event volume) is tested early |
| E2 | Dev "direct mode" uses the production path | No second execution path that can drift |
| E3 | JSON function-calling fallback from Phase 2 | Broad provider matrix |
| E4 | Scope enforcement was Phase 3, later removed (S9) | Targets are user-defined |
| E5 | Signing/notarization in Phase 4 | Avoids burning certificates during fast iteration |
| E6 | Shell + multi-agent as Phase 6, gateway-gated | Highest-risk feature; needs its own security design |
| T8 | `web_fuzz` lands before M-1b, not after M-4 | The native-first gate points at it; shipping it later deadlocks the model against the gateway (`11` Q10) |
| T9 | Process-tree timeout ships in M-1, not M-4 | M-3 runs 10 workers; leaking a process tree per worker is how the app takes down the user's machine. ~15 lines, and it belongs with the first `exec`, not with the hardening pass |

---

## 8. Hardening pass (P0 — determinism, fuzzing, coverage, CI)

A milestone with **no new features**. Scope was the four P0 items: make the
suite deterministic, fuzz the untrusted-input parsers, measure coverage
against this document's own §5.2 targets, and finish CI.

### 8.1 Flaky tests

Two live flakes were found and fixed; both were timing assumptions, not
test-logic errors.

- **`internal/agent/m3_test.go`** — worker rows were read once after a
  fixed delay and then indexed `[0]`. Replaced with `waitWorkersByTag`, a
  deadline poll (30s, 10ms interval) that fails with a useful message
  instead of indexing out of range.
- **`internal/agent/worker_test.go`** — `newM2Runtime` cancelled agents in
  `t.Cleanup` but never waited for them to reach a terminal state, leaking
  goroutines into the next test. `quiesceRuntime` now cancels and then polls
  `ListUnfinishedAgents` until empty (10s cap), registered last so it runs
  first under LIFO cleanup.

Everything that waits on concurrent work now polls a deadline. No test
asserts on a fixed sleep.

### 8.2 Fuzzing

Five Go native fuzz targets over the parsers that consume untrusted input:
`FuzzPCAPSummary`, `FuzzYaraRules`, `FuzzDecodeLayer`,
`FuzzWebVulnInjectParam` (tools) and `FuzzParseHostlist` (gateway). The pcap
and pcapng paths were refactored into `parsePcap`/`parsePcapng` with
`io.Reader` inputs so they are reachable from a fuzz harness. CI runs each
for 20s; locally all five pass at 5s.

`FuzzWebVulnInjectParam` originally carried a `t.Skip` precondition instead
of asserting anything. It now asserts the real contract on both branches:
an unparseable URL must come back unchanged, and a parseable one must
produce a parseable result.

### 8.3 Bugs found while closing coverage

The coverage work was not purely additive — it surfaced five real defects.

| # | Where | Defect |
|---|---|---|
| 1 | `store/taskSelect` | `gate_decided_at` was never selected, so `Task.GateDecidedAt` was write-only — the gate decision timestamp never round-tripped. |
| 2 | `tools/web_vuln_probe.go` | Checks ran in Go map-iteration order against a shared 8-request/target cap, but one full pass over all five checks needs 13. A user asking for all five checks got a **random subset** — the same scan could report an SQLi candidate or not. |
| 3 | `tools/file_identify.go` | The PostScript magic guarded `len(head) >= 2` but read `head[2]` and `head[3]`, so a 2-byte input starting `%P` panicked with index-out-of-range. |
| 4 | `tools/file_identify.go` | The XZ magic compared `head[0:4]` (4 bytes) against a 5-byte literal and RAR compared `head[0:8]` (8 bytes) against a 6-byte literal. Neither could ever match — **XZ and RAR files were never identified**. |
| 5 | — | `ApprovalTimeout` was a `const`, making the 5-minute approval deadline impossible to shorten in tests; it is now a `var`, matching `askTimeout` in the agent runtime. |

Fix 2 is the one with security weight: a detection tool that silently skips
checks depending on map order cannot be trusted to report the same result
twice. Checks now run in a fixed `webVulnCheckOrder`, and the cap is set to
the cost of one full pass (13) rather than an arbitrary number, with
`TestWebVulnProbeCapCoversFullPass` pinning that relationship so the cap
cannot drift below what the checks need.

### 8.4 Coverage vs. §5.2 targets

| Module | Before | After | Target | Met |
|---|---|---|---|---|
| `gateway` | 60.3% | **98.8%** | ≥ 90% | Yes |
| `tools` | 74.2% | **80.5%** | ≥ 80% | Yes |
| `agent` | 82.3% | **82.1%** | ≥ 80% | Yes |
| `taskmgr` | 65.4% | **84.5%** | ≥ 75% | Yes |
| `store` (package) | 35.9% | **85.9%** | — | — |
| `store` (migration round-trip) | — | **11 of 13** | 100% | Yes (§8.9) |
| `shellrisk` | 90.9% | **90.9%** | ≥ 90% | Yes |

No coverage gap remains against §5.2. The two that used to be listed here
were closed in §8.8 (gateway) and §8.9 (store migration faults); what they
had in common was that both needed a seam the code did not have, not more
tests.

### 8.5 CI

- `staticcheck` added to the `backend` job, pinned to
  `honnef.co/go/tools/cmd/staticcheck@v0.8.1`. It is a hard gate — the
  findings it produced on the way in (dead `rows` bindings, an always-nil
  `waitUntilStable`) are fixed.
- New `fuzz` job runs all five fuzz targets at `-fuzztime=20s`; the release
  job now `needs: [backend, frontend, fuzz]`.

### 8.6 Map-iteration order audit

Go randomises map iteration order on every `range`. That is invisible until a
loop over a map does one of three things: consumes a shared budget, truncates
its own result, or emits something the user reads. `staticcheck` does not flag
it and no coverage number would have caught it — `web_vuln_probe` (§8.3) is
the same bug and survived a full test suite.

Every `range` loop in non-test Go source was enumerated (**329 loops across 62
files**) and each one whose ranged expression is a map was classified:

| Outcome | Count | Verdict |
|---|---|---|
| Ranged expression is a slice/array/channel/string, not a map | ~300 | Not affected |
| Map loop, result only ever written into another map or a SQL upsert | 6 | Order-independent |
| Map loop, output sorted afterwards (`sort.Strings`, sorted `keys` slice) | 5 | Already deterministic |
| Map lookup returning early, with at most one match by construction | 2 | At most one iteration can hit |
| **Map loop with order observable or a shared budget** | **13** | **Fixed** |

Thirteen loops, fixed in nine places (log_analyze's four finding-building
loops share one fix — `sortFindings`), all in shipped and registered tools:

| Site | Defect | Severity |
|---|---|---|
| `yara_lite.go` — scan loop over `rule.Strings` | Shared 32-hit quota spent in random order: the first pattern scanned exhausted the budget and later patterns were absent from the evidence entirely | High |
| `yara_lite.go` — `yaraConditionMet` | `any`/`all`/`N of them` counted total **occurrences**, not distinct string ids. One string matching 40 times satisfied `2 of them` while the second never matched (false positive), and `all of them` was near-unsatisfiable because a single string already exceeded `len(strs)` | High |
| `pcap_summary.go` — `topN` | Sorted on value alone, then truncated to n. Tied entries were ordered randomly, so the headline "top talkers" table picked a different set on every run | Medium |
| `log_analyze.go` — `sortFindings` | `sort.SliceStable` on kind weight only. The input order came from map iteration, so "stable" merely preserved the random order — brute-force findings from different IPs appeared in random order | Medium |
| `log_analyze.go` — `timelineSpikes` | Unstable `sort.Slice` on count only, then truncated to 5: among tied spike minutes, a different five were selected every run | Medium |
| `pe_analyze.go` — `decodeFlags` | Flag names appended in map order; PE characteristic lists churned between identical scans | Low |
| `password_audit.go` — algo loop | A password stored as both md5 and sha256 produced two hits whose order flipped per run | Low |
| `hardening_linux.go`, `hardening_windows_shared.go` | `for k := range counts` emitted counter rows in random order | Low |
| `gateway/schema.go` — unknown-param rejection | With more than one unrecognised parameter, the error named a different one each run | Low |

Every fix is a total ordering (sort the keys, or add a tie-break so the sort
is not partial) rather than a call to `sort.Slice` in the wrong place — a
partial comparator plus a truncation is the same defect one layer down.

Ten regression tests pin these (`internal/tools/determinism_test.go`,
`internal/gateway/determinism_test.go`). Each was verified to **fail against the
pre-fix code** before being accepted: the production changes were reverted
while keeping the test file compiling, and the failures were observed
concretely — `topN` returning `g,a,b` on one run and `a,b,c` on the next;
`timelineSpikes` selecting `20,21,22,24,26` then `21,22,23,25,26`;
`yaraConditionMet("2 of them", 5 hits of a single string)` returning `true`;
the gateway error naming `"zulu"` instead of `"alpha"`.

### 8.7 Sweep of never-executed tools

The §8.6 audit asked "which loops can see order?". This one asked the blunter
question: **which shipped code has never run at all?** Per-file coverage named
three files that are registered, user-reachable, and effectively untested:

| File | Before | After | Still uncovered |
|---|---|---|---|
| `smb_enum.go` | 0.6% | **56.6%** | 76 stmts (`smbListShares` — needs a full SMB2 session) |
| `icmp.go` | 0.0% | **9.4%** | 48 stmts (needs CAP_NET_RAW) |
| `ldap_enum.go` | 0.9% | 0.9% | 111 stmts (needs a BER-encoding LDAP server) |
| `tools` package total | 80.7% | **82.4%** | — |

Both defects were real, and neither was reachable by inspection alone.

**`smb_enum.go` — all three NEGOTIATE fields parsed from the wrong offsets.**
The SMB2 header is 64 bytes behind a 4-byte NetBIOS header, so the NEGOTIATE
Response body starts at `buf[68]` and `DialectRevision` is at `buf[72:74]`,
`SecurityMode` at `buf[70:72]`, `Capabilities` at `buf[92:96]`. The code read
`buf[70:72]` as the dialect, `buf[72:74]` as the security mode, and `buf[76:80]`
as capabilities — that last one being the **first four bytes of the server
GUID**. So `smb_enum` reported the security mode as a dialect name, derived
signing from the dialect revision, and derived encryption capability from
random-looking GUID bytes, for every host, on every scan. Nothing errored: a
dialect renders as plausible hex and a capability as a plausible bool.

Caught by a fake SMB2 server that sends fields deliberately set to different
values (`TestSmbNegotiateProbeParsesResponseFields`). Against the old code the
reported dialect came back as `0x0000`, `0x0002`, `0x0003` — exactly the
security modes the fixture sent.

**`icmp.go` — a branch that could never execute.** The Destination Unreachable
handling read `errors.Is(err, os.ErrDeadlineExceeded)` *after* an
`if err != nil { continue }` had already filtered every error out, so `err` was
provably `nil` and the condition was always false. Replaced with the check the
comment described (`m.Type == ipv4.ICMPTypeDestinationUnreachable`), so an
unreachable host is now reported on the first reply instead of after burning
the full timeout. The reply path now also verifies `ID`/`Seq` against the probe
that was sent — without it, any echo reply arriving on the socket counts as
proof of life.

`icmp.go` is only 9.4% covered and that is the honest ceiling: `pingICMP` opens
an ICMP socket inline with no seam, so testing it means implementing an ICMP
server. The test that ships pins the contract (`icmpCapable` returns without
panicking or hanging, `openICMP` never returns `(nil, nil)`, no fd leak over 20
calls) rather than pretending to cover the reply loop. `ldap_enum` is
untouched for the same reason: go-ldap is client-only, so coverage requires a
BER server fixture.

### 8.8 Closing the last coverage target: gateway 87.9% → 98.8%

§5.2 sets `gateway` at ≥ 90% ("security") and §8.4 was the only row still
marked No. Per-file coverage showed 60 uncovered statements spread over four
files; classifying them honestly said most were *reachable* and simply never
written, so this was a test-writing job rather than a seam-building job.

**Two fixtures made it possible without mocking anything.** `newBareGateway`
builds a gateway on a live DB whose `taskmgr.Manager` is never `Start`ed, so
nothing can touch the DB concurrently and it is safe to close the DB
mid-test; `newDeadDBGateway` then closes it. Every "DB failed" path in the
package is exercised through a genuine I/O failure at the real layer rather
than a stub — `Submit`, `SubmitPending`, `AllSettings`, `GetTask`,
`ListTasksByConversation`, and the audit recorder all behave as they would
if the disk went away. That is what surfaced the assertion that a dead DB
must produce `Status: "error"` on both the normal and the gated submit path:
returning `pending_confirmation` would have asked the user to approve a
task that was never created.

**The rest was pure-shape coverage**, all of it previously unexecuted: the
hostlist and CIDR caps plus hostname label edges, `ValidateParams` defaults
and min-bounds, bool params arriving as `"false"`/`"0"`/`"no"`, non-string
values for hostlist/url/file/string params, an unknown `ParamType`,
attachment teeth (unreadable, empty, outside the workspace, over the 256 MB
limit — tested with a sparse `Truncate`, so no real 256 MB is ever
written), and `task:` chaining for a running task, for a task with no usable
results, and for a results row whose target cannot become a URL.

**Two real defects, both found by the tests rather than by reading:**

| # | Site | Defect |
|---|---|---|
| 1 | `gateway/hostlist.go` | The IPv6 width guard `if total > 65536` is **unreachable**. The guard above it already rejects `ones < 112`, so `128-ones ≤ 16` and `total ≤ 65536` always — the second check can never be true. Worse, it was the check that *looked* authoritative. Removed; the comment now names the bound that actually applies. |
| 2 | `gateway/hostlist.go` | The IPv4 rejection message said `max /16` while the guard (`bits-ones >= 16`) rejects `/16` itself. A user scanning a perfectly ordinary `/16` (256 addresses) was told they had exceeded a limit that does not exist. Now says `minimal /17`. |

Defect 2 was found because a test asserting the message failed, and the
failure text said more than the assertion had asked for.

**Not covered, and why.** Six statements remain: `GetCounters` and
`ListArtifacts` failing inside `TaskSummary` after `GetTask` succeeded,
`QueryContext` failing inside `taskUsableHosts` after `GetTask` succeeded,
a `rows.Scan` failure, and two `filepath.Abs` failures. The first three all
need the *first* query in a sequence to succeed while a *later* one on the
same handle fails — that requires a seam on `*sql.DB` which the package does
not have. They are left uncovered rather than mocked.

One test written here claimed more than it delivered: it closed the DB and
asserted the chaining query reported its own failure, but `GetTask` runs
first on the same context and fails first, so it never reached that query.
It was replaced with a test that reaches a genuinely reachable uncovered
branch, and the unreachable one is documented in the file rather than
asserted.

### 8.9 Fault injection for the store migration path

§8.4 used to carry the last honest gap: the migration round-trip was
exercised on its success path only, and the fault-injection error returns
around it were called unreachable because the embedded migrations FS has no
seam. That was half right — a seam was needed for five of the thirteen, and
the other eight were reachable all along.

**The seam.** `migrationsFS` was an `embed.FS`, a concrete type that is
healthy in any program that has finished compiling. It is now an interface
with the two methods `pendingMigrations` actually calls, initialised to the
embedded FS; tests swap in `fstest.MapFS` or a hand-written failing source
and restore it on cleanup. No store test calls `t.Parallel`, so swapping a
package variable is safe under `-race`. Production behaviour is unchanged —
`TestPendingMigrationsOrderingAndNames` and `TestMigrationFreshOpenAppliesEverything`
still read the real embedded files and pass.

**The eight that needed no seam**, each reached through a real failure rather
than a stub: a DB path containing `?` or `#` (and the assertion that no file
is created — a rejected path must not leave a half-built database behind), a
parent path that is a regular file so `MkdirAll` fails, a closed handle for
`userVersion`/`migrate`/`apply`, a syntactically broken migration script, and
a `VACUUM INTO` target whose parent directory does not exist.

**Two claims were checked rather than assumed.** `sql.Open("sqlite", ...)` was
probed with paths containing `%`, `{`, a newline, a backslash, `:`, `;`, and a
300-character name — every one returned `err=nil`, because the driver defers
all work to the first connection. That statement needs an unregistered driver
name, which is a compile-time constant here, so it stays uncovered.
`tx.Exec("PRAGMA user_version = N")` cannot fail either: `N` is formatted from
an `int`, so the statement is always valid PRAGMA syntax. Both are recorded in
the test file rather than asserted.

**One finding from a mutation check.** Removing `defer tx.Rollback()` from
`apply` does not merely leave a version behind — it *hangs the test suite*.
`Open` pins the pool to `MaxOpenConns(1)`, so a transaction still open after a
failed `Exec` starves every later query on that handle. The rollback is
load-bearing for liveness, not just for correctness, and the test now says so.

Two production guards were also mutated to confirm the new tests are not
vacuous: deleting the `?`/`#` check fails `TestOpenRejectsPathWithQueryOrFragment`,
and ignoring the `VACUUM INTO` error fails `TestBackupReportsVacuumIntoFailure`.

Result: `store` 83.1% → **85.9%**, and `db.go` goes from 13 uncovered
statements to 2, both documented as unreachable.
