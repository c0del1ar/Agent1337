# PLAN: Redesign Agent1337 — Tactical Security Investigation Compositor

## 1. Product Identity & Philosophy

> **"Agent1337 is a local-first, keyboard-driven security investigation compositor.**  
> *A workspace where operators orchestrate tasks, inspect live intelligence, and work with evidence—not merely prompt an AI to execute tools."*

### Three Core Pillars
1. **Compositor-First (Hyprland Feel):** Tiles with 8px gaps, 1px subtle borders, active focus ring as a first-class visual, `react-resizable-panels` splitters, full keyboard navigation (`Ctrl+P`, `Ctrl+;`, `Ctrl+\`, `Ctrl+G`), and Waybar-like status bar.
2. **Task-First (Not Chat-First):** The LLM and chat composer are co-pilots and intent supervisors, but the primary atomic units of work are **Tasks, Targets, Playbooks, Scope, and Evidence**. Clicking a workflow launches a structured action or specifies an intent—never just pastes a prompt string into a chat box.
3. **Intelligence-First:** Results stream into structured security intelligence surfaces: Discovered Assets, Service Fingerprints, Verified Findings with proof, Geo Map, and ATT&CK Coverage Matrix.

---

## 2. The 3-State Workspace Lifecycle

Instead of treating the UI as static pages, the compositor dynamically shifts across three states:

### State 01 · Idle (Mission Setup)
* **Main Tile (Left/Center):**
  * **Mission & Workflow Launcher** (replaces `What would you like to assess?`).
  * Polymorphic target input: Domain, URL, CIDR/IP, Cloud Resource, or Handle.
  * Direct Action Intents: *Surface Discovery*, *Exposure & Vulnerability Verification*, *OSINT & Attack Surface*.
  * Parameter pills with instant execution (`[Target: api.internal] [Mode: Passive] -> [Run ⏎]`).
  * Operator Console (docked Composer) for freeform natural language or slash commands.
* **Side Tile (Right):**
  * **Environment & Scope Context:** Active workspace/project, scope boundary (`Guard Active` / `Allowed Targets`), Gateway health & latency, and recent engagements for instant resume.
  * Zero fake metrics, zero empty charts, zero placeholder noise.

### State 02 · Running (Live Execution Stream)
* **Main Tile (Left/Center):**
  * Multi-step execution progress (`PlaybookStepper`).
  * Real-time agent turn & tool events (`gateway.Execute`).
  * Inline Human-in-the-Loop Approval Gates (`<kbd>a</kbd>` Approve, `<kbd>d</kbd>` Deny) with prominent Amber warning border.
  * Operator Console remains accessible (`Ctrl+I`) to redirect or steer the run.
* **Side Tile (Right):**
  * **Adaptive Intelligence Surfaces:**
    * Tab **Assets / Surface**: Live inventory of discovered hosts, ports, services.
    * Tab **Findings**: Real-time alerts with proof string.
    * Tab **Map**: Offline vector world map (active only if coordinates exist).
    * Tab **ATT&CK Matrix**: Technique emulation coverage (active if MITRE IDs mapped).
    * Tab **Tasks / Logs**: Running sub-workers and raw log tails.

### State 03 · Completed (Assessment Results & Evidence)
* **Main Tile (Left/Center):**
  * Assessment Summary: Executive verdict, total assets mapped, omitted/failed targets.
  * Export options: `Export Markdown Report`, `STIX 2.1 Export`, `Re-test`.
* **Side Tile (Right):**
  * **Evidence & Findings Ledger:** Verified findings with severity badges (`critical`, `high`, `medium`, `low`, `info`), attached proof, and target references.
  * Generated artifacts list (`.jsonl`, `.sqlite`, `.txt`).

---

## 3. Six-Phase Implementation Roadmap

- [x] **Phase 1: Codebase Audit & Data Flow Alignment** *(Completed)*
  - Verified backend: `app.go` (`DevRunTool`, `EngagementSummary`, `ConversationExportReport`), `gateway.Execute`.
  - Verified models: `ScopePanel` (multi-target kinds), `FindingsPanel` (full CRUD + evidence), `playbookStore`, `GeoMap`, `AttackMatrix`.
- [x] **Phase 2: Transition from Prompt-Copying to Structured Task Launching** *(Completed)*
  - Refactored `EmptyState.tsx` into Tactical Mission Launcher with direct target parameter bar.
  - Separated Scope & Policy configuration from technical tools (promoted to posture bar).
  - Implemented Polymorphic Target input with target presets and instant `Enter` key execution.
- [x] **Phase 3: 3-State Workspace Implementation** *(Completed)*
  - Implemented Idle Context in `TaskSidebar.tsx` (replaced "No active conversation" with real Workspace & Scope Context).
  - Connected adaptive tabs in Side Tile: `[Tasks]` with live mini-window cards, `[Surface]` with host breakdown, and `[Findings]`.
  - Implemented `AssessmentSummaryCard.tsx` in State 03 (Completed) with real metrics and 1-click Markdown Report Export.
- [x] **Phase 4: Visual Language & Design Tokens Refinement** *(Completed)*
  - Audited `tokens.css` and `compositor.css`: Canvas (`#0B0C10`), Tile (`#12141C`), Focus Ring (`#8B5CF6`).
  - Semantic functional colors: Emerald (Live/Success), Amber (Approval/Warning), Rose (Finding/Critical), Slate (Technical metadata).
  - Strict WebKitGTK performance constraints: `transform`/`opacity` transitions only (150ms).
- [x] **Phase 5: Compositor, Keyboard & Motion Audit** *(Completed)*
  - Keyboard navigation: `Ctrl+P` (Palette), `Ctrl+;`/`Ctrl+'` (Tile focus traversal), `Ctrl+\` (Solo/Restore), `Ctrl+G` (Approvals), `WhichKeyBar` hint overlay.
  - Waybar-like status bar: Real-time latency, active scope guard badge (`GUARD: ACTIVE`), running task count, and prominent error state when offline.
- [x] **Phase 6: End-to-End Vertical Slice Validation** *(Completed)*
  - Vertical slice: *Surface Discovery* workflow (`discover_hosts` -> `port_scan` -> `http_probe`).
  - Verified full lifecycle: Launch from intent -> Stream progress -> Populate Side Tile Assets -> Generate Summary & Findings.
  - Test suite: `SurfaceDiscoveryVerticalSlice.test.tsx` verifying Idle -> Running -> Completed transitions.

---

## 4. Acceptance Checklist (Definition of Done)

- [x] 1. Workflow launcher creates a structured task/intent, not merely pasting a prompt string into the composer.
- [x] 2. Right panel (Side Tile) provides immediate utility in all three states (Idle, Running, Completed).
- [x] 3. Zero fake data or empty charts displayed when no data exists.
- [x] 4. Operator can smoothly navigate and focus panels using keyboard shortcuts.
- [x] 5. Findings and evidence are traceable and reviewable without scrolling through long chat history.
- [x] 6. Scope boundaries and approval gates are immediately visible at decision points.
- [x] 7. WebKitGTK frame rates stay smooth during streaming logs and transitions.
