---
name: wordlist-payload-resources
description: Sourcing, validating, and using wordlists and payload sets with Agent1337 — built-in lists, project wl:<name> lists, public wordlist repositories, trimming/deduping, and payload families mapped to the app's attack tools.
---

# Wordlist and payload resources

Wordlists and payloads are **data inputs**. Agent1337 consumes wordlists
through native tools (`wordlist_info`, `web_fuzz`, `dns_enum`) and
payloads through the confirmation tools. Do not shell out to ffuf,
gobuster, dirb, hydra, or sqlmap — the native tools run the same checks
with structured results and scope enforcement.

## Built-in lists (no download needed)
- Subdomains: `dns_enum` with `wordlist: "small"|"default"` (embedded).
- Paths/directories: `web_fuzz` with `wordlist: "small"|"default"`
  (embedded, soft-404 calibrated).
- Ports: `port_scan` with its default/top-ports behavior; pass an
  explicit `ports` spec when the engagement has a known range.
- Start here. Only pull external lists when the built-in list visibly
  misses surface or the user provides a list.

## Project-managed lists (`wl:<name>`)
1. Save the list under `<workspace>/wordlists/<name>.txt` with
   `write_file` (approval-gated) — one entry per line.
2. Inspect it with `wordlist_info` (`name: "wl:<name>"`) — entry count,
   sha256, sample lines.
3. Reference it as `wordlist: "wl:<name>"` in `web_fuzz`.
   `dns_enum` only takes its built-in enum; for custom subdomain lists
   use `cert_transparency` + `web_search`, or write the discovered
   hosts as an explicit `targets` list to `http_probe`/`dns_records`.
4. Limits: up to 100,000 lines per file are used; longer files are
   truncated with a warning. Refs are jailed to `wordlists/`
   (`..`, absolute paths and escaping symlinks are rejected).

## Where to source public wordlists
Favour well-maintained, license-clear repositories; fetch a raw file
with `shell_run curl -fsS ... -o <file>` or read a page with
`browser_open`/`browser_snapshot`, then parse it as text before using:

| Purpose | Well-known sources |
|---|---|
| Web content / dirs | SecLists `Discovery/Web-Content/` (~common.txt, directory-list-2.3-medium.txt), Assetnote wordlists |
| Subdomains | SecLists `Discovery/DNS/` (subdomains-top1million-*.txt), Assetnote best-dns-wordlist |
| Passwords | SecLists `Passwords/` (rockyou.txt, top-100k), Probable-Wordlists |
| Usernames | SecLists `Usernames/`, `faker`-generated org lists |
| Parameters | SecLists `Discovery/Web-Content/burp-parameter-names.txt`, Arjun lists |
| API / GraphQL fields | SecLists `Discovery/Web-Content/api/`, graphql-wordlist projects |
| Fuzzing payloads | SecLists `Fuzzing/`, PayloadsAllTheThings, fuzzdb |

Always record: source URL, repo commit/tag if visible, retrieval date,
and line count. Deduplicate and lowercase where the target is
case-insensitive; trim blank/comment lines before writing to
`wordlists/`.

## Payload families → tool
- SQLi: `sql_inject` (error/boolean/time probes) — payload selection
  is built in; use `payload_craft` for custom context (DB-specific).
- NoSQL: `nosql_inject`; Command injection: `command_inject`;
  SSTI: `ssti_eval`; LDAP: `ldap_inject`; XXE: `xxe_verify`;
  SSRF: `ssrf_fetch`; LFI/path traversal: `lfi_read`.
- XSS/reflection probes and generic fuzz payloads: `web_vuln_probe` /
  `payload_craft` / `payload_generate`.
- Auth: `password_spray`, `password_audit`, `jwt_audit`,
  `cred_reuse_check` (only with a user-provided or discovered
  credential, inside scope — beware lockout thresholds).
- Encoded/obfuscated payloads: `encode_chain`, `string_encode`,
  `decode_encoder`, `payload_generate` (deterministic delivery
  artifacts — fetch-only; the tool does not execute them).

## Hygiene
- Do not run a 1M-line list against a live target without agreement:
  start with `small`, measure response budget (`max_requests` on
  `web_fuzz`), and stop when hits plateau.
- Credential attacks (`password_spray`) can lock accounts — check
  rate limits and lockout thresholds first.
- Keep downloaded files in the task workdir; keep scripts from
  wordlist repos unexecuted.
- Quote counts and source in the summary so the user can judge
  coverage.
