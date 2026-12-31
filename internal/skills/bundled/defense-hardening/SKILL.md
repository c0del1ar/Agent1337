---
name: defense-hardening
description: Defensive counterpart to the pentest playbook — turning confirmed findings into hardening baselines, detection rules, compliance evidence, incident/IOC triage, and verified retests using Agent1337's blue-team tools.
---

# Defense and hardening (blue side)

Use this for the "vice versa" work: after a pentest, during hardening
or compliance tasks, and when triaging artifacts for indicators. Load
`pentest-playbook` or `scope-discipline` when the task crosses back
into offensive verification. Every recommendation must cite the
finding or artifact that motivated it — no generic checklist filler.

## When to use
- The user asks to harden a host or web deployment, produce a
  compliance report, build detections, or verify a fix.
- A finding is confirmed and needs remediation plus a retest.
- An artifact (pcap, sample, log, binary) needs triage and IOC
  extraction.

## Phase 1 — establish the baseline
1. `asset_list` / `workspace_info` for the environment inventory.
2. `finding_list` for open confirmed findings; `finding_retest` on
   each item you intend to close. A fix is verified by retest, not by
   reading a config diff.
3. Read the code/config samples locally with `read_file`, `grep_files`,
   `list_files` before running any hardening check that touches a host.

## Phase 2 — hardening checks (read-only first)
- Host baselines: `hardening_linux`, `hardening_windows`.
  These report posture (services, permissions, auth settings, SMB
  signing, NTLM, PowerShell logging, update service state, schedulers,
  unquoted paths, AlwaysInstallElevated). Treat every output as
  evidence for the user; do not change host state from a check tool.
- Web deployment: `hardening_web` (headers, TLS, cookie flags, CORS,
  CSP, framework debug exposure). Pair with `cookie_audit`,
  `email_security`, `tls_inspect`.
- Sample/config audit: `config_audit` on supplied configuration
  (mobile manifests, service configs, cloud policies) and
  `metadata_extract` for embedded deployment metadata.
- `compliance_report` when the engagement maps to a framework; feed
  it the evidence ids and findings rather than re-deriving controls.

## Phase 3 — detections and telemetry
1. `sigma_check` to validate generated Sigma rules; `detection_payloads`
   to sanity-check that a detection catches the intended technique.
2. `mitre_map` maps findings and detections to ATT&CK technique ids —
   keep ids consistent with `pentest-playbook` output.
3. `ioc_extract` from pcaps, logs, or text artifacts; `pcap_summary`
   for traffic context; `log_analyze` for log signals;
   `blocklist_check` to see whether observed indicators already appear
   in public blocklists.
4. `yara_lite` / `sigma_check` on samples; `crypto_identify`,
   `entropy_scan`, `strings_extract` when triaging unknown binaries.
   Use `credential_exposed` and `cred_dump_inventory` defensively to
   inventory exposed secrets and plan rotation.

## Phase 4 — remediation guidance
For each confirmed finding, record the remediation in the finding with
`finding_update` (the user exports the final report from the Reports
panel — the agent does not submit it):
- What changed and where (specific config key, code path, or file).
- Why it closes the root cause, not just the symptom.
- Residual risk and any compensating control.
- Retest command/tool to confirm the fix; run `finding_retest` after
  the user applies it.
Use `todo_write` to track remediation items per finding.

## Phase 5 — incident/IOC triage flow
1. Preserve the artifact (do not mutate the sample); note its hash via
   `hash_identify`/`hash_lookup`.
2. Extract indicators (`ioc_extract`), map technique (`mitre_map`),
   check reputation (`blocklist_check`, `greynoise_community`,
   `urlscan_search`, `shodan_internetdb`) within scope.
3. Summarize lateral-risk exposure and detection coverage gaps; only
   then recommend containment. Containment is the user's action — the
   agent does not stop services or block hosts unless explicitly asked.
4. File an incident-style finding with evidence task ids and an
   honest confidence label (confirmed vs suspected indicator).

## Defense discipline
- Read-only by default. Host-mutating tools (`write_file`, `edit_file`,
  `shell_run`, `rce_exec`) only on explicit user direction;
  state the change and keep it reversible.
- Never claim a control is enforced because a config says so; cite
  the check result or retest that demonstrated it.
- Do not copy secrets into reports; reference artifact/audit ids and
  redact (`redact` param / `secret_redaction` behavior).
- Check scope before any reputation or blocklist lookup that queries
  external services on host names or IPs.
- End with a short remediation matrix: finding → fix → evidence →
  verified? Keep unverified status visible.
