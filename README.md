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
- **Toolkit** — 154 deterministic tools across discovery, OSINT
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
  rce_exec, cve_poc, xxe_verify, nosql_inject, ldap_inject, jwt_audit,
  php_session_uaf, forminator_upload, mainwp_register,
  nextjs_middleware_bypass, vite_fs_bypass, n8n_form_file_read,
  grafana_path_traversal, node_brotli_trigger)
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
  path injection — raw tokens are never stored in findings;
  php_session_uaf reproduces the php2shell chain (CVE-2026-109618 /
  CVE-2026-109619) by poisoning the PHP session file through a paced
  upload-progress multipart and including it via a fixed LFI parameter
  corpus, proving execution with a per-run canary plus id/ver output
  (a 5xx during the stall is reported only as a crash indicator, never
  as confirmation); forminator_upload reproduces CVE-2026-15748
  (Forminator <= 1.56.1) by forging a Select record that Forminator
  stores unsanitised, carrying a fixed MIME-bypass config that lets a
  canary PHP file through, then locating the written file through the
  public WordPress media REST endpoint instead of guessing the random
  path — proof requires the canary plus id/ver output and is re-verified
  with a second canary, while a file that is only served as source is
  reported as a confirmed write, never as RCE; mainwp_register
  reproduces the MainWP Child < 6.1.2 unauthenticated administrator
  bypass with one register POST carrying a tool-generated public key
  whose private half is discarded, confirming only when the site issues
  authentication cookies that open administrator-only pages staying
  closed without them (cookie values are never stored);
  nextjs_middleware_bypass reproduces CVE-2025-29927 by sending one
  fixed `x-middleware-subrequest` value (the middleware file name
  repeated five times, matching Next.js's internal recursion depth) to
  a fixed set of protected paths — it carries no payload and no
  credential, and the model may name paths but never hosts. Proof is a
  three-way differential per path: the baseline must be protected, a
  depth-one control value must stay protected, and the depth-five value
  must return real protected content that is neither a login form nor a
  catch-all page, reproduced on a second attempt. A site that opens for
  any header value is a different mechanism and is never claimed as
  this CVE; the Next.js version is not claimed; vite_fs_bypass
  reproduces CVE-2025-30208 by appending one fixed query suffix
  (`?raw??` or `?import&raw??`) to an `@fs` URL on a Vite dev server.
  It reads only a fixed corpus of well-known system files — the model
  chooses the target, never a file — and confirms differentially: the
  plain `@fs` URL must be blocked with 403, the bypass must return real
  content matching that file's signature, and a second suffix syntax
  plus a repeated baseline must reproduce it. A server whose plain
  `@fs` URL already serves the file has no gate at all and is reported
  as ungated, never as this CVE; n8n_form_file_read reproduces
  CVE-2026-21858 ("Ni8mare") by POSTing one fixed JSON body to an n8n
  Form Webhook endpoint — n8n calls `copyBinaryFile()` on
  `req.body.files` without checking that the request is really
  `multipart/form-data`, so a client-controlled `filepath` is read and
  returned. It carries no payload, no command and no credential, and
  reads only the same fixed corpus of well-known system files, so the
  endpoint is the only thing the model chooses. Proof is differential:
  a negative control naming a definitely-nonexistent path (generated
  per run) must return no file signature, a real corpus path must
  return 2xx content matching that file's signature, and a second read
  plus a repeated control must reproduce it with identical content. If
  the negative control already yields a signature the response does not
  depend on the path sent, so nothing is claimed; grafana_path_traversal
  reproduces CVE-2021-43798 — the December 2021 Grafana 8.x 0day — by
  placing a fixed thirteen-level `../` sequence under
  `/public/plugins/<id>/`, a static route that never normalises dot
  segments. Both corpora are fixed (bundled plugin ids and the same
  well-known system files), so only the target URL is the model's to
  choose. Proof is differential: `plugin.json` must return 200 with
  that plugin's own id, a control traversal to a random nonexistent
  path must return no file signature, the real traversal must return
  200 content matching the file's signature, and a second plugin id
  must return byte-identical content with the control still closed. A
  target without the plugin route is never claimed; node_brotli_trigger
  reproduces CVE-2026-111497 (out-of-bounds write in Node.js's Brotli
  decoder) strictly on loopback labs, following the upstream PoC's own
  boundary. It builds one fixed malformed Brotli stream, verifies it
  against the PoC's SHA-256, and delivers it through one of three fixed
  transports — framed TCP against the reference record/stock-node
  service, a chunked HTTP body with `Content-Encoding: br`, or a
  transient local origin the target fetches. Targets must be
  `127.0.0.1`, `::1` or `localhost`; there is no payload, command or
  callback the model can supply. Proof is differential: the lab must
  answer its health check before the attempt and then fail four
  post-trigger checks. A patched build rejects the stream
  (`ERR__ERROR_FORMAT_BLOCK_SWITCH` or a decompression error) and stays
  healthy, reported as `rejected`; the upstream RCE profiles are not
  implemented, so the claim is availability impact only. Defensive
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
- **Browser sessions & platform submission** (ADR 0002/0003) — the app
  keeps one browser with a persistent profile, chosen from the browsers
  installed on your machine: chromium-family (Chrome, Brave, Edge,
  Vivaldi — CDP) and firefox-family (Firefox, LibreWolf, Waterfox, Zen
  — WebDriver BiDi); auto follows your OS default. You log into
  Bugcrowd / HackerOne via the app's visible login window (credentials
  never reach the app), and the `browser_*` tool family
  (open/navigate/snapshot/click/type/screenshot/close) reads engagement
  scope and submits reports with your session. Reading flows freely;
  every click/keystroke parks for your approval unless the conversation
  runs in full mode.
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
4. Optional: **Settings → MCP servers** to register MCP servers (one-click presets: Burp Suite, Semgrep, Playwright, Nmap, GitHub, Ghidra, Shodan, Censys Platform),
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

**CI** (`.github/workflows/ci.yml`): pushes and PRs run the GOOS filename
lint, full-module Windows/Darwin cross-compile, vet/gofmt/tests, and the
frontend suite across 3 OSes; pushing a `v*` tag adds a garble release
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
