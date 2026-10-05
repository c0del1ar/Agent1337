# NEXT-MILESTONE — what is left, ranked, with sketches

Phases 0–6, the entire PLAN/10 tool catalogue, shell + multi-agent,
modes, MCP (all six slices), playbooks, multi-workspace, and full IPv6
are shipped. What remains, in the order I would tackle them:

## 1. STIX 2.1 export (S–M)

Export the IOCs a project already produces (`ioc_extract` results,
task findings) as STIX 2.1 JSON bundles, so they can be pushed to
MISP/OpenCTI or shared with a CERT.

- Where: new `internal/stix` (pure serializer) + a button next to
  "Export report" on a project row (`ProjectExportStix`).
- Mapping: `ioc_extract` kinds → STIX indicators
  (`file:hash:sha256`, `ipv4-addr`/`ipv6-addr`, `domain-name`, `url`,
  `email-addr`); optional STIX pattern syntax per indicator.
- Scope guard: export-only first. Import (feed → targets/reference
  sets) is a separate, larger decision.
- Follow DESIGN/TOOLS.md §5 conventions for tests (determinism,
  golden-file comparison).

## 2. MCP OAuth / authenticated remote servers (M)

Slice 5 (streamable-HTTP) deliberately shipped without auth. Remote
servers behind OAuth or bearer tokens can't connect yet.

- Sketch: extend `mcp.ServerConfig` with an auth block (bearer token
  first — stored in settings like MCP env values, excluded from audit;
  OAuth authorization-code flow second, needs a local loopback
  redirect handler).
- Hook point: `mcp.StreamableClientTransport.HTTPClient` (custom
  `http.Client` with a transport that injects headers) — the SDK field
  already exists.

## 3. Report history + compare (S)

Reports are generated on demand; nothing tracks them over time.
Keep an index of generated reports per project (path, date, task set
hash) in the DB, list them in the project section, and diff two
reports' coverage matrices (new techniques, findings gained/lost).
Builds directly on `report.RenderProject` + the `Reports/` folder
convention.

## 4. Discovery / tool breadth ideas (per-tool, use DESIGN/TOOLS.md)

New tools are now pure manifest work — see DESIGN/TOOLS.md §5 for the
checklist. Candidates worth considering:
- **UDP discovery** — currently degrades to TCP ping with a logged
  warning (`discover_hosts`); a real UDP probe (DNS/SNMP-style) would
  close that.
- **DNS zone coverage** — AAAA records are surfaced via LookupHost but
  not labeled per record type; a dedicated record-type breakdown would
  help dual-stack assessments.
- **SMB share enumeration depth**, **HTTP TLS/jarm fingerprinting**,
  **cookie/session flag audit** for `web_vuln_probe`.

## 5. Updater (needs distribution infra first)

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
