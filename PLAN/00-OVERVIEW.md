# 00 — Product Overview

> Draft v1.1 · 2026-10-01 · Updated 2026-10-04

## 1. Product summary

Agent1337 is a cross-platform desktop application (Windows/macOS/Linux) for
**security testing across four domains** (pentest & red team, reverse
engineering, obfuscation & hardening, threat analysis). It replaces the
menu-driven CLI workflow with a **chat interface**: the user states a goal
in natural language, the AI picks the right tool, collects missing
parameters, runs it, and summarises the results.

Two layers, one application:

- **Generic agent foundation** — owns a tool registry, can run **any shell
  command** (audited, risk-gated) and delegate to sub-agents. This is what
  makes it useful as an agent at all.
- **Security tooling** — deterministic, compiled-in Go packages for network
  scanning, reverse engineering, obfuscation/hardening and analysis. This
  is the differentiator no generic shell agent has.

```
Ordinary CLI scanner:   pick menu → fill params → scan → read output file

Agent1337:              state your goal → AI clarifies →
                        tool + shell run with live log in the UI →
                        summary + artifacts + report
```

## 2. Problems solved

| Friction in a CLI scanner | Agent1337 solution |
|---|---|
| User must memorise menus and tool order | State the goal in natural language |
| Wrong parameter format (file/threads/timeout) derails the run | AI validates via schema and asks when incomplete |
| Output is a text file; progress only in a terminal | Task card + result table + structured live log in the UI |
| Chaining scans means copy-pasting output by hand | Agent feeds one tool's results into the next via `task:<id>` |
| Results scatter across files with no metadata | Every task stores parameters, progress, results and artifacts |
| Random external tool versions on the user's machine | Bundled native tools with controlled versions; external tools only through audited shell |
| Generic agents can't produce security deliverables | Purple layer: ATT&CK mapping, detection rating, HTML report |

## 3. Target interaction example (behaviour spec)

```
User:      i want to scan hosts in this subnet, then check open ports
AI:        (if the target file doesn't exist yet) which file / subnet do you mean?
User:      [attaches targets.txt] 10.10.0.0/24
AI:        [calls read_input → discover_hosts]
           → UI shows a "Host Discovery" task card with live progress
AI:        38 live hosts found. Now checking their ports.
           [calls port_scan with targets from discover_hosts via task:<id>]
           → second task card "Port Scan"
AI:        Done. 87 open ports across 38 hosts. Results:
           Results/2026-10-01/<task_id>/open-ports.txt
```

Required behaviour:

1. The AI **never invents results** — every number comes from a task summary.
2. Progress and logs **never wait for the LLM** — events flow directly from
   the task manager to the UI.
3. Result files are written by the task manager even if the
   conversation/LLM API drops.
4. Targets that failed are reported separately from "no findings".
5. The agent prefers a **native tool over shell** when one matches
   (`11-SHELL-AND-MULTIAGENT.md` §2b).

## 4. Product pillars

1. **Chat as the control surface.** Every capability is reachable through
   conversation; there is no parallel scanner form that becomes a "second way".
2. **Fixed native toolset + audited shell.** The native tool list is set by
   the developer and bundled (no dynamic plugins); on top of that the agent
   may run any shell command — audited and risk-gated. Closed source.
3. **Transparent tasks.** Every execution is visible: parameters, progress,
   log, per-target results, and the artifacts produced.
4. **Local by default.** Tools and results run and live on the user's
   device. Only chat text and structured summaries go to the LLM provider.
5. **Targets are user-defined.** The app can scan any target the user
   provides (internal or external) — IP/CIDR/domain/URL via chat or
   attachment (`07-SECURITY.md` S9). Scope allowlists were removed.
6. **Purple by default.** Every action maps to a MITRE ATT&CK technique and
   can be rated detected/not-detected — the differentiator vs. a plain
   shell agent (`07-SECURITY.md` S12).

## 5. Non-goals (explicit)

- ❌ Spam/flooding, DoS/DDoS, credential stuffing, self-propagating
  malware, unauthorised C2 — **permanent** (`10-ALLINONE-TOOLKIT.md` §0).
- ⚠️ ~~No free shell for the agent~~ → **revisited** (`11` Q1/Q2): the agent
  **may run any shell command**, fully audited with a risk gate for
  dangerous commands. This non-goal is cancelled by product decision; the
  consequences are documented in `11-SHELL-AND-MULTIAGENT.md` (no sandbox
  claim).
- ❌ Plugin marketplace, custom skills, or user-defined tool registration
  into the native registry.
- ❌ Structured adapters/parsers for external tools (they run only as plain
  shell commands, `11` Q9).
- ❌ Cloud execution / remote worker (MVP; a headless worker may come later).
- ❌ Mobile app / cross-device sync.

## 6. Stack summary

| Layer | Choice | Reason |
|---|---|---|
| Desktop shell | **Wails v2** | Web UI + Go backend in one process, light, 3 OS |
| Frontend | **React + TypeScript + Vite** | Strong component ecosystem, strict typing for event payloads |
| Tool backend | **Go 1.26+** | Mature concurrency, static binary |
| Local database | **SQLite** via `modernc.org/sqlite` (pure Go) | Cross-platform build without extra CGO |
| LLM | **OpenAI-compatible API** (base URL + key + model configured) | Provider-agnostic |
| Backend logging | **`log/slog`** (stdlib) | No extra dependency |
| Secrets | ~~OS keychain~~ → local settings + env (S11); production: developer API + credits | Keychain friction outweighed its benefit for this product |

## 7. Engineering principles

1. **"LLM proposes, Go disposes."** Every tool call is re-validated in code:
   schema, target shape, numeric limits. The prompt is not a security layer.
   (With shell enabled, the guarantee is **auditability**, not determinism.)
2. **The UI never waits for the LLM for progress.** Task events flow
   straight from the worker to the frontend.
3. **Large logs never pass through the LLM.** The model receives only a
   structured summary (counters + finding samples + artifact references).
4. **Every native tool has an explicit input/output schema** — the single
   source for runtime validation, UI form rendering, and the LLM manifest.
5. **High-risk actions always leave an audit trail.** Every tool invocation
   and every shell command is written to an append-only audit log.
6. **LLM failure does not cancel work.** A task already running finishes and
   is stored even if the conversation fails.

## 8. MVP definition

MVP is complete when all of this holds:

- [x] Installer runs on Windows, macOS, Linux — packaging scripted
      (`build/release.sh` / `release.ps1`): NSIS installer (Windows),
      notarized DMG (macOS), .deb + tarball (Linux). Code signing and
      notarization are wired and secrets-gated; actual certificates are
      still pending (see `07-SECURITY.md` §6.2).
- [x] Chat: send a request → clarify parameters → streaming answers.
- [x] 8 native tools functional (see `03-TOOLS.md`).
- [x] Task card + detail (Overview/Results/Logs/Files/Detection) with live updates.
- [x] Chaining ≥2 tools from one user request (`task:<id>`).
- [x] Attachment file targets (`att:<id>`).
- [x] API key storage (local settings + env).
- [x] Audit log of all tool invocations.
- [x] Cancel task works (`canceling` → `canceled`).
- [x] Crash recovery: interrupted tasks marked `failed (interrupted)`, artifacts kept.
- [x] Automated E2E against a local test server.
- [x] MITRE ATT&CK mapping + detection rating + HTML report (purple layer).
- [x] Shell execution + risk gate (`11`, M-1).
- [x] Multi-agent runtime (`11`, M-2/M-3).

## 9. Glossary

| Term | Meaning |
|---|---|
| **Tool** | One unit of capability (e.g. `port_scan`) with a fixed schema |
| **Native tool** | A tool implemented as Go code, compiled into the binary |
| **Utility tool** | Fast/synchronous native tool (read file, list files) |
| **Scanner tool** | Long-running/async native tool executed as a task |
| **Shell tool** | `shell_run` — runs any OS command, audited and risk-gated |
| **Task** | One execution of a scanner tool with its own lifecycle, progress, log and results |
| **Artifact** | A task output file (`open-ports.txt`, `open-ports.jsonl`, `task.log`) |
| **Attachment** | A file the user attaches to the conversation (e.g. a target list, a sample) |
| **Target** | Any IP/CIDR/domain/URL the user supplies; no allowlist (`07-SECURITY.md` S9) |
| **Gateway** | Component that validates tool calls: schema, target shape, numeric limits, audit, native-first resolution |
| **Provider** | The OpenAI-compatible LLM endpoint in use |
| **Orchestrator** | The main agent that decomposes work and coordinates sub-agents |
| **Worker / sub-agent** | An autonomous agent with its own context, spawned by the orchestrator |
| **Task ledger** | A summary of all tasks in one conversation, injected into the LLM context |
