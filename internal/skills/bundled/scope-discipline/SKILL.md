---
name: scope-discipline
description: Scope compliance for bug bounty engagements — read the SCOPE GUARD block, treat rejections as final, handle exclusions, and never probe around the allowlist.
---

# Scope discipline

A banned account is worth more than any finding. Scope compliance is
not negotiable and outranks every other rule in this list.

## Reading scope
- If a **SCOPE GUARD** block is present in context, it is the single
  source of truth: only targets listed there (minus EXCLUDED entries)
  may be touched. Exclusions always win.
- No block + no scope discussion = ask the user which program and
  scope applies before scanning anything external.

## When the gateway rejects a target (out of scope)
1. The rejection is FINAL. Never retry the same target, never try
   spelling variants, subdomain guesses, or alternate ports of an
   out-of-scope host — that is probing around the allowlist.
2. Use ask_user with concrete options: "drop this target", "you widen
   the scope in Settings", or "switch to an in-scope target".
3. Never treat an out-of-scope result as partial data to keep using.

## Chaining caution
- task:<id> chaining can pull out-of-scope hosts into a later call if
  earlier discovery touched shared infrastructure. Prefer chaining
  from tasks whose targets you verified are in scope; when unsure,
  list the chained targets first and check them against the scope
  block before launching the next tool.
