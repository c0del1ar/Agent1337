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
jwt_tool/jwt-cracker), and the php2shell tranche (php_session_uaf —
CVE-2026-109618 / CVE-2026-109619 session-poison + LFI chain with a
fixed payload, fixed session-path/LFI-parameter corpora, a paced
upload stall, and canary re-verification; 5xx/reset during the stall
is reported only as a crash indicator), and the Forminator tranche
(forminator_upload — CVE-2026-15748 on Forminator Forms <= 1.56.1: one
tool-built forged field record with a fixed MIME-bypass corpus, the
stored file located through the public media REST endpoint by its
per-run canary, second-canary verification, and an honest
`write_confirmed` state when the file is located but inert), and the
MainWP tranche (mainwp_register — the MainWP Child < 6.1.2 unauthenticated
administrator bypass: one register POST with a tool-generated public key
whose private half is discarded, confirmed only when cookies are issued
AND they open administrator-only pages that stay closed without them,
with cookie values never stored), and the Next.js tranche
(nextjs_middleware_bypass — CVE-2025-29927: one fixed
`x-middleware-subrequest` value carrying the middleware file name five
times, no payload and no credential, model-supplied paths only, and a
three-way differential (protected baseline, protected depth-one control,
real content at depth five) with re-verification; a site that opens for
any header value is a different mechanism and is never claimed), and
the Vite tranche (vite_fs_bypass — CVE-2025-30208: fixed `?raw??` /
`?import&raw??` suffixes on `@fs`, a fixed well-known-file corpus so the
model never names a file, and a differential 403-baseline → 200-content
confirmation with a second suffix and a repeated baseline; a server that
already serves the file without the suffix is reported as ungated, not
as this CVE), and the n8n tranche (n8n_form_file_read — CVE-2026-21858
"Ni8mare": one fixed JSON body whose `files.filepath` n8n reads because
it never verifies the request is `multipart/form-data`, the same fixed
well-known-file corpus so the model never names a file, and a
differential confirmation that includes a per-run negative control
(a nonexistent path must yield no signature), a signature-checked real
read, and a repeated read plus repeated control; a control that already
yields a signature means the response does not depend on the path sent
and nothing is claimed), and the Grafana tranche (grafana_path_traversal
— CVE-2021-43798: a fixed thirteen-level `../` under
`/public/plugins/<id>/`, a fixed plugin-id corpus plus the same
well-known-file corpus so the model names neither, and a differential
confirmation requiring a plugin.json baseline carrying that plugin's own
id, a negative control that yields no signature, a signature-checked
real read, a byte-identical second read through another plugin id, and a
repeated control; a target without the plugin route is never claimed)
are shipped. What remains, in the order I would tackle them:

## 1. MCP OAuth / authenticated remote servers (M)

Slice 5 (streamable-HTTP) deliberately shipped without auth. Remote
servers behind OAuth or bearer tokens can't connect yet.

- Sketch: extend `mcp.ServerConfig` with an auth block (bearer token
  first — stored in settings like MCP env values, excluded from audit;
  OAuth authorization-code flow second, needs a local loopback
  redirect handler).
- Hook point: `mcp.StreamableClientTransport.HTTPClient` (custom
  `http.Client` with a transport that injects headers) — the SDK field
  already exists.

## 2. Report history + compare (S)

Reports are generated on demand; nothing tracks them over time.
Keep an index of generated reports per project (path, date, task set
hash) in the DB, list them in the project section, and diff two
reports' coverage matrices (new techniques, findings gained/lost).
Builds directly on `report.RenderProject` + the `Reports/` folder
convention.

## 3. Discovery / tool breadth ideas (per-tool, use DESIGN/TOOLS.md)

New tools are now pure manifest work — see DESIGN/TOOLS.md §5 for the
checklist. Candidates worth considering:
- **UDP discovery** — currently degrades to TCP ping with a logged
  warning (`discover_hosts`); a real UDP probe (DNS/SNMP-style) would
  close that.
- **DNS zone coverage** — AAAA records are surfaced via LookupHost but
  not labeled per record type; a dedicated record-type breakdown would
  help dual-stack assessments.
- **SMB share enumeration depth** — per-share permission detail beyond
  the current share listing.

## 4. Updater (needs distribution infra first)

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
