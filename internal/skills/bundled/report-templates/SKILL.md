---
name: report-templates
description: Platform-specific report templates and field discipline — HackerOne (VRT, severity, triage expectations), Bugcrowd (VRT, template shape), client/penetration-test deliverables (exec summary, methodology, remediation matrix), plus export mapping to the app's report panel.
---

# Report templates (per platform)

Companion to `report-writing` (which owns the honesty/confirmation
discipline). This skill owns the **shape**: what each platform's
fields expect, section order, and what triagers reward or reject.
All of these render through `finding_create` / `finding_update` and
the user exports from the Reports panel.

## HackerOne

VRT (Vulnerability Rating Taxonomy) — pick the most specific leaf:
- `server_security_misconfiguration.misconfigured_dns.subdomain_takeover`
- `broken_access_control.idor`
- `information_disclosure.token_leakage`
- `cross_site_scripting.stored`, `xss.reflected`, `xss.dom`
- `sql_injection.error_based` / `.blind`
- `insecure_data_storage`, `business_logic.*` when nothing technical fits.
Use the suggested `vrt_id` from the tool result when present — the
app's confirm tools emit the right leaf.

Field-by-field:
- **title**: `<vuln> in <location>` — "IDOR on /api/v1/invoices
  exposes other tenants' documents". No severity, no CVE in title.
- **severity**: your defensible CVSS only; H1 triagers override.
- **body_md** structure (H1 triage reads top-down fast):
  1. `## Summary` — 2 sentences: what, where, impact ceiling.
  2. `## Steps to Reproduce` — numbered, each step one request
     (method, path, param highlighted). Include the exact cURL or
     the task reference (task:<id>), never unauthenticated
     screenshots alone.
  3. `## Impact` — concrete ceiling: what data/actions, which users.
     Tie to the program's assets.
  4. `## Supporting Material` — artifacts by task reference, PoC
     code fenced, redacted secrets.
  5. `## Remediation` — 1-3 bullets, specific (config key, code
     check), not "validate input".
- **Disclosed-report awareness**: `hacktivity_search` first; reference
  the closest disclosed report if it helps ("similar to <handle>
  report #X but affects <other endpoint>").

## Bugcrowd

VRT (Bugcrowd's taxonomy) differs from H1 — map carefully:
- `Server Security Misconfiguration > Subdomain Takeover`
- `Broken Access Control > IDOR` / `> Missing Function Level Access Control`
- `Sensitive Data Exposure > Token Leakage` / `> PII Exposure`
- `Cross-Site Scripting (XSS) > Stored/Reflected/DOM-Based`
- `SQL Injection`
- Priority is P1–P5 (P1 critical), set from the matrix, not vibes.

Template shape Bugcrowd triage likes:
- Title same discipline as H1.
- `### Asset` (exact in-scope asset from the program)
- `### Description` — vuln class + why it works (1 paragraph).
- `### Steps to Reproduce` — numbered with full requests.
- `### Proof of Concept` — response excerpt + artifact refs.
- `### Impact` — exploitability narrative + worst case.
- `### Remediation` — fix bullets.
- **Rewards**: check the program's brief tiers before stating an
  expected reward in comments; never argue severity in public
  comments — use disclosure/reopen flows.

## Client pentest deliverable (PDF/markdown export)

Section order the client's CISO expects:
1. **Executive Summary** — half a page, zero jargon: what was tested,
   the 3 things that matter, overall posture verdict. Numbers lie
   less than adjectives; say "2 critical, 4 high" not "poor hygiene".
2. **Scope & Methodology** — targets, dates, tools, limitations
   (auth level, timebox). Reference the app's tool categories rather
   than dumping tool lists.
3. **Findings** — per finding:
   - Title + severity (CVSS vector in parens) + asset
   - Description (what/why)
   - Evidence (steps + redacted excerpts, task refs)
   - Impact (business language first, technical second)
   - Remediation (do this, then this, then verify with <retest>)
   - Status tracking: remediation_md field per finding keeps the
     conversation going across `finding_update` calls.
4. **Remediation Matrix** — table: finding → severity → fix → owner
   → verified? (from `finding_retest` results).
5. **Appendix** — full evidence, scan stats, wordlists used, cleaned
   tool outputs.

Language rules for client reports: impact in business terms ("any
authenticated customer can read other customers' invoices — privacy
exposure and potential regulatory trigger"), not exploitation slang.
No "attacker could" chains longer than 2 hops — show or cut.

## Export mapping (app mechanics)
- `platform` field on the finding drives the markdown export template
  (H1/BC/client). Set it at `finding_create` time, not later.
- `evidence` references task ids (`task:<id>`) — the export pulls the
  project report artifacts; do not paste raw tool output into body_md
  when a task reference works.
- `remediation_md` holds the fix text; update it with
  `finding_update` after the user fixes and `finding_retest`
  verifies — the matrix in section 4 builds from these.
- `vrt_id` only for H1/BC; client findings use CWE (`cwe` field)
  + CVSS (`cvss_vector`).
- `severity` values are the app's scale; when a platform needs
  P1–P5 or Critical/High/Medium/Low words, the export template maps
  them — do not double-write severity in the title.

## Triage-rejection patterns (avoid these)
- Repro that needs "we emailed the target an attachment" without the
  attachment flow described (triage can't verify = reject).
- Impact stated as "could lead to full account takeover" with no
  intermediate step shown. Show hop 1 and hop 2.
- Mixed findings: one IDOR + one XSS in one report → split; each
  gets its own repro and fix.
- Out-of-scope asset in the evidence chain (screenshot of a target
  from another program) — instant credibility loss.
- "Automated scanner says" as the only evidence — attach the
  confirming request/response.
