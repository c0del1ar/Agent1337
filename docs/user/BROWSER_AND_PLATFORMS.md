# Browser sessions and platform interaction

Agent1337 can drive an app-managed browser for authorized engagement work
and platform interaction. Browser behavior is documented in
[ADR 0004](../adr/0004-user-session-browser-and-platform-submission.md) and
[ADR 0005](../adr/0005-multi-family-browser-drivers.md), with the session
registry contract in
[../../DESIGN/TOOLS.md](../../DESIGN/TOOLS.md) §9.

## Browser families and detection

- **Chromium family** — Chrome, Chromium, Brave, Edge, Vivaldi; driven via
  CDP (go-rod).
- **Firefox family** — Firefox, LibreWolf, Waterfox, Zen, Floorp; driven via
  WebDriver BiDi.
- Browsers are detected from installed binaries (PATH, per-OS install
  locations, and Playwright cache). **The app never downloads a browser.**
- In **Settings → Bug Hunting Platform**, the browser selector supports
  `auto` (prefers the OS default browser when it is a supported family, then
  family order) or a pinned path. Headless mode can be enabled in settings.
  Switching browser/headless closes open sessions.

## Platform login sessions

1. Open **Settings → Bug Hunting Platform** (platform sessions section).
2. Click **Login** for HackerOne or Bugcrowd. A visible login window opens
   using the app's persistent profile.
3. Type your credentials there — credentials never enter Agent1337, chat,
   model context, or the audit log.
4. Click **Done**. Session cookies stay in the browser profile and are used
   by the agent's `browser_*` tools; cookie values are never read, logged, or
   audited by the app.
5. **Logout** deletes that platform's cookies from the app profile.

Profile behavior:

- Persistent profiles live at `<workspace>/browser-profile/<family>/` (mode
  `0700`) and hold platform login cookies on disk.
- Profiles are per family because cookie stores are incompatible: a login made
  in the Chromium-family window is only available to Chromium-family sessions,
  and likewise for Firefox-family.
- Cookies persist on disk in the browser profile; do not assume the app
  encrypts them. Treat the workspace/profile directory as sensitive local
  data.
- Private sessions use a temporary private browser profile that is discarded
  when the session closes.

## Agent browser tools

The `browser_*` tool family provides:

- `browser_open` — open the app-managed browser session for the conversation
  (optionally using a project's cookie auth profile).
- `browser_navigate` — navigate the session tab.
- `browser_snapshot` — return a bounded role/name tree with stable snapshot
  refs (`eN`); refs are valid only against the DOM that issued them. If the
  page changes, the correct recovery is to re-snapshot, not guess a selector.
- `browser_click` / `browser_type` — state-changing actions; classified high
  risk and parked for approval except in Full Access mode. A click on a
  logged-in platform account can publish a report, so review these carefully.
- `browser_screenshot` — bounded screenshot evidence (written with `0600`
  permissions).
- `browser_close` — close the session.

Session behavior:

- Sessions are memory-only with an idle TTL (default 15 minutes, maximum 2
  hours; setting `browser.idle_timeout_min`). A restart, idle expiry, or
  browser/headless change kills the session; the next call fails honestly
  with “call browser_open first.” Logins persist in the profile directory.
- Browser windows are visible by default; `browser.headless` can hide them.
- Platform URLs are plain string parameters by design: the platform is the
  venue, not program scope. Scope discipline for targets still comes from the
  engagement brief and project Authorized Scope.
- Browser actions remain gateway-gated and audited; login-window actions are
  recorded as bridge-level user actions (`browser.login_start`, `login_done`,
  `logout`) with the platform ID only.

## Platform submission workflow

There are no hardcoded per-platform form flows. Use the browser tools plus
project findings and platform-reporting skill for snapshot-driven interaction.
Export a finding to HackerOne/Bugcrowd/generic Markdown from the Findings
panel, or draft in the platform UI with gated `browser_click`/`browser_type`
actions you approve one by one. See
[FINDINGS_EVIDENCE_REPORTS.md](FINDINGS_EVIDENCE_REPORTS.md).

## `web_crawl` vs agent browser

`web_crawl` uses its own headless Chromium (CDP-only) and is not the same as
the persistent agent browser session. It stays CDP-only because the driver
does not support Firefox; if only a Firefox-family browser is installed,
`web_crawl` fails honestly. See [../BUILDING.md](../BUILDING.md) §6 for browser
discovery and sandbox notes.
