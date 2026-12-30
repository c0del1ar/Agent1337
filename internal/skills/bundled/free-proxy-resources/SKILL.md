---
name: free-proxy-resources
description: Concrete free proxy sources (GitHub raw lists, ProxyScrape/Geonode/proxy-list.download APIs, HTML tables like free-proxy-list.net/spys.one/ProxyNova) with exact fetch paths, format notes, and a validate → rank → use chain via shell_run.
---

# Free proxy resources (sources, fetch, validation)

Sibling of `proxy-egress-resources` focused on one job: **get fresh
working free proxies**. Free lists rot in minutes-to-hours; always
fetch fresh, state the timestamp, and validate before handing a proxy
to the user or a workflow.

## Source table (what to fetch, how)

### GitHub raw lists (easiest — plain `host:port` text, curl-able)
| Repo / raw URL | Protocols | Notes |
|---|---|---|
| `TheSpeedX/PROXY-List` — `https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/http.txt` (+ `socks4.txt`, `socks5.txt`) | http, socks4, socks5 | Thousands of entries, refreshed hourly-ish; the default bulk source. |
| `monosans/proxy-list` — `https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/http.txt` (+ `socks4`, `socks5`) | http, socks4, socks5 | Actively maintained, includes anonymity/country JSON (`proxies.json`). |
| `proxifly/free-proxy-list` — `https://cdn.jsdelivr.net/gh/proxifly/free-proxy-list@main/proxies/all/data.txt` (+ per-protocol, JSON, CSV under `proxies/<proto>/data.json`) | http, https, socks4, socks5 | JSON/CSV variants carry country, anonymity, latency columns. |
| `roosterkid/openproxylist` — `https://raw.githubusercontent.com/roosterkid/openproxylist/main/HTTPS_RAW.txt` (+ `SOCKS4_RAW`, `SOCKS5_RAW`) | https, socks4/5 | Rotating mix, frequent commits. |
| `clarketm/proxy-list` — `https://raw.githubusercontent.com/clarketm/proxy-list/master/proxy-list-raw.txt` | http | Smaller, with a rated table in `proxy-list.txt`. |
| `mmpx12/proxy-list` / `zevtyardt/proxy-list` / `ShiftyTR/Proxy-List` | mixed | Backup sources when the primary ones 404 or thin out. |

Fetch: `shell_run curl -fsS '<raw-url>' -o <file>` (one per protocol),
then `read_file` / `grep_files` locally. GitHub raw URLs are stable and
rate-limit friendly; batch all three protocols at once.

### JSON APIs (filterable by country/anonymity)
| API | Format | Fetch |
|---|---|---|
| **Geonode** — `https://proxylist.geonode.com/api/proxy-list?limit=500&page=1&sort_by=lastChecked&sort_type=desc&protocols=http%2Chttps%2Csocks4%2Csocks5&filterUpTime=90` | JSON with `ip`, `port`, `protocols`, `anonymityLevel`, `latency`, `upTime`, `country` | curl, page through with `page=`; best metadata of the free APIs. |
| **Proxy-list.download** — `https://api.proxy-list.download.com/v2/get?lamin=t&ltype=<http|https|socks4|socks5>&limit=200&anon=<elite|anonymous>` | JSON list | curl; simple filter params. |
| **ProxyScrape** — `https://api.proxyscrape.com/v4/all-proxy-list?protocol=<...>` (and the classic `/v2/?request=displayproxies&protocol=http&timeout=10000&country=all`) | plain text or JSON | free tier, daily quota; per-protocol exports on the site. |
| **Proxyspace** — `https://proxyspace.pro/http.txt` (+ `https.txt`, `socks4.txt`, `socks5.txt`) | plain text | tiny quotas, but instant; good fallback. |

### HTML tables (browser only — JS/obfuscation, do not curl-scrape)
- `free-proxy-list.net`, `sslproxies.org`, `us-proxy.org`,
  `free-proxy-list.com` — same publisher, HTML table with
  anonymity/HTTPS/Google columns → `browser_open` + `browser_snapshot`.
- `spys.one` — heavy obfuscation (JS-decoded port digits), protocol/
  latency columns; snapshot then read rows carefully.
- `proxynova.com` — IPs are partially obfuscated in HTML; fine for a
  quick sample, not for bulk.
- `hidemy.name/proxy-list`, `proxydb.net` — filterable UI, slow pages;
  snapshot and note the page number.

### Special
- **Tor** — official exit-node bulk exits (`https://check.torproject.org/torbulkexitlist?ip=1`) or the Onionoo service; document that Tor exits are widely blocklisted and flagged.
- **Cloud provider ranges are not proxies** — do not list AWS/GCP IPs as proxies.

## Fetch + validate workflow

1. **Fetch fresh** (all in one `shell_run` call): pull 2-3 sources per
   protocol into the task workdir, e.g.
   `curl -fsS <raw-http> -o http-speedx.txt && curl -fsS <geonode> -o geonode.json && ...`
   Record source + fetch time for each file.
2. **Normalize**: split `ip:port` per line, strip whitespace/comments
   (some lists use `ip:port@protocol` or `ip:port|cc|anon` — note the
   format), merge sources per protocol, dedupe. Punycode/IDN does not
   apply; watch for port 0/65535 junk and non-IPv4 lines.
3. **Validate liveness** with a benign request through each proxy:
   - HTTP(S): `curl -x http://ip:port -sS -m 12 -o /dev/null -w '%{http_code} %{time_total}\n' https://api.ipify.org`
   - SOCKS5: `curl -x socks5h://ip:port ...`
   - Parallelize carefully (xargs -P) but stay under local ulimits;
     3-8 concurrent is realistic.
   - `api.ipify.org` returns the exit IP — compare against the proxy's
     claimed country when the user needs geo.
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
