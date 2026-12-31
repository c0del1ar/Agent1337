---
name: proxy-egress-resources
description: Egress and proxy handling in Agent1337 — using proxy_listen/flows/replay for in-scope traffic capture, getting public proxy lists safely, environment variables, and how browsing/downloading respects proxy and scope boundaries.
---

# Proxy and egress resources

Agent1337 does not ship a rotating-proxy pool or a "proxy provider"
setting. Egress is direct from the app unless the environment or the
user configures a proxy. This skill separates the two use cases:
capturing traffic inside scope, and sourcing external proxy lists as
data.

## In-scope traffic capture (native)
- `proxy_listen` starts a local MITM/capture proxy bound to the
  conversation/project. Point a browser or tool at it via
  `HTTP_PROXY`/`HTTPS_PROXY` (and trust its CA for HTTPS) to archive
  requests/responses into the project traffic store.
- `proxy_flows` lists captured flows; `proxy_replay` replays a recorded
  request back to its target — scope guard re-checks the target and
  rejects out-of-scope or excluded hosts.
- `proxy_stop` tears the listener down. Stop it when the capture is
  done.
- `pcap_summary` / `pcap_tls` (if a pcap is attached) and `traffic`
  views summarize captured traffic; use these instead of manual tcpdump.
- Adding a tool/browser to the proxy is an explicit operator action;
  tell the user the proxy address and CA requirement rather than
  assuming it is global.

## Getting a public proxy list (when the user asks)
Concrete source table (GitHub raw lists, JSON APIs, HTML tables) plus
the fetch → normalize → validate → rank chain live in
`free-proxy-resources`. Shape of the work:
1. Fetch fresh from maintained sources with `shell_run curl -fsS <url>
   -o <file>` or read the page with `browser_open` +
   `browser_snapshot`.
2. Validate before suggesting use: protocol, host:port format, country,
   anonymity, last-checked timestamp. Test reachability with a benign
   request (a curl pipeline via `shell_run` through the proxy).
   Public free proxies are frequently dead, slow, or hostile.
3. **Traffic exposure**: an unknown proxy sees and can modify all
   plaintext traffic and TLS metadata. Keep credentials, session
   cookies, and authenticated in-scope traffic off random public
   proxies. Use the operator's own proxy/VPN, or `proxy_listen` for
   capture.
4. To use a list in a workflow, save it under the workspace with
   `write_file` and document source + fetch time. Agent1337's native
   HTTP tools use their own transports and do not automatically read a
   proxy list — configuring `HTTP_PROXY`/`HTTPS_PROXY` in the
   environment or per `shell_run` `env` is what routes traffic (note:
   overriding PATH/HOME is approval-gated; proxy env is ordinary).
   The `proxy_listen` proxy is for browser/tool capture, not rotation.

## Environment and config
- Proxy env vars are honored by `curl` and by Go HTTP clients that
  call `ProxyFromEnvironment`; many native scanners build custom
  transports that do not use an env proxy. Do not promise that setting
  `HTTP_PROXY` routes every native tool — say which tool you are
  configuring.
- Browser sessions are launched by the app's browser manager; use
  `browser_open` rather than launching your own Chromium with proxy
  flags. A conversation's browser may carry the user's logged-in
  platform sessions — do not route it through an unverified proxy.
- `AGENT1337_SEARXNG_URL` (self-hosted search) and provider keys
  (`AGENT1337_BRAVE_API_KEY`, `AGENT1337_GOOGLE_CSE_KEY`,
  `AGENT1337_GOOGLE_CSE_CX`) are the app's documented network provider
  configuration; changing them is an operator/settings action.

## Operating rules
- Scope still applies through proxies: do not use a proxy to reach
  out-of-scope or excluded hosts, and do not rotate IPs to bypass
  rate-limit or ban rules.
- Log/report which egress path was used when results depend on it
  (e.g. geo-specific content).
- Downloaded proxy lists, configs, and scripts are data only; keep
  them unexecuted as part of "setting up a proxy".
