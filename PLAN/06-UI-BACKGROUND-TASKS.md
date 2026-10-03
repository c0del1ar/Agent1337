# PLAN/06 — UI design for background work: tasks, multi-agent, workers

Companion to `PLAN/05-UI-DESIGN.md`. That document defines the shell, chat,
task list, and the visual language. This one answers a narrower question that
§4.4 left open:

> When the backend fans one request out into many concurrent things — queued
> tasks, gate approvals, orchestrator/worker multi-agent runs — what does the
> user actually see, and what is the interface allowed to claim?

Everything here is derived from the code as it exists on `main` at commit
`8f53369`. Where a rule depends on a backend behaviour, the behaviour is named
and cited so the claim can be re-checked when it moves.

---

## 0. The constraint that shapes everything else

**The generic agent loop is sequential and blocking.**
`internal/agent/loop.go` runs one tool call per iteration, then calls
`r.gw.TaskSummary(ctx, res.TaskID)` and waits for that task to reach a terminal
state before the next iteration begins. The model chooses its next tool only
after reading the previous task's summary.

Consequence: in a plain chat turn, **at most one task is running at a time**.
There is no such thing as "step 3 of a plan, queued", because the loop cannot
know what step 3 is until step 2 has reported back.

Concurrency in this codebase comes from somewhere else, and the UI has to
represent each source honestly:

| Source of concurrency | Where it lives | Real fan-out |
| --- | --- | --- |
| Chat turn tool calls | `internal/agent/loop.go` | 1 at a time, sequential |
| Gate approvals | `taskmgr` `pending_confirmation` | several pending at once |
| Orchestrator / workers | multi-agent runtime | N workers, concurrent |
| Direct tool use (UI-initiated) | `taskmgr` | user-triggered, several at once |

A UI that draws all four with one "pending step" row is lying about three of
them. The rule that follows is §2.

---

## 1. What already exists (do not rebuild this)

The data every view below needs is already on the frontend. This is the single
most important fact for scope: **§3–§7 are presentation, not plumbing.**

- `frontend/src/stores/taskStore.ts` — `tasks: Record<string, TaskDTO>` keyed by
  task ID, plus `order`, `activity`, `liveLogs`. Mutations: `hydrate`,
  `applyCreated`, `applyStatus`, `applyProgress`, `applyCounters`, `applyLog`,
  `applyGateDecision`, `applyRecovered`.
- `TaskDTO` carries `conversationId`, `status`, `tool`, `params`, `createdAt`,
  `failReason`, `gateReason`, `gateDecision`, `done`, `total`, `counters`.
  Populated from `internal/taskmgr/task.go` `DTO`; the JSON tag is
  `conversationId,omitempty`, and `frontend/wailsjs/go/models.ts` matches.
- `frontend/src/stores/chatStore.ts` — `activeConvId`, `messages`, `streaming`,
  `onOpenTask`.
- `frontend/src/lib/wails.ts` — the single Wails import point. Owns the event
  names and the `TaskStatus` union.

**Live updates are already wired.** `frontend/src/App.tsx` (lines ~62–85) binds
every event in the contract below, and `onOpenTask` is wired to the detail
drawer at ~107–109.

| Event | Payload (from `lib/wails.ts`) | Feeds |
| --- | --- | --- |
| `task:created` | `TaskDTO` | new task appears |
| `task:status` | `TaskStatusEvent` | any status transition |
| `task:progress` | `{taskId, done, total, counters}` | progress rows |
| `task:counters` | counters | rate/live readouts |
| `task:log` | `TaskLogEvent` | live log pane |
| `task:gate_decision` | decision | approval chip resolves |
| `workspace:recovered` | tasks rehydrated after restart | crash recovery |
| `chat:delta` / `chat:done` | streaming assistant text | thinking indicator |
| `agent:update` | orchestrator/worker state | §6 |

---

## 2. The honesty rule

> **A row in the UI must correspond to a task that exists. No speculative rows.**

`PLAN/05` §4.4 already says this — *"based on real tasks (not AI text): each
line = a task ID"* — and the blocking loop in §0 makes it enforceable rather
than merely preferred. Anything that does not correspond to a real task ID is
either an AI-authored plan string (forbidden) or a UI affordance that must be
visually and structurally distinct from a task (allowed, if labelled).

Consequences in practice:

- **No ghost "pending step" rows.** A three-step plan cannot be drawn before
  step 2 is chosen.
- **Silence is a state.** Between one task terminating and the next tool call
  being issued, there is a real gap with no running task. The UI shows a
  thinking indicator (assistant is deciding), never a fake queued step.
- **Plan text, if ever shown, is not a checklist.** If a plan summary is
  surfaced at all, it renders as prose or as a separate "plan" affordance with
  its own shape — never in the same list as task rows, because the user cannot
  tell a guess from a fact otherwise.

---

## 3. Step indicator (the §4.4 checklist)

Derived from real tasks in the active conversation. Renders one row per task,
oldest first, capped at 12.

Each row carries **three** channels, never colour alone (`PLAN/05` §6):

1. **Icon** — `✓` completed, `✓` completed-with-errors, `⟳` running/queued,
   `⚠` pending approval, `✗` failed, `⊘` canceled.
2. **Tool display name** — reusing `toolDisplayName` from `TaskCard.tsx`.
3. **Progress or status text** — `done/total` from the `task:progress` event
   when the task is running; otherwise the status label, or `failReason` /
   `gateReason` where one exists.

Whole row is a `<button>` that calls `onOpenTask(taskId)`. `aria-label` reads
`"<tool>, <status>"` so a screen reader announces the state, not just the name.

**Hiding rule.** The block renders only when a step is unfinished or the stream
is still active. A finished one-tool conversation gets no "Steps" panel — a
permanent empty panel is clutter, not information.

**Truncation is labelled in task terms.** Beyond 12 rows the oldest are hidden
behind a `+N task sebelumnya` row that is *not* clickable, so it can never be
mistaken for a step.

### Known gap

This component is written but **not verified**. `frontend/` has no test runner
at all, so the derivation logic is currently unproven. `deriveSteps` was
deliberately extracted as a pure function so a harness can cover it without a
DOM. See §9.

---

## 4. Task list and detail drawer

Already built (`TaskCard.tsx`, `statusPillClass`, `statusLabel`,
`toolDisplayName`, `paramSummary`, `counterRow`). The rule this document adds:

**Status vocabulary is closed and shared.** `statusLabel` and
`statusPillClass` are the single mapping from `TaskStatus` to user-visible
text and colour. The step indicator imports them rather than re-deriving, so a
status can never read differently in two places.

The eight states and what each must convey:

| Status | Meaning to the user | Required detail shown |
| --- | --- | --- |
| `pending_confirmation` | waiting on a human | what is being proposed and what approving does |
| `queued` | accepted, not started | position if ordering matters |
| `running` | executing | live progress |
| `canceling` | cancel requested, not yet stopped | must not look terminal |
| `completed` | done | result summary |
| `completed_with_errors` | done, partial | **count** of what failed |
| `failed` | stopped on error | `failReason` verbatim, not generic |
| `canceled` | stopped by user | — |

`completed_with_errors` is the one most often rendered as plain `completed`.
It is not: it is the difference between "scanned 256 hosts, 3 were
unreachable" and a silently short result set.

---

## 5. Gate approvals

The one place where several tasks are legitimately pending at once, so the UI
must show more than one.

**Pending approvals are an inbox, not a chat bubble.** They need to be
actionable from anywhere in the app, because a pending gate can outlive the
conversation that created it.

Requirements:

- Every `pending_confirmation` task surfaces in the task list regardless of
  whether its conversation is on screen.
- The approve/deny controls are keyboard reachable and the button text states
  the consequence, not just "Approve".
- The `task:gate_decision` event resolves the chip; the decision, who made it,
  and when are retained in the detail view afterwards.
- A denied gate and an expired gate are different outcomes and read
  differently in history.

---

## 6. Multi-agent: orchestrator and workers

`agent:update` carries orchestrator and worker state. This is where real
concurrency lives, and it needs a **different view** from the step indicator —
the step indicator is linear and single-running by construction (§0), so
reusing it here would misrepresent a fan-out as a queue.

**Design: the orchestration appears in the task detail drawer, not in chat.**

Rationale: worker tasks are attached to the parent conversation
deliberately, so their results land in the report. That means the conversation
already *contains* the evidence. A second chat-level widget showing the same
fan-out would duplicate it and invite the reader to mistake worker churn for
the agent's own plan.

What the drawer shows:

- **Orchestrator as parent.** Worker tasks nest under it visually.
- **Each worker as a real task row**, with its own status, progress, and
  counters — same vocabulary as §4, no special "worker" wording that implies a
  different lifecycle.
- **Worker output as artifact references**, not inlined blobs. `LedgerEntry`
  already carries `Artifacts`.
- **Concurrency made visible**: how many workers exist versus how many have
  finished. If six workers were requested and two have started, the UI says 2
  of 6 rather than showing an indeterminate spinner.

**Failure is per-worker.** One failed worker does not fail the orchestrator;
the UI must not paint the parent red when a single child failed.

---

## 7. Log streaming

`task:log` and `liveLogs` already exist. The rule worth stating: **logs are
evidence, not status.**

- The log pane never substitutes for a status pill. A task that errored shows
  the failed pill *and* the log; it does not show the log alone.
- Log output is append-only per task and is capped in the store, not by
  dropping the newest lines — the failure is usually at the end.
- Auto-scroll is opt-out and the control is visible, because the line the user
  needs is often one they scrolled past.

---

## 8. Cross-cutting rules

**Accessibility (`PLAN/05` §6).** Status conveyed by icon + text, never colour
alone. Every interactive step row is a real `<button>` in DOM order.
`aria-live="polite"` on the steps region so progress changes announce without
interrupting. Full keyboard reachability for approve/deny/cancel.

**Selectors.** zustand v5 compares selector results by reference. Selectors
must return primitives or stable references — never a fresh object or array
built inline. `StepIndicator` selects the `tasks` map (stable) and filters in a
`useMemo`, rather than selecting a computed array.

**Crash recovery.** `workspace:recovered` rehydrates tasks after a restart.
Recovered tasks render with their real historical status — a task that was
running when the process died is shown as interrupted, not silently as
completed.

---

## 9. Gaps, in priority order (Resolution status)

1. **Frontend test runner:** Closed. Vitest configured in `frontend/` (`npm test`) with jsdom and automated unit test suites (`StepIndicator.test.ts`, `TaskCard.test.ts`, `GateInbox.test.ts`).
2. **Accessibility audit:** Applied and validated. ARIA live polite regions, icon + text multi-channel status representation, full keyboard accessibility with explicit `:focus-visible` styling, and screen-reader accessible names.
3. **Keyboard shortcuts:** Implemented. `Ctrl+N` (new chat), `Esc` (close drawer/modals), `Ctrl+Enter` (send message in Composer), and `Ctrl+Shift+C` (cancel focused/active task).
4. **Worker fan-out drawer view:** Implemented. Added `WorkersTab` in `TaskDetailDrawer.tsx` with concurrency metrics (`X of Y finished`), orchestrator parent card, nested worker list with isolated failure display, and per-worker cancellation.
5. **`completed_with_errors` error count:** Implemented. Surfaced error count in `StepIndicator.tsx`, `TaskCard.tsx`, and `TaskDetailDrawer.tsx`.

---

## 10. Traceability

| Requirement | Source | Status |
| --- | --- | --- |
| Step indicator, one line per task ID, click opens detail | `PLAN/05` §4.4 | Implemented & verified with Vitest |
| Gate approval state & inbox | §4, §5 | Implemented (Sidebar inbox & drawer with consequence labels) |
| Worker/orchestrator visibility | §6 | Implemented (`WorkersTab` in `TaskDetailDrawer`) |
| Progress from real events | `task:progress` | Implemented in `stepDetail` & cards |
| Status never colour-alone | `PLAN/05` §6 | Applied in all components with icons & text |
| Crash recovery display | `workspace:recovered` | Implemented & verified |

## 11. Architectural resolutions for open questions

- **Should the steps panel persist after completion, or fade to a collapsed summary?**
  Resolved: The steps indicator is active and live during streaming and background tool execution. Once complete and no background tasks are active, it stays cleanly hidden to prevent empty layout clutter, but past task records remain accessible via the chat history chips, task cards, and sidebar history.
- **Does a denied gate need a retry affordance, or is re-running the task the only path?**
  Resolved: The gate records the user's explicit decision (`Approved` vs `Denied`). If denied, the task enters terminal `failed` state with `denied_by_user`. The user or agent can re-run with adjusted arguments via the `Run again` button in the drawer or through chat.
- **At what worker count does the drawer need a summary row (e.g. 4 of 6 done) before listing each one?**
  Resolved: The concurrency summary bar (`X of Y finished · N active · N failed` with visual progress track) is shown at the top of `WorkersTab` regardless of worker count, followed by filter buttons (`All`, `Active`, `Finished`, `Failed`) for high-concurrency workloads.