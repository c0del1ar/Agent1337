# Chat, agent workflows, autonomy modes, tasks, and approvals

## Chat and composer

- **Enter** sends and **Shift+Enter** inserts a newline. Messages sent to the
  same conversation wait in send order while its turn runs.
- Two conversations can run at once, including chats in the same project or
  chats without a project. Smart Agent limits new turns to one active
  conversation. Switching chats keeps the work running and the sidebar shows
  conversations that are running, queued, or waiting for input.
- **Stop** cancels the displayed run and its worker tree. Other conversations
  keep running. Cancel a queued message separately from its queue entry.
- If another edit changes a file while its approval is pending, Agent1337
  asks for a fresh edit request against the current file before applying it.
- `/` opens slash commands; `@` attaches files/folders using the attachment
  and mention pipeline; `$` selects a Library Skill.
- Attachments reference files you select on disk rather than copying them
  into the workspace; moving/deleting the original file can break later
  previews or tool reads. See
  [DATA_PRIVACY_TROUBLESHOOTING.md](DATA_PRIVACY_TROUBLESHOOTING.md) for what
  each attachment kind sends to the provider.
- **Text files** are included by default without an `@` mention: supported
  text attachments prepare a reviewable excerpt, up to 8 KiB per file and
  24 KiB across all files in one message. Longer files are truncated and
  labeled **Excerpt included** with the byte count. Turn off **Include
  text** to leave the file as **Reference only**, which still lets file
  tools read it. Pasted text uses the model's context budget separately.
- **Images** are sent only when you choose **Send image** on the attachment.
  The Composer blocks image inclusion when the selected model reports that
  it cannot accept images, and identifies unknown capability when the
  provider does not supply it. Images above the sharing limit can be
  attached by reference. If the image changes after attachment, attach it
  again in a new message; retrying an existing message checks the original
  image fingerprint.
- Turns run without a tool-call iteration limit until the agent finishes,
  fails, or you press Stop. Earlier tool exchanges from the current turn are
  compacted automatically when the request would exceed the model's context
  window, so the turn keeps going. If a response still ends early as partial,
  the UI offers **Continue** with the existing task/tool history retained.
- **Context adjustments** are disclosed in one notice, **Context adjusted
  for this turn**, which stays visible until the next turn starts. It
  distinguishes an initial history adjustment (older messages left out, a
  saved summary included) from an in-turn adjustment (earlier tool exchanges
  from the current turn shortened). Each in-turn outcome reports two
  independent facts: what is actually in the request (a summary the model
  wrote, a local condensed outline, or omission without a digest), and what
  happened at the provider (it was not asked, the request was refused
  locally because it would not fit the context budget, it succeeded, an
  attempt failed, or it was stopped). A failed or stopped request is
  reported as an **attempt**: the app cannot know whether the request
  reached the provider, so it does not claim the exchanges were sent. A
  request refused locally for budget never left this machine, and a
  condensed outline after a failed attempt says an attempt was made rather
  than claiming the model was never asked. When several adjustments happen
  in one turn, the headline counts every exchange affected so far, but
  what happened at the provider is reported for **this adjustment only** —
  after a failed attempt, later adjustments say the provider was not asked
  about the exchanges they just dropped, without implying the earlier ones
  were never sent. A failed provider request starts a one-minute pause on
  further summary requests for that **conversation** — a time-based pause,
  not tied to the turn: it can expire part-way through a turn (later
  adjustments then ask the provider again) and it can still be in effect
  when the next turn starts (which then makes no summary request until it
  expires). The notice says so on the failing adjustment itself and on any
  adjustment made while the pause is active. The estimate is labeled as an
  estimate; it is not the provider's token count. Your transcript keeps
  everything that was left out of a request.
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
- **When a turn ends early**, the saved response shows why, and the reasons
  are distinct:

  | Outcome | Meaning | **Continue** |
  |---|---|---|
  | **Response ended early** | The model stopped with work recorded. | Offered |
  | **Context budget reached** | The next request would exceed the model's input budget even after in-turn compaction. Recorded work is kept. | Offered |
  | **Model output limit reached** | The reply hit the model's output token limit. | See recovery below |
  | **No answer received** | The provider returned an empty reply. | See recovery below |
  | **Provider error interrupted the response** | A timeout or connection loss that outlasted retries. | Retry the message |
  | **Response interrupted** | You pressed Stop. | Retry the message |

  **Automatic recovery is deliberately narrow.** It applies only to an
  output limit or an empty answer, never to **Response ended early**, never
  at **Context budget reached**, and it runs at most once:
  - A **text-only `/reply`** request whose context is exactly the system
    message and your submission (no history, tools or images) is recovered
    with its original prompt, its approved text inputs and a bounded draft
    excerpt. The first draft stays visible until a complete replacement
    arrives.
  - A turn in **Plan** mode is recovered only when the conversation contains
    no tool calls, tool results or images and the turn made no tool calls.
    Bug Hunting mode disables this recovery.
  - Any other turn, and every turn that used tools, is **not** recovered
    automatically: use **Retry**, or **Continue** at **Context budget
    reached**.

  Transient connection failures are retried automatically before the turn
  reports an error; that retry policy is separate from draft recovery and
  does not restart a run.
- **Summary refresh outcomes.** Only a **failed provider request** pauses
  further summary requests for that conversation for one minute
  (**paused briefly**), and only that case is reported as **failed**. The
  pause is conversation-level and time-based: it can expire mid-turn, and
  it can still be active on the next turn, which then asks the provider for
  no summary until it expires. The
  last usable saved summary, its format version and coverage boundary are
  kept. A summary the provider left incomplete is never saved over a good
  one. Four other outcomes are deliberately **not** provider failures and
  do not pause later requests:
  - **Stopped.** Pressing Stop during a summary — while the provider is
    working, or while a finished summary is being saved — is not a failure.
  - **Refused for budget.** A new refresh request that would not fit the
    context budget is refused on this device before the provider is
    contacted. If an earlier saved summary was included, it stays included;
    only the refresh was skipped. This is reported separately from a saved
    summary that did not fit in the remaining budget and was skipped for
    space.
  - **Not saved.** The provider wrote a new summary, but it could not be
    saved on this device (for example the disk is full or the turn ran out
    of time). If a previous saved summary was included, the turn uses it; a
    first-ever summary that failed to save leaves the turn with no saved
    summary included. The provider is healthy, so nothing is paused.
  - **Could not be read.** Reading the saved summary from this device
    failed. A read error does not prove that a saved summary exists, and
    nothing is paused. The notice reports the device read failure and,
    separately, whether a saved summary was included in this turn — it does
    not claim whether the provider was contacted. Depending on when the read
    failed, an already-included saved summary may still be in the request,
    and a summary refresh may already have been attempted. Your transcript
    is unaffected. When reading succeeds again, the saved summary is
    considered again, but inclusion still depends on its compatibility and
    on the context budget (it may be skipped for space or incompatible).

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
