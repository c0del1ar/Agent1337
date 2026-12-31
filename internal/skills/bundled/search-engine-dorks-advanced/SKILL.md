---
name: search-engine-dorks-advanced
description: Advanced dorking across search engines and device/service search platforms — Shodan/FOFA/ZoomEye/Censys query syntax, Google/Bing/DDG/Yandex engine differences, vendor-specific admin-panel dorks, IoT/exposed-service hunting, and how to chain results into the app's tools.
---

# Advanced search-engine dorking (engines + device search platforms)

Extends `dork-cheatsheet` (engine-level dorks) with two more layers:
**device/service search platforms** (Shodan, Censys, FOFA, ZoomEye —
their own query languages, not Google dorks) and **engine-specific
syntax** beyond the Google defaults. Results chain into the app's
tools like any other recon.

## Device/service search platforms (query languages, not web indexes)

### Shodan
Filters: `hostname:`, `ip:`, `port:`, `org:`, `isp:`, `country:`,
`city:`, `geo:`, `product:`, `version:`, `os:`, `has_ssl:true/false`,
`has_ipv6:`, `ssl.cert.subject.cn:`, `ssl.cert.issuer.cn:`,
`ssl.jarm:`, `http.title:`, `http.html:`, `http.component:`,
`http.favicon.hash:`, `before:`/`after:` (dates), `vuln:CVE-…`,
`tag:`, `net:` (CIDR), `cloud:` (aws/gcp/azure/…).
Classic hunts:
- `product:"Apache httpd" port:8080 country:ID http.title:"Index of /"`
- `ssl.cert.subject.cn:*.target.com` (cert pivot on a program)
- `http.favicon.hash:<n>` — same favicon across domains of one org
  (compute the mmh3 hash locally from the favicon bytes)
- `vuln:CVE-2021-44228 product:java` style version hunts — verify
  against the live host before claiming (`http_probe`).
- Kibana/ES: `product:"Elastic" port:9200 country:…`,
  `http.title:"Kibana" -login`
- Cameras/NVR: `product:"Hikvision"`, `"webcamxp"`, `port:554 has_rtsp` —
  treat footage as sensitive; findings report the exposure, never
  embed live feeds in the report.
- `net:<cidr>` from `ripe_stat`/`peeringdb_asn` output chains the
  whole ASN surface.
Native path: `shodan_internetdb` for no-key IP lookups; full query
syntax via the web UI (`browser_open`) or API with the user's key
(`shell_run curl` against `api.shodan.io`).

### Censys
Search 2.x on `search.censys.io`: `services.port:`, `services.tls.*
(cert fields)`, `services.software: (product)`, `services.banner`,
`services.http.response.html_title`, `web.nihTypical` style helper
fields, `ip:`, `dns.names:`, `autonomous_system.asn:`,
`location.country:`, `labels:` (e.g. `labels: IOT`, `remote-desktop`).
Facets answer "what's running in this org's range" better than Shodan
for cert/relationship pivots: `dns.names: *.target.com` → facet by
ASN. Fetch via web UI or `search.censys.io/api/v2/hosts/search` with
the user's API id/secret (`shell_run` with `-u`).

### FOFA (fofa.info)
Chinese syntax family: `domain="target.com"`, `host=".target.com"`,
`ip="1.2.3.0/24"`, `title="管理"`, `body=" POWERED BY "`,
`icon_hash="1234"`, `cert="target.com"`, `app="Apache-httpd"`,
`os="Windows"`, `country="ID"`, `region="…"`, `after="2024-01-01"`,
protocol filters `protocol="http"`, port `port="9200"`.
Strongest for: `cert="*.target.com"` wildcards, `icon_hash` pivots,
and `app=` product trees (very deep Chinese+global app catalog).
API: `shell_run` against `fofa.info/api/v1/search/all?email=…&key=…&qbase64=…`
(query is base64 — build with `string_encode`/`shell_run`).

### ZoomEye
`site:target.com`, `ip:`, `cidr:`, `app:"Apache httpd"`,
`service:"http"`, `os:`, `device:`, `port:`, `title:"…"`, `ssl:"…"`,
`icon_hash:`, `after:`/`before:`. API via `api.zoomeye.hk` with the
user's JWT. Weaker coverage outside CN than FOFA; good second source.

### Quake (360), Netlas, Hunter (qianxin), fofa clones
Same shape as FOFA/ZoomEye; keep them as alternates when the big four
rate-limit. Netlas has clean JSON + `response.headers` filters and a
generous free tier — good default when the user has no keys.

### Cross-platform rules
- These engines **index the internet**, so results routinely include
  hosts outside any program. For each hit you intend to touch:
  resolve ownership (whois/ASN), check against the project scope,
  then decide. Publicly indexed ≠ in scope.
- Never run live exploitation because a search platform says a CVE
  banner exists. Banner ≠ version ≠ vulnerable; confirm with
  `http_probe` + `vuln_fingerprint` + the specific confirm tool.
- Don't click/interact with exposed feeds/panels beyond what a
  screenshot needs; the finding is the exposure, not a session in
  someone's camera.

## Engine-specific syntax (beyond Google defaults)

| Engine | Notes |
|---|---|
| **Google** | The canonical operator set; `before:`/`after:` work; results strongest for content. Send via `web_search` `dork:"none"`? No — Google CSE needs a key; `web_search`'s default provider is DuckDuckGo/SearXNG, so hand-verified Google-only dorks go through the browser. |
| **Bing** | `site:`, `inbody:` (like intext), `ip:` (works on specific IPs, and `ip:`+`site:` combos), `feed:`/`hasfeed:`. Bing often indexes different paths than Google — worth a second pass on stale targets. |
| **DuckDuckGo** | `site:`, `-site:`, `filetype:`, `intitle:`/`inurl:` mostly work; `!` bangs (`!gh <term>` jumps to GitHub search) are browser shortcuts. The app's `web_search` default provider. |
| **Yandex** | Best-in-class for filetype and `host:` syntax: `host:.target.com`, `r.host:`, `mime:pdf`, plus strong RU/CIS content. Browser only (no API in the app). |
| **Brave Search** (API in the app) | Standard operators, good `site:` support; set `provider:"brave"` in `web_search` when a key exists (`AGENT1337_BRAVE_API_KEY`). |
| **SearXNG** (self-hosted) | Aggregates engines; same operators as the underlying engines. `provider:"searxng"` in `web_search` when `AGENT1337_SEARXNG_URL` is set — best for bulk dork batches without per-engine rate limits. |

Multi-engine discipline: same dork, 2-3 engines, merge + dedupe —
coverage differs more than quality does. Log which engine produced
which URL (provenance for the report).

## Vendor/tech admin-panel dorks (engine + platform combos)

| Target | Dork (engine) / platform query |
|---|---|
| Jenkins | `intitle:"Dashboard [Jenkins]"` / `http.favicon.hash:81586312` (Shodan) |
| Grafana | `intitle:"Grafana"` + `-login` / `product:"Grafana" port:3000` |
| Kibana | `intitle:"Kibana"` / `app:"Kibana"` (FOFA) |
| phpMyAdmin | `intitle:"phpMyAdmin" "Create new database"` / `app:"phpMyAdmin"` |
| nacos/consul/etcd browsers | `app:"Nacos"` (FOFA), `port:8500 "CONSUL"` |
| Docker API | `port:2375 product:"Docker"` (Shodan) |
| kubelet | `port:10250 product:"Kubelet"` (Shodan) |
| Nacos/xxl-job/druid admin CN classics | FOFA `app="XXL-JOB"`, `app="Druid"` |
| Tomcat manager | `intitle:"Tomcat" "/manager/html"` / `http.title:"Apache Tomcat"` |
| Swagger | `intitle:"Swagger UI" -site:swagger.io` |
| .env / config exposure | `ext:env "DB_PASSWORD" -site:github.com` |
| Directory listings | `intitle:"index of" ".git"` |
| Cameras/NVR | `product:"Hikvision" country:…`, `intitle:"webcamXP"` |
| VPN concentrators (CVE bait) | `product:"FortiOS"` / `product:"Pulse Secure"` + version filters |
| RDP/VNC/SMB | `port:3389 has_ntlm` / `product:"VNC" port:5900` |
| Email/log tech | `port:2525 product:"Zimbra"`, `app:"MinIO"`, `app:"InfluxDB"` |

Pair every exposure with the matching native confirm tool: swagger →
`http_probe`+`web_crawl`, .git listing → `web_fuzz` for
`.git/HEAD`+`js_analyze` on recovered bundles, docker API →
`http_probe` port 2375 (version endpoint only), camera → report the
exposure class without interacting with media.

## Chaining into the app

1. Platform query (Shodan/FOFA/…) returns host list → dedupe →
   **scope check** (`ask_user` if a hit's ownership is ambiguous).
2. In-scope hits → `http_probe` (status/tech), `service_banner`,
   `vuln_fingerprint` for the version truth.
3. Cert pivots → `cert_transparency` expands the same org's hosts.
4. ASN/CIDR sweeps → `ripe_stat`/`peeringdb_asn` to frame the range,
   then `shodan_internetdb` per host (no-key path) for service truth.
5. Candidate CVEs → `cve_lookup` + `exploit_intel` → confirm tool.
6. Everything worth keeping → `asset_upsert` / finding via
   `finding_create` with the platform query as provenance.

## Hygiene

- Platform accounts: use the user's keys when they exist; note query
  credits (Shodan/Censys/FOFA all meter) in the plan before burning
  them on wide queries. `shodan_internetdb` is the keyless fallback.
- Cache results as files in the workdir (`write_file` the JSON/CSV) —
  re-querying a wide filter costs credits and the results rot.
- Recency filters (`after:`) matter more on device platforms than
  engines: banners older than the engagement window are stale until
  re-probed.
