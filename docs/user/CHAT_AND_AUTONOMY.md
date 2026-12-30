# Chat, agent workflows, autonomy modes, tasks, and approvals

## Chat and composer

- Enter sends; **Shift+Enter** inserts a newline. Stop cancels the active turn
  and its worker tree; input typed while streaming is queued.
- `/` opens slash commands; `@` attaches files/folders using the attachment
  and mention pipeline.
- Attachments reference files you select on disk rather than copying them
  into the workspace; moving/deleting the original file can break later
  previews or tool reads. Image attachments are sent to the model provider
  when attached (see [DATA_PRIVACY_TROUBLESHOOTING.md](DATA_PRIVACY_TROUBLESHOOTING.md)).
- Turns run without a tool-call iteration limit until the agent finishes,
  fails, or you press Stop. Earlier tool exchanges from the current turn are
  compacted automatically when the request would exceed the model's context
  window, so the turn keeps going. If a response still ends early as partial,
  the UI offers **Continue** with the existing task/tool history retained.
- **Private sessions** are ephemeral: state is discarded when the session is
  closed or on startup/shutdown. See
  [DATA_PRIVACY_TROUBLESHOOTING.md](DATA_PRIVACY_TROUBLESHOOTING.md).

## Agent workflows

- The model proposes tool calls; the Go gateway validates them and executes
  approved/eligible calls. Raw tool output never goes to the model — only
  bounded summaries and the task ledger.
- Tasks can be chained with `task:<id>` references when the tool manifest
  declares compatible `ChainStates`.
- The agent can maintain a persistent per-conversation todo list
  (`todo_read`/`todo_write`) and ask structured clarifying questions
  (`ask_user`).
- Multi-agent workers can be spawned by the orchestrator; each worker has its
  own objective/status/result and can be canceled (including a subtree).
- Context compaction summarizes older history when the conversation grows.
  The context budget accounts for any smaller limit discovered for the active
  model. If workspace instructions and tools already exceed that budget,
  choose a larger-context model or use `/reply` for a text-only request.

## Autonomy modes

Select the mode per conversation from the composer pill. Modes are enforced
by the gateway per call.

| Mode | Behavior |
|---|---|
| **plan** | Execution tools are disabled; only read-only/info tools run. The model should propose a plan and wait for a mode change. |
| **cautious** | Every execution tool call (scanners, medium/high risk) requires explicit approval. |
| **standard** | Default. High-risk/gated calls park for approval; other eligible calls run. |
| **full** | Confirmation gates are skipped for normal calls, and the audit trail still records calls. Deny lists, path deny lists, scope guard, and offensive-class gates are **not** bypassed. |

Independent policy layers that apply in every mode:

- **Global per-tool deny list** (`Settings → Security & Privacy`): matching
  tools are rejected even in Full Access.
- **Path deny list**: protects sensitive paths for file operations.
- **Offensive tool class** (ADR 0001): requires a loaded program scope and
  always parks for approval, even in Full Access.
- **Scope guard** (when Bug Hunting mode is active): out-of-scope targets are
  rejected, regardless of autonomy mode.
- **Native-first**: when the model reaches for `shell_run` but a native tool
  exists, the gateway rejects and redirects unless the user explicitly enables
  the native-bypass setting (audited).
- **Computer-control opt-in** (`computer.*` tools) requires an explicit
  Settings enablement.

## Tasks and approvals

- A gated tool call parks as `pending_confirmation`. The call runs only after
  you approve it; denial returns a rejection and the model is told not to
  retry the same call.
- Approvals appear inline in the chat/task panel and in the **Approval Inbox**
  (`Ctrl/Cmd+G`) and **Operations → Approvals**. There is no implicit
  approval; timeouts auto-deny.
- Approvals, mode changes, and tool invocations are recorded in the audit
  trail.
- The **Task Detail Drawer** exposes overview, bounded results, logs, files,
  detection notes, and linked agents/runs. The **Operations** workspace shows
  global Runs, Tasks, Agents, and Approvals.

For exact screens, overlays, and keyboard shortcuts, see
[../UI_UX_BEHAVIOR_MAP.md](../UI_UX_BEHAVIOR_MAP.md).
