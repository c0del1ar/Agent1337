---
name: osint-resources
description: OSINT source map and pivots — person, email, username, phone, domain, company, and network identity chains using the app's native OSINT tools plus web sources (breach checkers, people-search sites, archives, social platforms) with exact fetch paths.
---

# OSINT resources (person → handles → emails → domains → network)

Sibling of `hacking-resources` for identity work: start from a name,
handle, email, phone, or company and walk the pivot chain. Native
tools first; web sources fill what native coverage misses.

## Native OSINT tools (passive, use these first)

| Goal | Tool | What it gives |
|---|---|---|
| Username exists where | `username_profile` (`platforms: common\|all`) | Account presence + URLs across GitHub/GitLab/Codeberg/Bitbucket/dev.to/Keybase/HN/Reddit (+Medium, Mastodon, npm, PyPI). |
| GitHub deep dive | `github_profile` | Repos, orgs, activity for a handle. |
| GitLab deep dive | `gitlab_profile` | Same for GitLab. |
| Social link harvest | `social_links` | Extracts social/profile links from a page (bio sites, company pages). |
| Email profiling | `email_osint` | Syntax, provider class, Gravatar presence, MX of the domain; custom domains come out as chainable rows. |
| PGP keys | `pgp_keyserver` | Fingerprints + verified UIDs for an email (keys.openpgp.org). |
| Phone parse/classify | `phone_intel` | Offline: country, region, type heuristic, E.164. |
| IP/ASN context | `ip_geo`, `ripe_stat`, `peeringdb_asn` | Geo/ISP, announced prefixes, org profile. |
| Domain intel | `whois_lookup`, `dns_records`, `cert_transparency`, `urlscan_search`, `robtex_intel`, `wayback_urls` | Registration, DNS, certs, scan history, neighbours. |

## Web sources to fill the gaps (browser or web_search dorks)

| Need | Sources | Fetch |
|---|---|---|
| Breach exposure (told-to-me data only when user provides it) | HIBP `haveibeenpwned.com/unifiedsearch/{email}` (JSON), DeHashed, IntelX | `shell_run curl` the HIBP public endpoint (no key needed for basic), browser for the rest. |
| People search / DOB | thatsthem, truepeoplesearch, fastpeoplesearch, radaris | `browser_open` + `browser_snapshot`; heavily bot-gated — snapshot slowly, one query at a time. |
| Social pivots | X/Twitter advanced search, LinkedIn (needs login), Facebook, Instagram, TikTok, Telegram (`t.me/<handle>`), Discord (`discord_invite` native for invites) | browser with the user's session where appropriate; dorks from `dork-cheatsheet` (`person`, `social`, `linkedin` presets). |
| Docs/files about a target | Google `filetype:` dorks, DocumentCloud, Internet Archive texts | `web_search` `documents` preset → probe/download interesting hits. |
| Archived pages | archive.org Wayback (native `wayback_urls` for URLs; web UI for full snapshots), archive.today | native first; browser for a specific snapshot. |
| Company graph | OpenCorporates, SEC EDGAR (`efts.sec.gov/LATEST/search-index?q=`), Crunchbase (paywalled), LinkedIn company pages | curl EDGAR (open API), browser for the rest. |
| Code leaks | GitHub code search (`github_profile` for a user; dork `site:github.com "target"` for org mentions), Gitea/Codeberg search, GitDorker-style lists | native + dorks; repos are chainable targets. |
| Paste/history dumps | pastebin/rentry/paste.ee — `paste` dork preset | `web_search` → `http_probe` only if in scope, else just record. |
| Cryptocurrency | blockchair.com API, oxt.me, blockchain.com explorer | curl Blockchair (`api.blockchair.com`), browser for the rest. |
| Transport/travel (scoped engagements) | public flight trackers (ADSBexchange API), ship AIS (marinetraffic — gated) | browser; only when the engagement includes this. |
| Images/face | Google Lens, Yandex images, PimEyes (gated) | browser upload flows — use `browser_open` + `browser_type`/`computer_*` when file upload is needed. |
| Domain bulk (by TLD/keyword/date) | Domainsdb, Cubdomain, WhoisDS, CommonCrawl | full table in `domain-list-resources`. |

## Pivot chains (run them in this order)

1. **Name → handles**: dork presets (`person`, `social`, `linkedin`)
   → candidate handles → `username_profile` on each (validate which
   are real) → `github_profile`/`gitlab_profile` on code handles.
2. **Handle → emails**: repos/bios leak emails — `github_profile`
   commits, `social_links` on bio pages, `web_search` `"@domain"`.
   Confirm each with `email_osint` + `pgp_keyserver`.
3. **Email → domains**: custom-domain emails → `whois_lookup` +
   `dns_records` + `cert_transparency` on the domain → expand.
4. **Domain → infrastructure**: hosting profile via `ip_geo`,
   `ripe_stat`, `peeringdb_asn`; neighbours via `robtex_intel`,
   `urlscan_search`; history via `wayback_urls`.
5. **Phone → identity**: `phone_intel` classifies offline; carrier/
   owner lookups are web-gated (thatsthem etc.) and jurisdiction-
   sensitive — go through the browser, one query at a time.
6. **Company → asset map**: OpenCorporates/EDGAR for entity names →
   ASN/prefix via `ripe_stat`/`peeringdb_asn` → domain inventory via
   `domain-list-resources` → live check via `http_probe`.

## Working rules

- Native tools are passive and disclose the queried value to the
  service; say so once per chain, not per call.
- Rate limits: `username_profile` max 32 targets; `email_osint` max
  32; batch smartly instead of one-per-call loops.
- People-search and breach sites are bot-gated; browser snapshots,
  slow and single-threaded. If a CAPTCHA appears, tell the user —
  do not try to solve it.
- Record per-fact provenance (source URL + date); OSINT decays fast
  and stale pivots poison the whole chain.
- Keep findings organized per subject (name/handle/email/domain as
  keys); `asset_upsert` for infrastructure items, `write_file` for
  working notes the user can reuse.
- Respect platform ToS where the user cares about account exposure;
  logged-out scraping of gated platforms is the fastest way to lose
  the user's accounts — prefer dorks + public endpoints first.
