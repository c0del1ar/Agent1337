---
name: secure-coding-resources
description: Coding and secure-development reference map for Agent1337 — where to find language/framework security guidance, API references, secure code review checklists, and how to pair them with the app's file, audit, and hardening tools.
---

# Secure coding and development resources

Use this when the task mixes testing and code: fixing a confirmed bug,
reviewing source for security issues, hardening an app or config, or
building a small script while pentesting. The goal is to change code
with evidence, using local tools first and external references only to
choose the right pattern.

## Working with code in this app
- Read before editing: `list_files` (its `glob` filter narrows the
  listing) / `grep_files` / `read_file` on attached files;
  `workspace_info` for the working tree.
- Edits: `edit_file` (small precise replacement) or `write_file` —
  both are approval-gated; state what you are changing and why.
- Run the project's own checks via `shell_run` only when no native
  tool covers it, and keep commands non-destructive.
- For deployed systems: `config_audit`, `hardening_web`,
  `hardening_linux`, `hardening_windows`, `cookie_audit`,
  `email_security`, `tls_inspect` provide evidence; fix the root cause
  and re-run the check (and `finding_retest`) — do not claim a fix
  from reading a diff.

## Reference map (use web_search / browser_open to fetch)
- **General secure coding**: OWASP Cheat Sheet Series
  (cheatsheetseries.owasp.org), OWASP ASVS, OWASP Top 10 (web) and
  API Security Top 10 (API).
- **Testing guides**: OWASP Web Security Testing Guide (WSTG),
  Mobile Application Security Verification Standard + MASTG.
- **Language/framework guides**: official security docs (Node.js
  security best practices, Django security, Rails security guide,
  Laravel docs, Spring Security, Go security checks / `gosec`),
  language-specific cheat sheets from OWASP.
- **Supply chain**: OSV (via `osv_query`), GitHub Advisory Database,
  SLSA / OpenSSF Scorecard guidance, `govulncheck`/npm audit patterns.
- **Cloud / infra**: CIS Benchmarks, cloud provider well-architected
  security docs, Kubernetes Pod Security Standards, container
  hardening guides (check `config_audit` for local evidence).
- **Crypto**: NIST SP 800-57/800-131A, OWASP Cryptographic Storage
  Cheat Sheet — use `crypto_identify`/`hash_identify` to check what
  is actually in use.
- **Detection engineering**: Sigma rule repo / spec, MITRE ATT&CK
  techniques — validate with `sigma_check`, map with `mitre_map`.
- **API docs for tooling you write**: language standard library docs;
  prefer small, dependency-light scripts when a script is truly needed.

## Secure review checklist (adapt to the code in front of you)
1. Input handling: validation, output/context encoding (SQL, HTML,
   shell, LDAP, template), canonicalization/path traversal on file
   reads and uploads.
2. Authn/authz: session/token lifecycle, object-level authorization
   (IDOR), role checks server-side, password hashing (argon2/bcrypt),
   MFA and reset flows.
3. Secrets and config: no hardcoded credentials, safe defaults,
   debug/verbose errors off in prod, TLS verification enforced,
   permissive CORS/CSP gaps.
4. Dependencies: versions checked via `osv_query` / lockfile;
   transitive risk noted.
5. Files and uploads: type/size limits, storage outside webroot,
   non-executable paths.
6. Race conditions and async: TOCTOU, shared state, retries/idempotency.
7. Logging/monitoring: sensitive data kept out of logs, security
   events recorded, error responses don't leak internals.
8. Infra/deploy: headers (`hardening_web`), cookies (`cookie_audit`),
   TLS (`tls_inspect`), host baselines (`hardening_*`).

## Fix discipline
- Provide a minimal, reviewable change with a rationale tied to the
  checklist item or finding.
- Add or update a test when the project has tests; run it and report
  the actual result.
- Note residual risk and compensating controls when a full fix is out
  of scope.
- Never paste real secrets into code, comments, reports, or chat;
  reference env/secret stores.
