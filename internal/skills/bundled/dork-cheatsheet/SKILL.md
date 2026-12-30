---
name: dork-cheatsheet
description: Search-engine dork library for agent use — operator syntax, Google/Bing/DuckDuckGo caveats, per-goal query templates (domain discovery, exposed files, admin panels, secrets, vulnerable versions), and how to drive them through web_search.
---

# Dork cheatsheet

Dorks are plain search-engine queries. In Agent1337 they go through
`web_search` (presets for common profiling or `dork: "none"` for a
verbatim query), and result URLs come back as chainable rows.

## How to emit dorks
- `web_search` takes up to 8 queries per call, one per line.
- Use `dork: "none"` when you write the full operator query yourself.
- Presets (`person`, `linkedin`, `github`, `social`, `documents`,
  `paste`, `email`) wrap your term in a curated template — do not add
  operators that duplicate the preset.
- `max_results` is capped by provider (Google CSE 10, Brave 20, DDG
  lower); raise it only when a query is genuinely broad.
- Queries are disclosed to the search provider. Do not put secrets or
  private hostnames in a dork.

## Operator syntax (Google-compatible; Bing/DDG differ slightly)
`site:`, `inurl:`, `intitle:`, `allintext:`, `filetype:`, `ext:`,
`before:`/`after:` (date), `-` exclusion, `OR`/`|`, `"exact phrase"`,
wildcard `*` inside phrases, `cache:` (legacy), `related:`.

Combined example:
`site:example.com -inurl:www filetype:pdf "internal" after:2024-01-01`

## Per-goal templates
### Domain and subdomain discovery
- `site:*.example.com -www`
- `site:example.com inurl:admin OR inurl:login OR inurl:dashboard`
- `"example.com" -site:example.com` (mentions elsewhere, partners, docs)
- `site:pastebin.com OR site:rentry.co "example.com"`
- For TLD-wide sweeps (e.g. `.br` schools): combine `site:edu.br
  "escola"` style queries with public domain databases — search
  results are a seed, not a complete list.

### Exposed documents and secrets
- `site:example.com (filetype:pdf OR filetype:docx OR filetype:xlsx)`
- `site:example.com ext:env OR ext:bak OR ext:sql OR ext:log`
- `site:example.com "password" OR "api_key" OR "secret" OR "token"`
- `site:github.com "example.com" "password"` (code search via engine)
- `site:trello.com OR site:notion.site "example.com"`

### Admin panels and internal apps
- `site:example.com intitle:"index of" "parent directory"`
- `site:example.com inurl:portal OR inurl:cpanel OR inurl:webmail`
- `site:example.com intitle:"phpMyAdmin" OR intitle:"Grafana" OR intitle:"Kibana"`

### Technology and version fingerprints
- `site:example.com "Powered by" "WordPress"` — adjust per tech found
  by `http_probe` (`tech`, `framework` fields).
- `site:example.com inurl:wp-content OR inurl:wp-admin`
- `site:example.com intitle:"Swagger UI" OR inurl:/api/v1`

### Account and person pivots
- Preset `person` covers LinkedIn/X/Facebook/Instagram/About.me.
- Preset `github` for repositories and presets `social` for community
  mentions; use `username_profile` after discovering a handle.

### Bug bounty / public reports
- `site:hackerone.com/reports "example.com"`
- `site:bugcrowd.com "example.com"`
- Pair with `hacktivity_search` (official disclosed-report search) so
  dedup uses the API rather than search snippets.

## Operational rules
- Search results are **leads**: a URL in a dork result has not been
  visited and is not evidence. Confirm with `http_probe`/`web_crawl`
  only when the host is in scope.
- Iterate queries from what `http_probe`/`web_crawl` reveal (paths,
  framework names, parameter names) instead of firing a fixed list.
- If a query returns nothing, vary operator or provider; do not repeat
  the identical query.
- Record the exact query text alongside findings when a dork led to a
  discovery — it is part of the reproduction.
- Device/service search platforms (Shodan/Censys/FOFA/ZoomEye) have
  their own query languages and result discipline — see
  `search-engine-dorks-advanced`.
