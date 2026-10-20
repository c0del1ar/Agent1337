# Agent1337

A chat-driven internal-network red-teaming desktop app: an LLM agent picks
tools and collects parameters, while execution is done by deterministic Go
tools bundled with the app. **"LLM proposes, Go disposes"** — every tool call
passes a single Go choke point that validates parameters, enforces policy
(autonomy modes, per-tool deny lists, approval gates), and audits everything.

Feature surface:

- **Agent runtime** — streaming chat, parallel tool calls, task chaining
  (`task:<id>`), iteration cap with Continue, message queueing, multi-agent
  workers with per-agent cancel, context compaction. A persistent
  per-conversation task list (`todo_read`/`todo_write`) keeps multi-step
  plans visible across turns and compaction, and `ask_user` pauses the
  turn for a structured clarification instead of guessing. Drop an
  `AGENTS.md` (or `CLAUDE.md`) and a `.skills/` folder in the workspace or
  project folder to give the agent team conventions and loadable
  playbooks; only the skill index is in context until one is loaded.
- **Toolkit** — 114+ deterministic tools across discovery, OSINT
  (WHOIS, DNS, certificate transparency, email security, document
  metadata, account/email/phone profiling, social-link discovery,
  Telegram/Bluesky/Discord/Gravatar lookups, wayback URLs, subdomain
  takeover, IP geolocation, infrastructure intel (Shodan InternetDB,
  GreyNoise, urlscan, RIPEstat, PeeringDB), vuln & threat intel
  (CVE/EPSS/KEV lookup, OSV package vulnerabilities, file-hash
  identification, Tor/Spamhaus/IPsum/Feodo blocklists, Robtex AS/BGP +
  passive DNS, public-exploit intel (poc-in-github, Exploit-DB,
  Sploitus, nuclei templates), identity-depth profiling (Keybase
  proofs, PGP keyservers, GitLab/Docker Hub/dev.to/Hacker
  News/Mastodon profiles))), service, web, shell,
  binary/RE, hardening, and threat-analysis domains, with MITRE ATT&CK
  mapping and full IPv6 support. Offensive depth: native exploitation
  tools (sql_inject, command_inject, lfi_read, ssti_eval, ssrf_fetch,
  rce_exec, cve_poc, xxe_verify, nosql_inject, ldap_inject, jwt_audit)
  that confirm and demonstrate vulnerabilities
  against user-designated targets with bounded extraction — fixed
  payload corpora, hard request caps, and per-call approval gates; they
  never relay arbitrary queries, commands, files, or URLs. rce_exec
  escalates a confirmed template injection to proven command execution
  (fixed per-engine gadgets, fixed recon commands); cve_poc verifies
  named CVEs from an embedded PoC corpus, with a transient OOB callback
  listener for blind JNDI-class checks (Log4Shell) shared with
  xxe_verify's blind-OOB mode; xxe_verify proves in-band file reads /
  parser errors / blind OOB fetches; nosql_inject confirms MongoDB
  operator injection ($ne/$eq differential + error signatures across
  three encodings); ldap_inject confirms filter injection
  (wildcard/bypass/error); jwt_audit audits the user's own token for
  alg-none acceptance, a fixed 30-entry weak-secret dictionary, and kid
  path injection — raw tokens are never stored in findings. Defensive
  depth: cookie/session
  attribute audit, TLS/JA3S fingerprinting, canary-based web vuln
  probing, `credential_exposed` (detects leaked credentials in a
  response body or attached file — 70+ provider formats, JWT,
  HTTP Bearer/Basic, database/HTTP connection strings, and key=value
  secrets; reported in plaintext for rotation or masked with
  `redact=true`, never used or validated), and `detection_payloads`
  (validates the embedded
  sigma/yara rule sets against inert fixtures and exports the corpus
  for testing your own SIEM/EDR stack).
- **Autonomy modes** — plan / cautious / standard / full per conversation,
  plus a global per-tool deny list that even Full Access cannot bypass.
- **MCP** — bring your own MCP servers over stdio or remote
  streamable-HTTP: their tools join the manifest (validated, gated,
  audited), resources attach through the normal attachment pipeline, and
  prompts render into the composer.
- **Playbooks** — saved tool chains re-runnable per project, executed
  through the same gateway as model calls.
- **Projects (multi-workspace)** — group chats per client/engagement; task
  results and attachments land in the project's folder, with per-project
  HTML engagement reports, a report history per project, and a compare
  view (techniques gained/lost, detection transitions, finding deltas).
- **Purple reporting** — per-task / per-chat / per-project HTML reports
  with ATT&CK coverage matrix, hardening checklists, and shell traces.

**Status:** every phase of the original build plan is implemented. The
living design — architecture, tool-authoring guide, security invariants —
lives in [DESIGN/](DESIGN/README.md); the remaining backlog is in
[DESIGN/NEXT-MILESTONE.md](DESIGN/NEXT-MILESTONE.md).

## Prerequisites

- Go 1.26+
- Node 22+ (frontend build/test)
- [Wails v2 CLI](https://wails.io/docs/gettingstarted/installation):
  `go install github.com/wailsapp/wails/v2/cmd/wails@latest`
- Linux: `libgtk-3-dev` + `libwebkit2gtk-4.1-dev` (the `webkit2_41` build
  tag is already set in `wails.json`)

## Development

```bash
wails dev            # hot reload; the UI is also reachable on the dev server URL
go test -race ./...  # backend unit tests (use -count=1 to skip caching)
cd frontend && npx vitest run   # frontend tests
```

Environment:

| Variable | Meaning |
|---|---|
| `AGENT1337_WORKSPACE` | Data root (DB, results, attachments, audit). Default `~/Agent1337`. |
| `AGENT1337_DEBUG=1` | Verbose debug logging to stderr + `logs/app.log`. |
| `AGENT1337_API_KEY` | Provider API key, overriding the one stored in Settings (never persisted). |
| `AGENT1337_MCP_SMOKE=1` | Opt-in: run the MCP smoke test against the real `@modelcontextprotocol/server-everything` (downloads an npm package). |

## First run

1. `wails dev` (or launch a built binary). The data root
   `~/Agent1337` is created automatically with the standard layout
   (`Results/`, `Attachments/`, `audit/`, `logs/`).
2. Open **Settings → Developer API** and paste your provider API key, then
   **Test connection**. The key is stored locally and used as a Bearer
   token; it is never logged or audited.
3. Chat. The agent proposes tool calls; anything risky parks as
   **pending approval** in the sidebar inbox. Modes are switchable from the
   composer pill.
4. Optional: **Settings → MCP servers** to register MCP servers,
   **Settings → Playbooks** to define reusable tool chains, and the
   **Projects** section in the sidebar to group chats per client (each
   project keeps its results in its own folder and can export an HTML
   report).

## Build

**Development / plain build:**

```bash
wails build
```

**Release build** — obfuscated with [garble](https://github.com/burrowers/garble)
(`-literals -tiny`) using a random per-build seed that is **recorded** in
`build/bin/agent1337.seed`; same seed + same source = byte-identical binary
(reproducible). Install garble first: `go install mvdan.cc/garble@latest`.

```bash
# Linux/macOS
bash build/release.sh

# Windows
pwsh build/release.ps1

# Reproduce a specific release binary
GARBLE_SEED=<contents of the .seed file> bash build/release.sh
```

The `-tiny` trade-off: panic stack traces lose line info — which is exactly
why the release seed is stored; rebuild with the same seed to debug a crash.

**CI** (`.github/workflows/ci.yml`): pushes and PRs run vet/gofmt/tests and
the frontend suite across 3 OSes; pushing a `v*` tag adds a garble release
build per OS as an artifact.

## Project structure

```
app.go + *_binding.go   Wails bridge (the UI-facing API surface, per domain)
internal/agent          Turn loop, context assembly, compaction, multi-agent
internal/gateway        THE choke point: validation, modes, deny list, gates
internal/taskmgr        Task lifecycle, worker pool, emitter batching
internal/registry       Tool manifests + execution contracts
internal/tools          The tools themselves (one file per tool)
internal/llm            OpenAI-compatible streaming client (incl. vision)
internal/mcp            MCP client: stdio + streamable-HTTP, taxonomy
internal/store          SQLite (modernc.org/sqlite, pure Go) + migrations
internal/audit          Append-only audit trail (monthly JSONL + DB mirror)
internal/report         HTML report renderers (task/chat/project)
frontend/               React 19 + TS: stores, components, lib/wails.ts
DESIGN/                 Living design docs — start at DESIGN/README.md
```
