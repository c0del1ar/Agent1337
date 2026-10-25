---
name: recon-methodology
description: Bug bounty recon playbook for Agent1337 — how to chain the built-in tools from a bare domain to high-signal attack surface, what to run per phase, and when to stop.
---

# Recon methodology (Agent1337 toolchain)

Goal: turn one in-scope root domain into a shortlist of high-signal
targets worth manual attention. Follow phases in order; write the plan
with todo_write first (rule 13).

## Phase 1 — surface expansion
1. `cert_transparency` on the root domain → subdomains from CT logs.
2. `dns_enum` for common names; `dns_records` on interesting hits.
3. `subdomain_takeover` on everything discovered — every `candidate`
   or `dangling` row is a potential P2+ finding; verify CNAME + service
   fingerprint before claiming, and file via finding_create (VRT:
   server_security_misconfiguration.misconfigured_dns.subdomain_takeover).

## Phase 2 — liveness and shape
4. `http_probe` on the live set (chain via task:<id> from step 1-2
   results). Note status, tech, security headers.
5. `wayback_urls` on the root — historical URLs reveal old apps,
   forgotten endpoints, and parameter names worth testing.

## Phase 3 — depth on the best candidates
6. Pick 3-5 hosts with interesting tech/status (admin panels, APIs,
   dev/staging names). Run `web_fuzz` for hidden paths, then
   `web_vuln_probe` on what responds. Candidates feed the gated
   confirmation tools via task:<id>.
7. JavaScript-heavy apps: `js_analyze` on bundles → endpoints, internal
   hosts, exposed secrets, sourcemaps.
8. APIs: `param_mine` on endpoints with few visible parameters;
   `graphql_probe` on GraphQL endpoints.

## Rules
- Stay inside scope (rule 9 / SCOPE GUARD block when present).
- Prefer breadth first, depth second — never exhaust one host while
  the surface is unmapped.
- Every confirmed result worth reporting → finding_create before
  moving on. Candidates are leads, not findings.
- Stop when a full pass produces no new unique surface; report the
  summary with counts and the artifact locations.
