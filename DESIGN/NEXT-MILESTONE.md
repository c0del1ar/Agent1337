# NEXT-MILESTONE — what is left, ranked, with sketches

Phases 0–6, the entire PLAN/10 tool catalogue, shell + multi-agent,
modes, MCP (all six slices), playbooks, multi-workspace, full IPv6,
STIX 2.1 export, the offensive-depth/defensive-validation tranche
(cookie_audit, tls_fingerprint, web_vuln_probe corpora + SSTI/CORS
checks, detection_payloads), the native exploitation tranche
(sql_inject, command_inject, lfi_read, ssti_eval, ssrf_fetch — bounded
confirmation + fixed-corpus extraction behind high-risk approval
gates, with native-first redirects from sqlmap/commix/tplmap/ssrfmap/
lfisuite), the exploitation-proof tranche (rce_exec — confirmed
template injection escalated to proven command execution with fixed
per-engine gadgets and fixed recon commands; cve_poc — named-CVE
verification from an embedded PoC corpus of 11 checks (10 CVEs,
including F5 iControl, PAN-OS write-read, S2-057, Confluence 22527)
plus a transient OOB callback
listener for blind JNDI-class checks, with native-first redirects from
msfconsole/msf/searchsploit), and the exploitation-depth tranche
(xxe_verify — in-band file reads, parser errors, blind OOB fetches;
nosql_inject — $ne/$eq differential + error signatures; ldap_inject —
wildcard/bypass/error filters; jwt_audit — alg-none, fixed 30-secret
dictionary, kid paths — all fixed-corpus, high-risk gated, with
native-first redirects from xxeinjector/xxer/xxeserv, nosqlmap and
jwt_tool/jwt-cracker) are shipped. What remains, in the order I
would tackle them:

## Done since the last revision

- **Interaction harness** — `todo_read`/`todo_write` (persistent
  per-conversation plan, re-injected every turn) and `ask_user`
  (structured, blocking clarification; orchestrator-only).
- **Project context** — `AGENTS.md`/`CLAUDE.md` injection from the
  project/workspace root, and `.skills/` playbooks with progressive
  disclosure (`skill_load`).
- **MCP auth** — bearer-token headers on remote servers plus the OAuth
  2.1 authorization-code flow (loopback redirect, token refresh,
  settings-stored tokens).
- **DNS record breakdown** — `dns_records` reports A/AAAA/CNAME/MX/NS/
  TXT (SOA/CAA in `all` mode) per name, PTR for IP targets.
- **Report history + compare** — every project export records a
  structured snapshot (`reports` table); the sidebar lists reports per
  project and compares two snapshots (techniques gained/lost, detection
  transitions, task/counter/state deltas).
- **UDP discovery** — `discover_hosts` now has a real UDP probe
  (`udp_probe`: auto/dns/snmp). Any UDP response or ICMP
  port-unreachable counts as live, so closed ports still prove the host
  answers; rows now report the probe that actually ran instead of the
  requested method.
- **Report lifecycle + audit** — every export (task/conversation/
  project/STIX) writes a `report.export` event to the central audit
  trail; history is capped at the newest 100 rows per project by
  housekeeping (files on disk untouched), and detaching a project
  deletes its history rows.
- **Offline TLS depth** — `pcap_summary` now extracts TLS handshake
  metadata from captures: SNI, JA3 client fingerprints, JA3S server
  fingerprints, negotiated version, cipher, and ALPN (TLS 1.2 only).
  Single-segment handshakes only (no reassembly, no decryption); GREASE
  values are filtered per spec and distinct values are capped at 256 per
  category so large captures stay bounded. Malformed/split records are
  counted, never fatal.
- **PE triage depth** — `pe_analyze` now walks the export directory
  (DLL name, ordinal base, named exports, forwarders, ordinal-only
  entries), the version resource (company/product/file/product version,
  original filename, description, internal name, copyright, with
  VS_FIXEDFILEINFO fallback), and the debug directory (CodeView RSDS and
  NB10 → PDB path, GUID, age). Hostile counts and out-of-section RVAs
  yield partial data instead of failures.
- **SMB share depth** — `smb_enum` v1.1.0 now reports per-share type,
  remark, backing path, current/max uses, SHARE_INFO_1005 flags, and the
  share security descriptor (owner/group SIDs, DACL ACEs with well-known
  names, Everyone/anonymous access) via a hand-written MSRPC srvsvc
  client (NetrShareEnum opnum 15, NetrShareGetInfo opnum 16) over the
  IPC$ named pipe. Fragment reassembly, capped entry/ACE counts, and a
  fallback to `ListSharenames()` when the pipe is unavailable. Wire
  layout verified byte-for-byte against impacket's NDR encoder; new
  `FuzzSMBRPCResponse` target in CI.
- **Exposed-credential detection** — `credential_exposed` scans an HTTP
  response (one GET per URL, no crawling, `Set-Cookie` skipped) or a
  user-attached file for known credential formats (AWS, GitHub, GitLab,
  Bitbucket, Atlassian, Slack, Discord, Telegram, Stripe, PayPal,
  Braintree, Adyen, SendGrid, Mailgun, Google, Azure Storage,
  Cloudflare, Datadog, Sentry, New Relic, Grafana, DigitalOcean,
  Netlify, Fly.io, Render, PlanetScale, Buildkite, npm, PyPI, Shopify,
  Square, Razorpay, Paddle, Anthropic, OpenAI, Groq, OpenRouter,
  Perplexity, Hugging Face, Notion, Linear, Airtable, HubSpot,
  Contentful, Terraform Cloud, Vault, Doppler, 1Password, JWT,
  HTTP Bearer/Basic, database and HTTP connection strings with embedded
  passwords, private-key blocks, webhooks) plus key=value secrets across
  env/YAML/JSON/TOML/PHP, including provider credential sets that
  require a complete tuple (SMTP per provider, Twilio, Vonage, Plivo,
  MessageBird, Sinch, Telesign, ClickSend, Bandwidth, PayPal, Braintree,
  Adyen, Checkout.com, Authorize.Net, 2Checkout, PayU, Mailgun, GitHub,
  GitLab, Bitbucket, Azure AD, Cloudflare, Datadog, Stripe, Vault) and
  the AWS temporary-credential rule (`ASIA…` + session token). Detection
  only: values are never used, validated against a provider, or chained
  onward (no `ChainStates`). Found credentials are reported in
  plaintext in rows, artifacts, and summaries so they can be rotated;
  `redact=true` masks them (prefix/suffix + SHA-256 fingerprint) for
  shareable output. Placeholder and low-entropy values are filtered.
  New `FuzzCredentialScanText` target in CI.
- **ARM64 disassembly** — `disasm_view` v1.1.0 decodes AArch64 in
  addition to x86/x86-64, for ELF `EM_AARCH64` and PE machine `0xAA64`.
  Fixed 4-byte instruction width with 4-byte resync on undecodable
  words (a 1-byte resync would misalign everything after it), GNU
  syntax output, and the linear sweep stops at `ret`, unconditional
  `b`, and `br` while continuing through `bl`, `blr`, and `b.<cond>`.
  Big-endian AArch64 is rejected with an explicit error.

## 1. Discovery / tool breadth ideas (per-tool, use DESIGN/TOOLS.md)

New tools are now pure manifest work — see DESIGN/TOOLS.md §5 for the
checklist. Candidates worth considering:
- **SMB session/user enumeration** — NetrSessionEnum (opnum 12) and
  NetrConnectionEnum (opnum 9) would name who is connected and from
  where; same srvsvc transport, two more stubs.

## 2. Updater (needs distribution infra first)

Only meaningful once there are release binaries to update. Sketch:
GitHub Releases + version manifest + signed checksums, in-app
"check for updates" binding, diff or full-binary replace with rollback.
Deferred until the app is actually distributed.

## Explicitly rejected / out of scope

- Per-project audit trails (audit stays central and append-only —
  see DESIGN/SECURITY.md §6).
- Model-facing MCP resources auto-injection (resources enter the
  context only through explicit user attachment — see SECURITY §4).
- Multi-DB workspaces (one app, one DB; projects are data roots).
- C2 infrastructure, real malware authoring, phishing kits, and
  targeting outside user-designated scope — see SECURITY.md §8.
