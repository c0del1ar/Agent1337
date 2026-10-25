---
name: authenticated-testing
description: Using Agent1337 auth profiles safely — when to replay a session, how to verify it, what the approval gates mean, and how to avoid testing out-of-role.
---

# Authenticated testing (auth profiles)

Most bounty-worthy bugs live behind login. Agent1337 replays a session
via the project's auth profiles (Settings → project Scope panel → Auth
profiles) — the model only ever sees the alias.

## When to use
- The user provides an auth profile alias (or the conversation
  established one) AND the target area is in scope.
- Add `auth_profile: "<alias>"` to http_probe, web_fuzz, web_crawl,
  web_vuln_probe, param_mine, or graphql_probe.

## Rules
- Authenticated calls park for user approval (RiskHigh) even in full
  mode unless the user disabled gates — that is expected; say so
  instead of retrying.
- Verify the session works before deep testing: one cheap call
  (http_probe on a login-gated URL with the profile) — a 200 where
  anonymous got 401 proves the session.
- Test the boundary between roles, not just the logged-in view: compare
  an authenticated response with the anonymous one (run the probe
  twice, with and without auth_profile) — access-control gaps show up
  as the difference.
- Never ask the user to paste session values into chat. Profiles are
  managed in the Scope panel; the value never reaches you by design.
- If a recovered task fails with "auth profile not available", tell the
  user to re-run it — the session is intentionally not persisted.
