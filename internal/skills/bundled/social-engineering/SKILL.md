---
name: social-engineering
description: Social-engineering playbook for authorized engagements — OSINT-to-pretext pipeline, phishing/vishing/smishing template structures, lures (email, webhook, QR, USB), credential-capture and callback workflows with the app's tools, and measurement (click/credential rates) without harming third parties outside the engagement.
---

# Social-engineering playbook

Use for authorized SE engagements (phish simulations, red-team
pretexts, awareness campaigns). The engagement's target list, domain,
and success criteria come from the user; this skill supplies the
structure, the templates, and the tooling chain.

## Pipeline (OSINT → pretext → lure → measure → report)

### 1. Build the target profile
- Org chart and faces: `web_search` (`person`, `linkedin`, `social`
  presets), `browser_open` + `browser_snapshot` on the company team
  page, `username_profile`/`github_profile` for technical staff.
- Emails: `email_osint` per address (provider class, MX, Gravatar);
  pattern inference from known pairs (`first.last@`, `f.last@`) —
  verify 2-3 patterns before mass-assuming.
- Phones: `phone_intel` classifies numbers offline (mobile vs fixed —
  matters for vishing lists and timezones).
- Tech context for the lure: `http_probe`/`web_crawl` on the org's
  in-scope assets — SSO vendor (Okta/Entra/ADFS login page look),
  mail platform (O365 vs Gmail vs Exchange — affects link behavior),
  helpdesk portal (tickets make great pretexts).
- Internal vocabulary: job posts, docs, pastebin leaks, `wayback_urls`
  on old pages — product codenames and tool names make pretexts land.

### 2. Design the pretext (the story that survives scrutiny)
Pick the pretext class that matches the target's day job:
| Class | Example | Best against |
|---|---|---|
| Authority | IT security: "unusual sign-in, verify your session" | everyone, esp. after a real incident in the news |
| Urgency/deadline | "invoice overdue — review the attached remittance" | finance/AP |
| Helpdesk flow | "ticket #4521 auto-closure — confirm identity" | support-heavy orgs |
| Curiosity | "layoff list", "bonus memo", "restructure" | general staff |
| Vendor familiarity | invoice from a real supplier with a changed bank (BEC) | finance, procurement |
| Technical trust | "pipeline failing, re-auth the runner" | devops/engineering |
| Physical drop | USB labeled "payroll Q3" in the parking lot (plant only with the user's sign-off) | offices |

Rules that make pretexts survive reply:
- One ask, one link or one attachment — two asks halve click rates.
- Match the org's real formatting (pull the real IT banner text via
  `browser_snapshot`, mirror the real sender display names).
- Reply-to that differs from From is a common tell — keep them
  consistent unless the story needs otherwise.
- Time the send to the timezone (`ip_geo`/`phone_intel` for region
  hints) and workday: Tuesday–Thursday 8–11am local outperforms
  Fridays.

### 3. Build the lure (structures, not one-off strings)
- **Phishing email structure**: subject (≤8 words, matches pretext) →
  first line establishes context ("Regarding ticket #…") → one
  action + one link/button → signature block matching IT/vendor →
  landing page that mirrors the real SSO page (grab the real page's
  text via `browser_snapshot` to mirror wording).
- **Smishing**: ≤160 chars, short link, urgency ("Your package is
  held — pay customs: <url>"). SMS-safe encoding: plain ASCII.
- **Vishing script**: opener (who, why now) → verification request
  (ask the target to "confirm" details — never you supplying them
  first) → escalation (transfer to "supervisor") → objection
  handling (stock answers for "how do I know you're real?", "call
  you back", "I'll ask IT").
- **QR lures**: encode the URL with `shell_run` (`qrencode -o qr.png`), embed in a PDF ("scan to view benefits changes").
  Track the QR host separately to attribute scans vs clicks.
- **USB drops**: only as a sanctioned red-team prop with the user's
  written sign-off; report format = "plugged in: yes/no", never
  payload execution by the operator.
- **Webhook/callback lures** (technical targets): a plausible
  `webhook.site`-style callback or a listener: `listener_control`
  (start an HTTP listener) receives credential POSTs or callback
  hits; `list_results` reads them. `beacon_simulate` is simulation-
  only (fetch markers, not real implants) — do not misrepresent it
  as a working implant in reports.

### 4. Infrastructure (what the engagement runs)
- Landing/capture pages: user-provided hosting or `listener_control`
  HTTP listener for capture-only tests. Log minimal fields (timestamp,
  UA, creds only when the engagement defines credential capture —
  store hashed or masked when awareness-testing).
- Sending: the user's own mail relay/SMS gateway (the app sends no
  mail). Keep send logs (message-id, timestamp) for the report and
  for shutting down false "real phish" escalations.
- Tracking: per-target unique link (`?u=<id>`), redirect through a
  tracking host that records click → landing → submit. Any shortener
  works via `shell_run curl` against its API.
- OPSEC for the operator: don't cross-contaminate engagement infra
  with personal accounts; screenshot everything at click-time (pages
  die) — `browser_screenshot` for evidence.

### 5. Measure and report
- Metrics the report needs: sent/delivered, opened (if pixel),
  clicked, credential-submitted (or form-filled), reported-to-IT,
  time-to-first-click, per-department breakdown.
- `finding_create` per material weakness (e.g. "IT helpdesk
  disclosed employee status over phone with no verification",
  "SSO landing page indistinguishable — no MFA number matching"),
  severity grounded in the engagement's agreed risk scale.
- Positive findings matter: "3 employees reported the phish within
  10 minutes" goes in the report; awareness campaigns live on
  measured improvement, not failure counts.
- Retest: re-run the same pretexts post-training and diff —
  `finding_retest` tracks closure like any finding.

## Template skeletons (fill per engagement)
- **Credential phish (SSO)**: subject "Action required: confirm your
  <Okta/Entra> session" / body 4 lines / button text "Review sign-in"
  / landing mirrors real SSO (wording from `browser_snapshot`) /
  post-submit redirect to the real site (no error page).
- **BEC invoice**: thread hijack style (Re: real subject from OSINT),
  "updated banking details" + PDF, urgency via end-of-day deadline;
  success metric is reply or payment-flow entry, never clicks.
- **Smishing (IT)**: "IT: your mailbox is full. Verify:
  <link>". Keep one link, one domain.
- **Vishing (helpdesk)**: opener → ask target to confirm employee ID
  → "system shows MFA locked" → ask to read the code from the
  authenticator app (the actual SE prize in MFA orgs) → close within
  90 seconds.
- **Callback phishing (Bazar-style)**: PDF receipt + phone number,
  no link (defeats link scanners); the "callback" lands on the
  engagement's controlled number.

## Hard boundaries of this playbook
- Target list = the engagement's list. A person who replies "wrong
  number/company" is out — no second pretext to the same person.
- Criminal-impersonation pretexts (police, bank fraud departments,
  government benefits) are avoided even when technically effective;
  authority pretexts stay inside the company's own roles.
- Harvested real credentials are reported to the user for rotation
  and are not used to go deeper unless the engagement scope says so.
- Third-party bystanders (the org's real customers/suppliers) are not
  targets; BEC templates test internal finance flows, not real
  supplier payments.
- Evidence lives in the engagement workspace; never ship captured
  creds off the operator's machine.
