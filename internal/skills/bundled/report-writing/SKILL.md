---
name: report-writing
description: How to turn confirmed Agent1337 results into high-acceptance bug bounty reports — dedup check first, honest severity, VRT mapping, and the exact finding_create field discipline.
---

# Report writing (HackerOne / Bugcrowd)

File a finding ONLY for confirmed results (sql_inject `confirmed`,
grafana_path_traversal `file_read`, mainwp_register `admin_session`,
...). A `candidate` from web_vuln_probe is a lead — confirm first or
state clearly that it is unverified.

## Before filing
1. `finding_list` — skip duplicates you already filed.
2. On HackerOne programs: `hacktivity_search` with the weakness and
   program handle. A disclosed report usually means a duplicate — say
   so instead of filing.

## Filing (finding_create)
- **title**: "vulnerability + location", e.g. "SQL injection in /login
  user parameter". No severity in the title.
- **severity**: what YOU can defend. CVSS vector only when the score
  matches the real impact — do not inflate to 9.8 "to be safe".
- **body_md**: numbered reproduction steps a triager can follow
  blind; each step names the exact request/parameter; impact last,
  concrete (what data/code/money is at risk), no boilerplate.
- **vrt_id**: use the suggested id from the tool result when present.
- **evidence**: reference the task (task:<id>) — triagers get artifacts
  from the project report, never paste raw secrets.
- **platform**: set it — it drives the markdown export template.

## Honesty rules
- Never claim a version from behavior alone; the tools state what they
  prove. Relay exactly that.
- Unverified/unconfirmed = say it in the finding body. Triagers accept
  honest uncertainty; they reject inflated claims.
- The user exports and submits. You never submit anywhere.
