# 13 — Agent Modes (Permission & Autonomy Policy)

> Draft v1.0 · 2026-10-04
> Premise (owner): the agent has no mode switch — full access, ask
> before change, plan, etc. Correct: today the policy is a constant
> (shellrisk `high` asks, everything else runs). This plan makes the
> policy a user choice, per conversation.

## 1. Modes — adapted to THIS product

The app is a security toolkit, not a coding agent — so the modes are
defined by **what the agent may execute**, not by file edits:

| Mode | shell_run | native tools | Gates skipped | Use case |
|---|---|---|---|---|
| **Plan** | ❌ rejected | read-only only (`info` Risk tools, utility tools) | n/a — nothing executes | "scan nothing yet — tell me how you'd approach this target" |
| **Cautious** | ✅ but **every call asks** | medium+high ask | none | first contact with a sensitive client network |
| **Standard** (today's behavior) | low/medium auto-run, high asks | low/medium auto, high asks | none | default |
| **Full Access** | everything auto-runs | everything auto-runs | **all gates skipped** | trusted lab / CTF box / own infra |

Rules that hold in every mode:

- **Audit never turns off.** Full Access skips *asking*, never *recording* —
  every shell command and tool call still lands in the audit trail with
  its risk classification. Full Access rows are additionally marked
  `auto_approved: mode=full` so the report can show what ran unattended.
- **Cancel always works.** Stop button, task cancel — mode-independent.
- **Multi-agent inherits.** Workers run under the conversation's mode
  (a worker in Plan mode can't execute either).

## 2. Enforcement point — one choke point

`Gateway.Execute` already routes every tool call (native, agent ops,
later MCP). The mode check slots in **after schema validation, before
execution**:

```go
mode := g.modeFor(convID)          // per-conversation, default from settings
switch mode {
case ModePlan:
    if !tool.ReadOnly {            // new manifest field (see §3)
        return reject("plan mode — execution tools are off; propose a plan in chat instead")
    }
case ModeCautious:
    if tool.Kind == scanner || tool.RiskLevel >= medium || tool.Name == "shell_run" {
        return Result{Status: "pending_confirmation"}   // existing mechanism
    }
case ModeFull:
    // gates skipped; audit marks auto_approved
case ModeStandard:
    // existing gateVerdict() unchanged
}
```

`shellrisk` keeps running in every mode (classification feeds the audit
and the UI pill); in Full Access its verdict is recorded but not
enforced.

New manifest field `ReadOnly bool` on `registry.Tool` — set true for
utility tools + all `RiskInfo` read-only analyzers (file_*, *_analyze,
ioc_extract, sigma_check, …). One-time sweep of 54 manifests, mechanical.

## 3. Where the mode lives

- **Per conversation**, default from global Settings (default: Standard).
- UI: a small mode selector on the composer (dropdown/pill: Plan ·
  Cautious · Standard · Full), visible while a turn runs; switching
  mid-turn applies to the NEXT tool call (turns read the mode at each
  Execute — no snapshot at turn start, so "switch to Full mid-scan"
  works without restarting the turn).
- Switching to Full Access requires a one-time confirm dialog (scary
  copy: "the agent can run anything, including destructive commands,
  without asking"), and the composer shows a persistent red
  **FULL ACCESS** pill while active — no silent yolo.
- The **model is told** the active mode in its context header
  (BuildContext already injects conversation metadata): "Current mode:
  plan — you cannot execute tools; propose your approach and wait for
  the user to switch modes." This is what makes Plan mode *agentic*
  instead of just broken: the model plans deliberately instead of
  stumbling into rejections.
- Mode changes audit-recorded (`mode.change`), so the report can show
  "steps 1–4 ran Standard, 5–12 under Full Access".

## 4. UI work

1. Mode selector on composer (4 items + short hint line each).
2. Gate inbox (existing TaskSidebar approval UI) already handles the
   Cautious/Standard ask flows — no change.
3. Plan-mode banner: "Plan mode — the agent will not execute anything"
   while active.
4. Full Access: red pill + confirm dialog + warning in exported report.

## 5. Other real gaps found while auditing (ranked, separate work)

| # | Gap | Today | Fix sketch | Size |
|---|---|---|---|---|
| 1 | **Parallel tool calls** | 1 per step; extras rejected with a note | execute `n` calls concurrently (bounded 4), collect in order, feed all results to next iteration | M |
| 2 | **Message queueing** | second message while turn runs → `ErrTurnInProgress` hard error | queue the text, auto-send on turn end (with a UI "queued" chip) | S |
| 3 | **Context compaction** | oldest messages silently truncated by char budget | summarize dropped history (one cheap LLM call) when budget would cut >30% — "compacted: summary of N earlier messages" | M |
| 4 | **Vision input** | text-only; web_crawl can screenshot but the model never sees images | attach screenshot → vision message part (provider-dependent) | M |
| 5 | **Slash commands / quick actions** | none | `/scan <cidr>`, `/report`, `/cancel` as composer sugar | S |
| 6 | **Per-tool deny lists** | none (native-first only) | policy regex list, enforced in `Execute` + filtered from the model's manifest, audited as `policy.deny` — settings `tools.deny` | S |

Settled on 2026-10-04: rows **1 (parallel tool calls)**, **2
(message queueing)**, **3 (context compaction)**, **4 (vision
input)** and **5 (slash commands / quick actions)** are
shipped. Parallel calls live in
`runToolCalls` in
`internal/agent/loop.go` — one assistant message carries every call of
the step, they run in waves of `MaxParallelToolCalls` (4) and results
are written back by index so tool messages keep the order the model
sent them. The queue lives in `internal/agent/queue.go` (drained FIFO by
whoever holds the turn lock); the commands in
`frontend/src/lib/slashCommands.ts`. Compaction lives in
`internal/agent/compaction.go`: when the budget would drop more than
30% of the history, the dropped prefix (store-row atomic, so tool
results never orphan) is summarized with one cheap LLM call and the
summary is injected by `BuildContext` OUTSIDE the history budget —
incremental via `covered_until` in the `compaction` table
(migration 0006), so nothing is re-summarized and nothing is lost even
when the transcript cap leaves a tail behind. Row **6 (per-tool deny
lists)** shipped the same day: patterns (regex, one per line) live in
setting `tools.deny`, are enforced in `Gateway.Execute` before the mode
check (no mode, including full access, bypasses them — audit event
`policy.deny`) and filtered out of the model's manifest by
`Runtime.turnToolsFiltered` (`internal/agent/runtime.go`); the list is
edited in Settings and validated before saving
(`ToolDenySet` in `app.go`). Vision input shipped too:
attachments of kind `image` (Composer image button, ≤10 MB,
png/jpeg/webp/gif) are base64-encoded into the CURRENT turn's user
message as an OpenAI content-array part (`llm.Message.Images` +
custom `MarshalJSON` in `internal/llm/types.go`, `BuildContext` in
`internal/agent/context.go`). Images are turn-scoped: history replay
sends text only, so a 5 MB screenshot cannot silently re-enter every
later request — re-attach if the model needs to see it again.

Not missing (verified): iteration cap + Continue, Stop/cancel, task
cards + live progress, multi-agent workers with per-agent cancel,
native-first shell redirection, audit + risk gate machinery, gateway
native-first bypass toggle.

## 6. Implementation slices

| # | Slice | Done when |
|---|---|---|
| 1 | `ReadOnly` manifest sweep + gateway mode choke point + `modeFor` (settings + per-conv override) | Plan mode rejects execution tools; Standard behaves exactly as today |
| 2 | Composer mode selector + Full Access confirm/pill + `mode.change` audit | all four modes switchable mid-conversation from the UI |
| 3 | Model-side awareness (BuildContext mode header) + multi-agent inheritance | Plan mode produces a deliberate plan, not rejections |
| 4 | (separate follow-ups) parallel calls, queueing, compaction | each with its own tests |

## 7. Decisions

| # | Decision | Reason |
|---|---|---|
| P1 | Mode = per conversation, default global | one scan on a client network shouldn't flip the default for everything |
| P2 | Full Access = gates skipped, audit kept | asking "are you sure" per call defeats the mode; silence without audit would be unforgivable |
| P3 | Mode read per-Execute, not per-turn | mid-turn switching without restart |
| P4 | Plan mode = tool filtering + model awareness | a plan mode the model doesn't know about just produces error spam |
| P5 | Workers inherit conversation mode | no side door through agent_spawn |

## 8. Open questions (owner)

1. Default mode for new conversations — Standard? (Recommended.)
2. Should Cautious also ask for **low**-risk shell (truly everything
   asks), or only medium+? (Recommended: medium+ — low is `ls`, `cat`.)
3. Full Access memory: remember per-workspace "I was warned", or
   confirm every session? (Recommended: confirm every session.)
