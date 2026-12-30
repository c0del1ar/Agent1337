---
name: free-proxy-resources
description: Verified free proxy sources (GitHub raw lists with live counts, Geonode/ProxyScrape JSON APIs, browser-scraped HTML tables like free-proxy-list.net and spys.one) with exact fetch paths, element maps, format notes, and a validate → rank → use chain.
---

# Free proxy resources (sources, fetch, validation)

Sibling of `proxy-egress-resources` focused on one job: **get fresh
working free proxies**. Free lists rot in minutes-to-hours; always
fetch fresh, state the timestamp, and validate before handing a proxy
to the user or a workflow. URLs and shapes below were verified live
(2026-12); formats drift — re-verify a failing source before dropping
it.

## Source table (what to fetch, how)

### GitHub raw lists (easiest — plain text, curl-able, no key)
| Repo / raw URL | Verified format & size | Notes |
|---|---|---|
| `TheSpeedX/PROXY-List` — `raw.githubusercontent.com/TheSpeedX/PROXY-List/master/{http,socks4,socks5}.txt` | plain `ip:port` lines; live counts ~2.2k http / ~2k socks4 / ~1.7k socks5 | The default bulk source; refreshed continuously. |
| `monosans/proxy-list` — `.../monosans/proxy-list/main/proxies/{http,socks4,socks5}.txt` + **`proxies.json`** | txt = `ip:port`; JSON = `{protocol, host, port, timeout, exit_ip, asn{...}, geolocation{country,city,...}}` — richest metadata of the raw lists | ~800 http / ~530 socks4 / ~230 socks5 live. Use the JSON when you need country/ASN filtering client-side. |
| `proxifly/free-proxy-list` — `cdn.jsdelivr.net/gh/proxifly/free-proxy-list@main/proxies/all/data.txt` (+ per-protocol `proxies/<proto>/data.{txt,json,csv}`) | txt lines can be `socks5://ip:port` (protocol prefix!); JSON = `{proxy, protocol, ip, port, https, anonymity, score, geolocation{country,city}}` | jsDelivr CDN = fast, no GitHub rate limit. Strip the `proto://` prefix when normalizing. |
| `roosterkid/openproxylist` — `.../roosterkid/openproxylist/main/{HTTPS,SOCKS4,SOCKS5}_RAW.txt` | plain `ip:port` (~4k total) | Rotating mix, frequent commits; SOCKS5 file works even when named HTTPS on older revisions — check content. |
| `clarketm/proxy-list` — `.../clarketm/proxy-list/master/proxy-list-raw.txt` | plain `ip:port` (~300) | Small but quality-checked; rated table with anonymity/Google columns in `proxy-list.txt`. |
| Backups: `mmpx12/proxy-list`, `zevtyardt/proxy-list`, `ShiftyTR/Proxy-List` | varies | Try when primaries 404 or thin out. |

Fetch: `shell_run curl -fsS '<raw-url>' -o <file>` (one per
protocol), then `read_file` / `grep_files` locally. GitHub raw URLs
are stable and rate-limit friendly; batch all protocols in one call.

### JSON APIs (filterable by country/anonymity — curl-able)
| API | Verified shape | Notes |
|---|---|---|
| **Geonode** — `https://proxylist.geonode.com/api/proxy-list?limit=500&page=1&sort_by=lastChecked&sort_type=desc&protocols=http%2Chttps%2Csocks4%2Csocks5` | `{data:[{ip, port(string), protocols[], anonymityLevel, latency, upTime, upTimeSuccessCount, country, city, isp, asn, google, lastChecked}], total, page}` | Best free metadata. Filters: `country=ID` (multi with comma), `anonymityLevel=elite\|anonymous\|transparent`, `filterUpTime=90`. `filterByOrg` is NOT a valid param (returns empty). Page with `page=`; ~5k live. |
| **ProxyScrape** — `https://api.proxyscrape.com/v4/free-proxy-list/get?request=display_proxies&proxy_format=protocolipport&format=text` (also `format=json` / `format=csv`) | text = `proto://ip:port` lines; JSON = `{proxies:[{alive, anonymity, average_timeout, ip_data{country,city,isp,as...}}], shown_records, total_records, nextpage}` | The old `/v2/?request=displayproxies&protocol=http&timeout=10000` still works as a plain-text fallback; `v4/all-proxy-list` does NOT exist (404). `proxy_format=protocolipport` prefixes the protocol — strip it. |
| **Proxyspace** — `https://proxyspace.pro/{http,https,socks4,socks5}.txt` | plain `ip:port` | Instant, tiny, no key; good last fallback. |
| **proxy-list.download** — `api.proxy-list.download.com/v2/get?...` | currently returning empty/301 — treat as unreliable; skip unless it recovers | Was a JSON filter API. |

### HTML tables (browser only)
- **free-proxy-list.net** (also `/ssl-proxy.html`, `/us-proxy.html`
  variants) — Cloudflare-fronted like cubdomain; `browser_open` +
  `browser_snapshot`. Verified structure: one `<table>` inside
  `.hero-data`, header `IP : PORT | COUNTRY | ANONYMITY | CHECKED`
  (ssl variant: `... | PROTOCOL | CHECKED`), ~50 rows rendered,
  `ip:port` in cell 1 as plain text, anonymity `Elite|Anonymous`,
  checked as "N secs". **Publisher verified**: `sslproxies.org` and
  `us-proxy.org` 302-redirect into `free-proxy-list.net/<variant>.html`,
  and the site footer links to dubdomain.com — one operator, one
  scrape target, not three.
- **spys.one** — the "JS-obfuscated ports" reputation applies to some
  views, but the current table renders `ip:port` plaintext in cell 1.
  Verified: proxy table is `document.querySelectorAll('table')[2]`
  (~33 rows), columns `ip:port | type+software (HTTP (Mikrotik/Squid))
  | anonymity code (NOA/ANM/HIA) | country (city) | hostname (ISP) |
  latency (4.141s) | — | uptime% (27% (15)) | last-checked`. Per-page
  size via POST form (`xpp`); keep default, paginate instead.
- **proxynova.com** — currently serving `Server Error` on
  `/proxy-server-list/`; treat as down rather than retrying in a
  loop. Historically IP-obfuscated via `document.write` fragments.
- **hidemy.name/en/proxy-list/, proxydb.net** — filterable UIs,
  paginated (`?start=` offset); browser only, snapshot each page.

### Special
- **Tor exits** — `https://check.torproject.org/torbulkexitlist?ip=1`
  → one IP per line (verified). Onionoo API for metadata. Tor exits
  are widely blocklisted and flagged — document that when suggesting
  them.
- **Cloud provider ranges are not proxies** — do not list AWS/GCP
  IPs as proxies.

## Fetch + validate workflow

1. **Fetch fresh** (all in one `shell_run` call): pull 2-3 sources per
   protocol into the task workdir, e.g.
   `curl -fsS <speedx-http> -o http-speedx.txt && curl -fsS '<geonode>' -o geonode.json && ...`
   Record source + fetch time for each file.
2. **Normalize**: split `ip:port` per line; handle the two prefix
   variants found in the wild (`socks5://ip:port` from proxifly/
   proxyscrape v4, `ip:port|cc|anon` pipe-delimited) — strip scheme
   and pipes into columns. Merge sources per protocol, dedupe. Watch
   for port 0/65535 junk and non-IPv4 lines.
3. **Validate liveness** with a benign request through each proxy:
   - HTTP(S): `curl -x http://ip:port -sS -m 12 -o /dev/null -w '%{http_code} %{time_total}\n' https://api.ipify.org`
   - SOCKS5: `curl -x socks5h://ip:port ...`
   - Parallelize carefully (xargs -P); 3-8 concurrent is realistic.
   - `api.ipify.org` returns the exit IP — compare against the
     proxy's claimed country (Geonode/monosans JSON give you country
     to check against).
4. **Rank**: keep by (status 200, latency, anonymity level if known,
   uptime% from Geonode). Emit a table: proxy, protocol, country,
   anonymity, latency ms, source, checked-at timestamp.
5. **Report honestly**: "checked 1,800 candidates, 214 alive, 61
   elite-HTTPS" — free lists are typically 5-15% alive at fetch time.
   State that numbers decay; re-check before anything important.

## Using the working list

- `shell_run` / curl: `curl -x http://ip:port ...` or export
  `HTTP_PROXY`/`HTTPS_PROXY` (and `ALL_PROXY=socks5h://...`) for the
  command. Overriding proxy env in `shell_run`'s `env` param is an
  ordinary variable — PATH/HOME overrides are what get gated.
- Native Agent1337 HTTP tools build their own transports and do not
  read a proxy list or env proxy — do not promise proxied native
  tools; say which path (curl/browser) is proxied.
- The app's `proxy_listen` is a local capture proxy (in-scope traffic
  archiving), not a rotation pool or an upstream provider.
- Browser sessions may carry the user's logged-in platform sessions —
  do not point them at random free proxies.

## Operating rules

- An unknown proxy sees and can modify all plaintext traffic and TLS
  metadata (CONNECT). Keep credentials, cookies, and authenticated
  traffic off free proxies; they are for unauthenticated reachability
  and geo checks.
- Scope still applies: do not route around out-of-scope or excluded
  targets, and do not rotate proxies to bypass rate-limit or ban
  rules.
- Downloaded lists are data: parse, dedupe, keep unexecuted; never
  run "proxy checker" binaries from the internet when a curl loop
  answers the same question.
- Batch source fetches; if a source 429s or 404s, fall through to the
  next in the table instead of retrying.
