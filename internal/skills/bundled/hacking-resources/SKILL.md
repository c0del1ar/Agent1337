---
name: hacking-resources
description: Map of where to get hacking resources (domain lists, dorks, wordlists, exploit references, proxies, OSINT sources) and exactly which Agent1337 tool calls reach each one — with source rules that keep results usable and reliable.
---

# Hacking resources (where to get data, how to reach it)

Use this when the user asks you to **gather or use external reference
data**: "get all .br domains for schools", "find dorks for this
target", "grab a wordlist", "where is the exploit for CVE-…", "get a
fresh proxy list", "find email patterns for company X". Then pick the
channel below, call the matching native tool, and follow the sibling
resource skills for details.

Resource sources are **third-party data**, not targets. Downloaded
pages/files are inputs to parse, not code to run.

## Channel cheat sheet (how to fetch anything)

| Need | Use | Notes |
|---|---|---|
| Known URL → text/JSON/HTML | `browser_open` then `browser_navigate` + `browser_snapshot` | Works for JS-heavy pages (Cubdomain, registries). Snapshot is capped — raise `max_chars` if truncated. |
| Known URL → raw file/API | `shell_run` with `curl -fsS <url> -o <file>` | Not `http_probe` (that is for headers/status). Say what you are downloading and where it lands. |
| Search the open web (dork) | `web_search` with `queries` + `dork` preset | Passive: no traffic to targets; query is disclosed to the search provider. Result URLs are chainable. |
| Discover domains/subdomains | `cert_transparency`, `dns_enum`, `dns_records`, `whois_lookup`, `robtex_intel`, `urlscan_search`, `wayback_urls` | All passive. Domain lists built here are safe to reason about before any active call. Bulk TLD/keyword/date sources: see `domain-list-resources`. |
| Version/vuln/exploit intel | `cve_lookup`, `osv_query`, `exploit_intel`, `hacktivity_search` | Passive lookups; IDs you send are disclosed to those services. |
| OSINT profiles | `github_profile`, `gitlab_profile`, `username_profile`, `email_osint`, `social_links`, `phone_intel` | Passive; map person/org → handles → domains. Full pivot chains and web sources: `osint-resources`. |
| Local reference files | `list_files`, `read_file`, `grep_files` | For user-attached wordlists, dork sheets, notes. |
| Store a gathered list in the project | `write_file` (needs approval) into `<workspace>/wordlists/` as `wl:<name>`, then use via `wordlist_info` / `web_fuzz` / `skill_load` | Wordlist refs are jailed to `<workspace>/wordlists/`. |

Rules for every channel:
- Prefer a native tool over `shell_run`; the gateway's native-first
  gate will reject obvious shell equivalents (curl -I, dig, nmap, …).
  `shell_run` is for pipelines/downloads native tools don't cover.
- Scope guard applies to URL/hostlist params of active tools. Passive
  lookups against a third-party API (`web_search`, `urlscan_search`,
  `cert_transparency`, …) are the normal way to *discover* candidates;
  check candidates against the project's scope before any active scan.
- Do not feed an out-of-scope discovered host to an active tool just
  because a public list returned it. Use `ask_user` when scope is
  unclear.

## Domain-list workflow (the "school .br domains" example)
1. Clarify what "domains for schools" means: TLD(s), keyword, region,
   and whether the user wants candidates or verified live hosts.
2. **Passive-first expansion**: `cert_transparency` on known roots,
   `web_search` with site/filetype dorks, `whois_lookup` on candidate
   roots, `robtex_intel`/`urlscan_search` for neighbours. For zone
   files, `dns_axfr` only on an in-scope nameserver that allows it.
3. **Third-party domain databases** (Cubdomain, Domainsdb, HackerTarget
   host search, ViewDNS, DNSdumpster, SecurityTrails, crt.sh web UI):
   open the site with `browser_open`/`browser_navigate` (or fetch its
   JSON/CSV export endpoint with `shell_run` when the page exposes one)
   and read the result with `browser_snapshot`. If the page is
   JS-driven, snapshot after navigation, not from raw curl.
4. **Bulk data without a database account**: registries publish open
   zone/WHOIS data per TLD; for `.br` that is Registro.br / NIC.br.
   Prefer the official open data export over scraping UI tables, and
   record the source URL + retrieval date in the output.
5. Normalize and dedupe results (`decode_encoder` for punycode/IDN if
   needed), then persist: `asset_upsert` for inventory or
   `write_file` a list under `wordlists/` for later scanning.
6. After scope is loaded, feed candidates to `http_probe`,
   `dns_records`, `tls_inspect`, `web_vuln_probe`. Do not scan a
   domain just because a public database listed it.

## Dorks
`web_search` supports presets: `none`, `person`, `linkedin`,
`github`, `social`, `documents`, `paste`, `email`. For custom dorks
(site:, inurl:, filetype:, intitle:) send the full query with
`dork: "none"` — one query per line, max 8. Full library, operator
syntax, and per-goal templates are in `dork-cheatsheet`.

## Wordlists and payloads
- Built-in: `dns_enum` (`small|default`) and `web_fuzz` (`small|default`)
  embed subdomain/path lists.
- Project-managed: put files in `<workspace>/wordlists/` and reference
  them as `wl:<name>` in `web_fuzz` (and inspect with `wordlist_info`).
  Only `web_fuzz` currently consumes `wl:`; `dns_enum` is built-in only.
- Where to source wordlists, how to verify/trim them, and payload
  families: see `wordlist-payload-resources`.

## Exploit references
- CVE exists / affected versions: `cve_lookup`, `osv_query`.
- Public PoC/templates/Exploit-DB/Sploitus: `exploit_intel`.
- Disclosed-bounty dedup: `hacktivity_search`.
- Local exploitation: see `pentest-playbook`; verify a PoC before
  trusting it, then run it against the in-scope target. Full source
  list and usage rules are in `exploit-reference-resources`.

## Proxies and egress
- Agent1337 has no user-facing proxy pool setting. `proxy_listen`
  starts a local capture proxy for browser/tool traffic (`HTTP_PROXY`
  / `HTTPS_PROXY`); `proxy_flows` and `proxy_replay` inspect/replay.
  That proxy is for **traffic capture inside scope**, not for sourcing
  rotating external proxies.
- If the user wants a public proxy list, fetch it with `shell_run` or
  `browser_open`, treat it as data, validate entries, and state the
  trust profile (an unknown proxy sees all traffic). Source table and
  validate/use chain: `free-proxy-resources`; capture-proxy details:
  `proxy-egress-resources`.

## Cloud and containers
Metadata endpoint map (AWS/Azure/GCP IMDS variants), SSRF→credential
chains, Kubernetes/kubelet/etcd surfaces, Docker socket checks, and
the deeper reference libraries: `cloud-container-resources`.

## Coding and secure development references
For building tooling or fixing code alongside testing (secure coding
checklists, API references, vulnerability databases, framework
hardening guides) see `secure-coding-resources`. Keep the same rule:
references guide the fix; `hardening_*`, `config_audit`, `sigma_check`
confirm it.

## Source discipline
- Always state which source a list came from and when it was fetched;
  public databases go stale and are often incomplete.
- A domain appearing in a public DB does not prove it is live, owned
  by the expected party, or in scope.
- Keep downloaded scripts/binaries as data in the task workdir; do
  not run them as part of gathering.
- Respect source rate limits: batch queries instead of `shell_run`
  loops against a public database.
