---
name: domain-list-resources
description: Concrete sources for grabbing domain lists by TLD, keyword, or date (Cubdomain, Domainsdb, HackerTarget, RapidDNS, ViewDNS, WhoisDS, zone files, CommonCrawl, Tranco) with the exact fetch path for each — browser, curl, or native tool — and the normalize → store → probe chain.
---

# Domain list resources (TLD, keyword, date sweeps)

Sibling of `hacking-resources` focused on one job: **get lists of
domains** — by TLD (`.br`), by keyword ("school"), by registration
date (newly registered), or by host pivot (subdomains of a known
root). Each source below lists the fetch path inside Agent1337.

## Source table (what to query, how to fetch)

| Source | Best for | Fetch path |
|---|---|---|
| **Domainsdb.info** — `https://api.domainsdb.info/v1/domains/search?domain=<kw>&zone=<tld>` | keyword + TLD search, JSON, no key | `shell_run curl -fsS '<url>' -o domains.json`, then `read_file` / parse. Free tier rate-limited — batch keywords. |
| **CubDomain** — verified URL scheme (browser only; Cloudflare 403s plain curl) | daily registered domains per date + per-extension filter, keyword filter | Full element map in the CubDomain section below. |
| **DubDomain** — `https://www.dubdomain.com/new-domain-registered` | newly registered domains by date (sparse, ad-heavy UI, XHR data endpoint) | Full element map in the DubDomain section below. |
| **HackerTarget hostsearch** — `https://api.hackertarget.com/hostsearch/?q=<domain>` | subdomain → IP lines for one root, no key | `shell_run curl` (plain text). Free quota per day — one call per root. |
| **RapidDNS** — `https://rapiddns.io/subdomain/<domain>?full=1` | subdomain table, no key | `browser_open` + `browser_snapshot`, or curl the HTML and grep rows. |
| **ViewDNS** — `https://viewdns.info/reverseip/?host=<ip>&t=1` etc. | reverse IP / whois pivots | `browser_open` + `browser_snapshot` (HTML, no API). |
| **WhoisDS** — `https://www.whoisds.com/newly-registered-domains` | yesterday's newly registered domains (daily zip/txt) | `shell_run curl -o <file>`, unzip, `read_file`. Good for monitoring. |
| **ZoneFiles.io / daily zone drops** | full TLD zone snapshots | curl the daily export when free tier is offered; otherwise CZDS. |
| **ICANN CZDS** (`czds.icann.org`) + ccTLD registries | authoritative zone files for a TLD (`.br` → Registro.br) | zone access is requested per TLD by the operator; once the user has credentials, curl the zone file into the workspace. For `.br`, check Registro.br/NIC.br data pages first. |
| **CommonCrawl index** — `https://index.commoncrawl.org/CC-MAIN-<y>-<n>-index?url=*.edu.br&output=json` | TLD-wide URL harvest (wildcard host match) | curl the index query, keep the `url` field, dedupe hostnames. Huge — page/limit with `&limit=`. |
| **Tranco** (`tranco-list.eu`) / Umbrella top lists | most-visited domains baseline | curl the CSV. |
| **crt.sh** | certificates for a domain | native `cert_transparency` (or web UI via browser). |
| **passive DNS / scan history** | historical resolution + neighbours | native `robtex_intel`, `urlscan_search`, `wayback_urls`, `dns_records`. |
| **WHOIS bulk pivots** | registrar/registrant/name-server overlap | native `whois_lookup` (follows IANA→registry→registrar). |
| **DNSDumpster / DNSdumpster-style UIs** | one-shot recon graph | `browser_open` + `browser_snapshot` (form + token flow — use browser, not curl). |

Rule of thumb: **JSON/text API → curl; JS page or form → browser;
domain/host recon → native tool first.**

## CubDomain — verified element map (browser required)

Plain `curl` gets Cloudflare "Just a moment…" 403 on every path; a
real browser session passes. Drive it with `browser_open` +
`browser_navigate` + `browser_snapshot` (never curl).

URL scheme (verified live):
- Date index: `/domains-registered-dates` — calendar of the current
  month; each day is `Domains registered on <D> <Month> <Y>: <count>`
  → `/domains-registered-by-date/<yyyy-mm-dd>/1`. Prev month:
  `/domains-registered-dates/<yyyy-mm>`.
- Day page: `/domains-registered-by-date/<yyyy-mm-dd>/<page>` — 100
  rows per page, `Page <n> of <total>`; pagination links
  `/domains-registered-by-date/<date>/<page+1>`, prev/next day links
  at top. Volume is ~300-600k domains/day.
- Filters as query params (GET, bookmarkable):
  - `q=<keyword>` — substring match on the domain name
    (`.../2026-12-28/1?q=school` → "308 (filtered from 338,677)").
  - `ext=<slug>` — extension **without dots**, multi-label TLDs join
    without the dot: `.com`→`com`, `.my`→`my`, `co.my`→`comy`
    (slug = TLD with all dots removed). Sidebar "This day by
    extension" lists the canonical slugs with counts, e.g.
    `?ext=com` (138,941) — but it only shows the top extensions; use
    the dropdown for the rest.
  - `sort=` — `az` (default) | `za` | `short` (shortest first).
  - Combine: `.../2026-12-27/1?ext=com&q=school` → 155 hits.
- Per-domain report: each row's "Analyse →" links to
  `/site/<domain>` (WHOIS/DNS/SSL report page).

Page structure (what to scrape):
- `region "Domain list"` → one `<table>` (class
  `w-full border-collapse text-left`), rows
  `tbody tr.border-b.border-divider`, 5 columns:
  `#` | **Domain** (2nd cell — the text of the last `span`, class
  `font-mono text-[15px]`; first span is the letter avatar — strip
  it) | Extension | Length | Actions (the `Analyse →` link).
- Status line above the table: `Showing 1–100 of <N>` or
  `No domains match (filtered from <M>)` — read it to know when to
  stop paginating.
- Empty result renders as `No domains registered on <date> match
  "<q>" in .<ext>.` — treat as zero, not an error.

Reality check (tested 2026-12): second-level TLDs like `co.my` are
**not indexed** — `.my` yields ~18-43/day and none are `co.my` rows.
For sub-zone targets (`co.my`, `edu.br`), combine the day pages
(`q=` filter) with CommonCrawl/registry zone data instead of expecting
CubDomain to filter by sub-TLD.

Scrape loop (browser): navigate to
`/domains-registered-by-date/<date>/1?ext=<slug>&q=<kw>` → read
table rows → follow `Page <n+1>` link (or rewrite the page number)
until `Page <n> of <n>` or "No domains match" → collect domains →
next date. Keep per-page waits (~2-3s via `browser_snapshot`
cadence); the bot policy (`/bot`) shows they themselves rate-limit
to 120 req/min — mirror that restraint.

## DubDomain — verified element map

Ad-heavy legacy UI; the list page renders its data via XHR, so
`browser_snapshot` after full load (~5-6s) or read the data endpoint
directly.

- Date listing: `https://www.dubdomain.com/new-domain-registered` —
  heading `Domains Registered By Date`; the date list is injected
  client-side. Pagination links: `/new-domain-registered/2` (next),
  `/new-domain-registered/0` (newest). Expired domains twin:
  `/expired-domain-names`.
- Data endpoint (found via network inspection):
  `GET https://www.dubdomain.com/domainjson.php` → JSON array of
  records: `{ Id, Domain, WhoIs, CreationDate, ChangedDate,
  ExpirationDate, IP, City, AreaCode, DmaCode, CountryCode,
  CountryName, ContinentCode, Latitude, Longitude, RegionCode,
  RegionName, DNSReport (embedded HTML table) }`. This is the
  per-domain report payload — useful to enrich a domain you already
  have; the day-list rendering (which domains belong to which date)
  happens in the page's JS, so scrape the rendered list from the DOM
  rather than assuming the endpoint gives date buckets.
- Structure: `h1 "Domains Registered By Date"`, injected `ul` lists,
  footer duplicates the sections (`Domain Names Expired by Date`).
  No stable table classes — read `document.body.innerText` lines or
  the injected list items.

## Workflow — TLD + keyword sweep (".br school domains" example)

1. **Clarify shape**: TLD zone (`.br`), sub-zone (`edu.br`), or
   keyword match anywhere (`school` in domain name)? Output as raw
   list, live-host list, or enriched (IP/title)?
2. **Seed with keyword+TLD sources**: Domainsdb (`domain=school`,
   `zone=br`) → JSON list. Variants: `sekolah`, `colegio`, `escola`,
   `edu.br` zone. Log each query + count.
3. **TLD-wide harvest**: CubDomain day pages for `.br`
   (`/domains-registered-by-date/<date>/1?ext=br`, paginated — see the
   element map above), and/or CommonCrawl index
   wildcard `*.br` / `*.edu.br` filtered client-side by keyword.
4. **Registry/bulk data**: check Registro.br open-data/statistics pages;
   if the operator holds CZDS access, pull the zone and grep locally
   with `grep_files` (keyword like `escola|colegio|school`).
5. **Enrich in-app**: feed the candidate list to native tools —
   `whois_lookup` (registration dates/registrar), `dns_records` +
   `http_probe` (liveness + tech), `cert_transparency` (per-domain
   expansion), `ip_geo`/`peeringdb_asn` for hosting profile. Chain
   via task ids rather than re-pasting lists.
6. **Normalize + dedupe**: lowercase, strip `www.`, punycode-decode
   (`decode_encoder`), drop duplicates against the input list. Keep
   provenance columns: source, query, retrieval date.
7. **Store + reuse**: `write_file` the final list to
   `<workspace>/wordlists/schools-br.txt` (then it is `wl:schools-br`
   for future scans) and/or `asset_upsert` each into the project
   inventory. Summarize: per-source counts, dedupe result, liveness
   rate after probe.

## Workflow — monitoring new registrations

- WhoisDS daily file → diff yesterday vs today (`shell_run` diff or
  read both), filter by TLD/keyword, then `whois_lookup` the hits.
- Cubdomain per-date pages: iterate the date window; count per day.

## Workflow — expand one known domain

1. `cert_transparency` + `dns_enum` + `dns_records` (native, passive).
2. `robtex_intel` / `urlscan_search` for neighbours + history.
3. `wayback_urls` for old hosts still referenced.
4. HackerTarget/RapidDNS as extra filler when native results feel thin.
5. Verify the assembled set with `http_probe` before anything active.

## Working rules

- State source + query + date next to every list; merge sources only
  after dedupe, never by concatenation.
- Public databases lag and miss: treat counts as a lower bound and say
  so ("Domainsdb returned 312 rows for zone=br; that is a floor").
- Curl output lands in the task workdir as data; parse with
  `read_file`/`grep_files`, do not run it.
- Batch API calls within rate limits; if a source 429s, switch source
  instead of retrying the same URL.
- Register a `.zip`/`.gz` download: unzip via `shell_run` into the
  workdir, then use `list_files`/`read_file`.
