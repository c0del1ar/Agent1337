import { useEffect, useMemo, useState } from "react";
import {
  CheckIcon,
  ChevronRightIcon,
  ClockIcon,
  CompassIcon,
  FolderIcon,
  PlusIcon,
  PlugIcon,
  RadioIcon,
  SearchIcon,
  ShieldIcon,
  SlidersIcon,
  PlayIcon,
} from "../icons";
import { useChatStore } from "../../stores/chatStore";
import { useTaskStore } from "../../stores/taskStore";
import {
  useOffensiveScopeHint,
  useOffensiveScopeBannerVisible,
  dismissOffensiveScopeBanner,
} from "../../lib/offensiveScope";
import { OffensiveScopeHintChip } from "../OffensiveScopeHintChip";
import { Agent1337Logo } from "../Agent1337Logo";
import {
  BUG_HUNTING_CHANGED_EVENT,
  postureLabel,
  useBugHuntingStatus,
} from "../../lib/bugHuntingStatus";
import { providerStatusView } from "../../lib/providerStatus";
import { useProviderStore } from "../../stores/providerStore";
import { modKeyLabel } from "../../lib/platform";
import { PROJECTS_CHANGED_EVENT } from "../../lib/projectEvents";
import { scopeStatusView } from "../../lib/scopeStatus";
import { statusLabel, statusPillClass, toolDisplayName } from "../TaskCard";
import {
  authorizedScopeStatus,
  getWorkspaceInfo,
  onEvent,
  workspaceList,
  type AuthorizedScopeStatus,
  type BugHuntingStatus,
  type WorkspaceEntry,
  type WorkspaceInfo,
} from "../../lib/wails";

interface QuickPreset {
  label: string;
  template: (target: string) => string;
}

interface QuickAction {
  icon: typeof RadioIcon;
  tag: string;
  title: string;
  sub: string;
  defaultPrompt: (target: string) => string;
  presets: QuickPreset[];
}

export interface EmptyStateProps {
  /** When omitted (standalone launcher/test), Home loads workspaceList itself. */
  projects?: WorkspaceEntry[];
  onOpenProject?: (project: WorkspaceEntry) => void;
  onCreateProject?: () => void;
  onOpenSettings?: () => void;
  onOpenConversation?: (id: string) => void;
  onOpenTask?: (id: string) => void;
}

const QUICK_ACTIONS: QuickAction[] = [
  {
    icon: RadioIcon,
    tag: "L3 Network",
    title: "Host Discovery",
    sub: "Discover live hosts via TCP ping / ARP probe",
    defaultPrompt: (target) => `Discover live hosts in the ${target || "127.0.0.1/32"} subnet using TCP ping`,
    presets: [
      { label: "127.0.0.1/32", template: () => "Discover live hosts in 127.0.0.1/32 using TCP ping" },
      { label: "192.168.1.0/24", template: () => "Discover live hosts in the 192.168.1.0/24 subnet" },
      { label: "Active Subnet", template: () => "Discover live hosts across my currently active subnet" },
    ],
  },
  {
    icon: PlugIcon,
    tag: "L4 Services",
    title: "Port Scan",
    sub: "Scan TCP ports and fingerprint active services",
    defaultPrompt: (target) => `Check open TCP ports on ${target || "127.0.0.1"} with service fingerprinting`,
    presets: [
      { label: "Top 20 Ports", template: (t) => `Perform a fast port scan of the top 20 ports on ${t || "my targets"}` },
      { label: "Web: 80,443,8080", template: (t) => `Scan ports 80, 443, 8080, 8443 on ${t || "my targets"}` },
      { label: "Full Range", template: (t) => `Run a full TCP port scan (1-65535) with service detection on ${t || "my targets"}` },
    ],
  },
  {
    icon: CompassIcon,
    tag: "L7 DNS & OSINT",
    title: "Subdomain Enumeration",
    sub: "Enumerate DNS records and discover web targets",
    defaultPrompt: (target) => `Enumerate subdomains and DNS records for ${target && !target.includes("/") ? target : "target domain"}`,
    presets: [
      { label: "Active Domain", template: (t) => `Enumerate all subdomains and DNS records for ${t || "my target domain"}` },
      { label: "Brute Force", template: (t) => `Run DNS brute-forcing with the standard wordlist on ${t || "target domain"}` },
      { label: "Reverse Lookup", template: (t) => `Perform reverse DNS lookups on discovered IP addresses in ${t || "target subnet"}` },
    ],
  },
  {
    icon: SearchIcon,
    tag: "L7 Web Vuln",
    title: "Template Scan",
    sub: "Curated vulnerability templates with auto-filed findings",
    defaultPrompt: (target) => `Run a template scan (nuclei) against ${target || "in-scope web targets"} — check known CVEs, exposures, default logins, and misconfigurations, and file findings`,
    presets: [
      { label: "Active Domain", template: (t) => `Run a template scan against ${t && !t.includes("/") ? t : "my target domain"}` },
      { label: "CVEs & Exposures", template: (t) => `Run a template scan against ${t || "in-scope web targets"} limited to CVE and exposure templates` },
      { label: "High Severity Only", template: (t) => `Run a template scan against ${t || "in-scope web targets"} with severity medium and above` },
    ],
  },
];

function fmtHomeDate(ts?: number): string {
  if (!ts) return "";
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleString(undefined, {
    month: "short",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function HeroStatus({ status }: { status: BugHuntingStatus }) {
  const providerStatus = useChatStore((s) => s.providerStatus);
  const providerConfigured = useChatStore((s) => s.providerConfigured);
  const runningTasks = useTaskStore(
    (s) =>
      Object.values(s.tasks).filter((t) => t.status === "running" || t.status === "queued").length,
  );

  const providerVerification = useProviderStore((s) => s.info?.verification ?? null);
  const providerView = providerStatusView(providerStatus, providerConfigured, providerVerification);
  const gatewayLabel = providerView.label;

  const dotClass =
    providerView.tone === "ok" ? "is-ok" : providerView.tone === "error" ? "is-error" : "is-idle";

  return (
    <div className="hero-status" aria-label="Runtime posture">
      <span className="hero-status-item">
        <span className={`hero-status-dot ${dotClass}`} />
        {gatewayLabel}
      </span>
      <span className="hero-status-sep" />
      <span className="hero-status-item" title={
        status.guardActive
          ? "Authorized Scope guard is enforced in every autonomy mode"
          : status.enabled
          ? "Bug Hunting mode is ON — load Authorized Scope in the project Overview"
          : "Neutral toolkit — scope guard is inactive"
      }>
        <ShieldIcon size={12} />
        {postureLabel(status)}
      </span>
      <span className="hero-status-sep" />
      <span className="hero-status-item">
        {runningTasks > 0
          ? `${runningTasks} task${runningTasks > 1 ? "s" : ""} running`
          : "Audit trail ready"}
      </span>
    </div>
  );
}

export function EmptyState({
  projects: projectsProp,
  onOpenProject,
  onCreateProject,
  onOpenSettings,
  onOpenConversation,
  onOpenTask,
}: EmptyStateProps = {}) {
  const setComposerText = useChatStore((s) => s.setComposerText);
  const activeConvId = useChatStore((s) => s.activeConvId);
  const conversations = useChatStore((s) => s.conversations);
  const openConversation = useChatStore((s) => s.openConversation);
  const openTaskFromStore = useChatStore((s) => s.onOpenTask);
  const pendingWorkspaceId = useChatStore((s) => s.pendingWorkspaceId);
  const providerConfigured = useChatStore((s) => s.providerConfigured);
  const tasks = useTaskStore((s) => s.tasks);
  const workspaceId =
    (activeConvId ? conversations.find((c) => c.id === activeConvId)?.workspaceId : "") ||
    pendingWorkspaceId ||
    "";
  const status = useBugHuntingStatus(workspaceId);
  // Kelas offensive (ADR 0001): launcher memberi tahu operator SEBELUM
  // misi disusun bila tool kelas pasti ditolak gateway.
  // Timer dismiss baru mulai saat hint benar-benar aktif.
  const offensiveHint = useOffensiveScopeHint();
  const showScopeBanner = useOffensiveScopeBannerVisible(5000, offensiveHint);
  const [target, setTarget] = useState("127.0.0.1/32");

  // Home reads actual backend/store data; no placeholder metrics or fake
  // activity. When App passes projects (shared state), use those directly.
  const [loadedProjects, setLoadedProjects] = useState<WorkspaceEntry[]>(projectsProp ?? []);
  const [workspaceInfo, setWorkspaceInfo] = useState<WorkspaceInfo | null>(null);
  const [workspaceChecked, setWorkspaceChecked] = useState(false);
  const [firstScope, setFirstScope] = useState<AuthorizedScopeStatus | null>(null);
  const [firstScopeChecked, setFirstScopeChecked] = useState(false);

  useEffect(() => {
    if (projectsProp) {
      setLoadedProjects(projectsProp);
      return;
    }
    let alive = true;
    let requestSeq = 0;
    const load = () => {
      const seq = ++requestSeq;
      workspaceList()
        .then((list) => {
          if (alive && seq === requestSeq) setLoadedProjects(list);
        })
        .catch(() => undefined);
    };
    load();
    window.addEventListener(PROJECTS_CHANGED_EVENT, load);
    return () => {
      alive = false;
      requestSeq++;
      window.removeEventListener(PROJECTS_CHANGED_EVENT, load);
    };
  }, [projectsProp]);

  useEffect(() => {
    let alive = true;
    getWorkspaceInfo()
      .then((info) => {
        if (alive) setWorkspaceInfo(info);
      })
      .catch(() => {
        if (alive) setWorkspaceInfo(null);
      })
      .finally(() => {
        if (alive) setWorkspaceChecked(true);
      });
    return () => {
      alive = false;
    };
  }, []);

  const recentConvs = useMemo(
    () =>
      conversations
        .slice()
        .sort((a, b) => b.updatedAt - a.updatedAt)
        .slice(0, 5),
    [conversations],
  );
  const taskList = useMemo(
    () =>
      Object.values(tasks)
        .slice()
        .sort((a, b) => (b.createdAt ?? 0) - (a.createdAt ?? 0)),
    [tasks],
  );
  const activeTasks = useMemo(
    () =>
      taskList
        .filter((t) =>
          ["running", "queued", "pending_confirmation", "canceling", "paused"].includes(t.status),
        )
        .slice(0, 3),
    [taskList],
  );
  const recentDone = useMemo(
    () =>
      taskList
        .filter((t) => t.status === "completed" || t.status === "completed_with_errors")
        .slice(0, 3),
    [taskList],
  );

  const recentProjects = useMemo(() => {
    const latestByProject = new Map<string, number>();
    for (const c of conversations) {
      if (!c.workspaceId) continue;
      latestByProject.set(c.workspaceId, Math.max(latestByProject.get(c.workspaceId) ?? 0, c.updatedAt));
    }
    return loadedProjects
      .slice()
      .sort((a, b) => {
        const ta = latestByProject.get(a.id) ?? 0;
        const tb = latestByProject.get(b.id) ?? 0;
        if (tb !== ta) return tb - ta;
        return a.name.localeCompare(b.name);
      })
      .slice(0, 4);
  }, [loadedProjects, conversations]);

  const scopeProject = recentProjects[0] ?? loadedProjects[0];
  useEffect(() => {
    if (!scopeProject) {
      setFirstScope(null);
      setFirstScopeChecked(true);
      return;
    }
    let alive = true;
    const load = () => {
      setFirstScopeChecked(false);
      authorizedScopeStatus(scopeProject.id)
        .then((s) => {
          if (alive) setFirstScope(s);
        })
        .catch(() => {
          if (alive) setFirstScope(null);
        })
        .finally(() => {
          if (alive) setFirstScopeChecked(true);
        });
    };
    load();
    const onChange = () => load();
    window.addEventListener(BUG_HUNTING_CHANGED_EVENT, onChange);
    const offDelta = onEvent("programs:delta", onChange);
    return () => {
      alive = false;
      window.removeEventListener(BUG_HUNTING_CHANGED_EVENT, onChange);
      offDelta();
    };
  }, [scopeProject?.id]);

  const isFirstRun = loadedProjects.length === 0 && conversations.length === 0 && taskList.length === 0;
  const showSetup = isFirstRun || providerConfigured === false;
  const setupScopeLabel = !scopeProject
    ? "No project selected"
    : firstScope
      ? scopeStatusView(firstScope).label
      : firstScopeChecked
        ? "Scope status unavailable"
        : "Checking scope…";
  const setupScopeDetail = !scopeProject
    ? "Create a project first; Authorized Scope belongs to a project."
    : firstScope
      ? scopeStatusView(firstScope).detail
      : firstScopeChecked
        ? "Could not read scope status from the backend; review the project workspace."
        : "Authorized Scope belongs to this project and is evaluated by the backend.";

  const openConv = (id: string) => {
    if (onOpenConversation) onOpenConversation(id);
    else void openConversation(id);
  };
  const openTask = (id: string) => {
    if (onOpenTask) onOpenTask(id);
    else openTaskFromStore?.(id);
  };

  const applyPrompt = (text: string) => {
    setComposerText(text);
    const input =
      document.getElementById("chat-composer-input") ??
      document.querySelector<HTMLTextAreaElement>(".composer-input");
    input?.focus();
  };

  const handleLaunchTarget = () => {
    const prompt = `Run surface discovery and port scan on target ${target || "127.0.0.1/32"}`;
    applyPrompt(prompt);
  };

  return (
    <div className="empty-state pp-home">
      <header className="pp-home-hero">
        <div className="pp-home-orbits" aria-hidden="true">
          <span />
          <span />
          <span />
        </div>
        <div className="pp-home-hero-copy">
          <div className="pp-home-brand">
            <div className="empty-logo-box">
              <Agent1337Logo size={34} />
            </div>
            <div className="pp-home-brand-text">
              <span className="empty-badge">AGENT1337 · Tactical Investigation Compositor</span>
              <h1 className="empty-title">New Mission</h1>
            </div>
          </div>
          <p className="empty-subtitle">
            Start from Home: continue a recent project or chat, choose an Assessment Target and
            investigation workflow, or enter an objective in the operator console.
          </p>
          <HeroStatus status={status} />
        </div>
      </header>

      {showSetup && (
        <section className="home-setup" aria-label="Getting started">
          <div className="home-setup-head">
            <div>
              <div className="section-label">Getting started</div>
              <h2 className="home-section-title">
                {isFirstRun ? "Set up your workstation" : "Finish setup"}
              </h2>
              <p className="home-section-sub">
                Agent1337 runs tools locally. Connect an LLM provider, then create a project to
                group work. No long wizard — only real setup status below.
              </p>
            </div>
          </div>
          <div className="home-setup-grid">
            <div className="home-setup-step">
              <div className="home-step-top">
                <span className="home-step-name">LLM provider</span>
                <span
                  className={`pill ${
                    providerConfigured === true
                      ? "pill--ok"
                      : providerConfigured === false
                        ? "pill--warn"
                        : "pill--muted"
                  }`}
                >
                  {providerConfigured === true
                    ? "Configured"
                    : providerConfigured === false
                      ? "Needs setup"
                      : "Not checked"}
                </span>
              </div>
              <p className="home-step-detail">
                Chat instructions and task summaries use your configured provider.
              </p>
              {providerConfigured !== true && onOpenSettings && (
                <button type="button" className="btn btn--ghost btn--sm" onClick={onOpenSettings}>
                  <SlidersIcon size={12} /> Open settings
                </button>
              )}
            </div>
            <div className="home-setup-step">
              <div className="home-step-top">
                <span className="home-step-name">Workspace</span>
                <span className={`pill ${workspaceInfo?.path ? "pill--ok" : "pill--muted"}`}>
                  {workspaceInfo?.path ? "Ready" : workspaceChecked ? "Unavailable" : "Checking…"}
                </span>
              </div>
              <p className="home-step-detail" title={workspaceInfo?.path ?? undefined}>
                {workspaceInfo?.path
                  ? workspaceInfo.path
                  : "Local database, reports, and task artifacts are stored here."}
              </p>
            </div>
            <div className="home-setup-step">
              <div className="home-step-top">
                <span className="home-step-name">First project</span>
                <span className={`pill ${loadedProjects.length > 0 ? "pill--ok" : "pill--warn"}`}>
                  {loadedProjects.length > 0
                    ? `${loadedProjects.length} project${loadedProjects.length === 1 ? "" : "s"}`
                    : "Not created"}
                </span>
              </div>
              <p className="home-step-detail">
                Projects organize chats, reports, and artifacts. They are storage, not authorization.
              </p>
              {loadedProjects.length === 0 && onCreateProject && (
                <button
                  type="button"
                  className="btn btn--primary btn--sm"
                  onClick={onCreateProject}
                >
                  <PlusIcon size={12} /> Create first project
                </button>
              )}
            </div>
            <div className="home-setup-step">
              <div className="home-step-top">
                <span className="home-step-name">Authorized Scope</span>
                <span
                  className={`pill ${
                    firstScope?.enforcement.active
                      ? "pill--ok"
                      : firstScope?.enforcement.modeEnabled
                        ? "pill--warn"
                        : "pill--muted"
                  }`}
                >
                  {setupScopeLabel}
                </span>
              </div>
              <p className="home-step-detail">{setupScopeDetail}</p>
              {scopeProject && onOpenProject && (
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  onClick={() => onOpenProject(scopeProject)}
                >
                  <ShieldIcon size={12} /> Review project scope
                </button>
              )}
            </div>
          </div>
          <div className="home-concept-grid" aria-label="Core concepts">
            <div className="home-concept">
              <strong>Project</strong>
              <span>Organizes chats, reports, and files.</span>
            </div>
            <div className="home-concept">
              <strong>Assessment Target</strong>
              <span>What you intend to assess.</span>
            </div>
            <div className="home-concept">
              <strong>Authorized Scope</strong>
              <span>Targets the project is explicitly permitted to test.</span>
            </div>
            <div className="home-concept">
              <strong>Discovered Asset</strong>
              <span>Observed by tools — never automatically authorized.</span>
            </div>
          </div>
        </section>
      )}

      {!isFirstRun && activeTasks.length > 0 && (
        <div className="home-active-band" aria-label="Active work">
          <span className="home-active-label">
            <ClockIcon size={12} /> Active work
          </span>
          <div className="home-active-list">
            {activeTasks.map((t) => (
              <button
                key={t.id}
                type="button"
                className="home-task-chip"
                onClick={() => openTask(t.id)}
                title={`Open ${toolDisplayName(t.tool)}`}
              >
                <span>{toolDisplayName(t.tool)}</span>
                <span className={`pill ${statusPillClass(t.status)}`}>{statusLabel(t.status)}</span>
              </button>
            ))}
          </div>
        </div>
      )}

      <section className="pp-home-launch" aria-label="Assessment launch">
        {offensiveHint && showScopeBanner && (
          <div className="mission-scope-hint">
            <OffensiveScopeHintChip onDismiss={dismissOffensiveScopeBanner} />
          </div>
        )}
        {/* Assessment target specifier */}
        <div className="mission-target-bar">
          <div className="mission-target-row">
            <label htmlFor="mission-target-input" className="mission-target-label">
              Assessment Target
            </label>
            <input
              id="mission-target-input"
              type="text"
              className="mission-target-input"
              value={target}
              onChange={(e) => setTarget(e.target.value)}
              placeholder="e.g. 127.0.0.1/32, 192.168.1.0/24, api.target.internal"
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  handleLaunchTarget();
                }
              }}
            />
            <button
              type="button"
              className="btn btn--primary zcode-btn-sm"
              onClick={handleLaunchTarget}
              title="Prepare the surface scan prompt in the composer"
            >
              <PlayIcon size={12} />
              <span>Use prompt</span>
            </button>
          </div>
        </div>
        <div className="pp-home-workflows-head">
          <span className="section-label">Workflow launch</span>
          <span className="pp-home-workflows-hint">Prompts include the target above</span>
        </div>
        <div className="quick-grid" role="group" aria-label="Quick reconnaissance workflows">
          {QUICK_ACTIONS.map((a) => (
            <div key={a.title} className="quick-tile">
              <button
                type="button"
                className="quick-tile-main"
                onClick={() => applyPrompt(a.defaultPrompt(target))}
              >
                <span className="quick-tile-header">
                  <span className="quick-icon-box">
                    <a.icon size={18} />
                  </span>
                  <span className="quick-tag">{a.tag}</span>
                </span>
                <span className="quick-tile-body">
                  <span className="quick-title">{a.title}</span>
                  <span className="quick-sub">{a.sub}</span>
                </span>
              </button>
              <details className="quick-presets-details">
                <summary>Variants</summary>
                <div className="quick-presets" aria-label={`${a.title} parameter presets`}>
                  {a.presets.map((p) => (
                    <button
                      key={p.label}
                      type="button"
                      className="quick-preset-chip"
                      onClick={(e) => {
                        e.stopPropagation();
                        applyPrompt(p.template(target));
                      }}
                      title={`Use preset: ${p.label}`}
                    >
                      {p.label}
                    </button>
                  ))}
                </div>
              </details>
            </div>
          ))}
        </div>
      </section>

      {!isFirstRun && (recentProjects.length > 0 || recentConvs.length > 0 || activeTasks.length > 0) && (
        <section className="home-recent" aria-label="Continue work">
          <div className="home-recent-head">
            <div className="section-label">Continue work</div>
            {onCreateProject && (
              <button type="button" className="home-link-btn" onClick={onCreateProject}>
                <PlusIcon size={11} /> New project
              </button>
            )}
          </div>

          <div className="home-recent-grid">
            <div className="home-recent-col">
              <div className="home-col-head">
                <span className="section-label">Recent projects</span>
                <span className="home-col-count mono">{loadedProjects.length}</span>
              </div>
              {recentProjects.length === 0 ? (
                <p className="home-empty-line">No projects yet — group work by client or engagement.</p>
              ) : (
                <ul className="home-row-list">
                  {recentProjects.map((p) => {
                    const count = conversations.filter((c) => c.workspaceId === p.id).length;
                    return (
                      <li key={p.id}>
                        <button
                          type="button"
                          className="home-row-btn"
                          onClick={() => onOpenProject?.(p)}
                          title={p.path}
                        >
                          <FolderIcon size={13} />
                          <span className="home-row-main">
                            <span className="home-row-title">{p.name}</span>
                            <span className="home-row-sub">
                              {count} chat{count === 1 ? "" : "s"} · open project workspace
                            </span>
                          </span>
                          <ChevronRightIcon size={12} />
                        </button>
                      </li>
                    );
                  })}
                </ul>
              )}
            </div>
            <div className="home-recent-col">
              <div className="home-col-head">
                <span className="section-label">Recent chats</span>
                <span className="home-col-count mono">{conversations.length}</span>
              </div>
              {recentConvs.length === 0 ? (
                <p className="home-empty-line">No conversations yet — start with the composer or a workflow below.</p>
              ) : (
                <ul className="home-row-list">
                  {recentConvs.map((c) => {
                    const project = loadedProjects.find((p) => p.id === c.workspaceId);
                    return (
                      <li key={c.id}>
                        <button
                          type="button"
                          className="home-row-btn"
                          onClick={() => openConv(c.id)}
                        >
                          <span className="home-row-main">
                            <span className="home-row-title">
                              {c.title || "Untitled chat"}
                              {c.ephemeral && <span className="pill pill--warn">private</span>}
                            </span>
                            <span className="home-row-sub">
                              {project ? project.name : "General"} · {fmtHomeDate(c.updatedAt)}
                            </span>
                          </span>
                          <ChevronRightIcon size={12} />
                        </button>
                      </li>
                    );
                  })}
                </ul>
              )}
            </div>
          </div>

          {recentDone.length > 0 && (
            <div className="home-done-row">
              <span className="section-label">Recently completed</span>
              <div className="home-done-list">
                {recentDone.map((t) => (
                  <button
                    key={t.id}
                    type="button"
                    className="home-done-item"
                    onClick={() => openTask(t.id)}
                  >
                    <CheckIcon size={11} />
                    <span>{toolDisplayName(t.tool)}</span>
                    <span className="mono">{statusLabel(t.status)}</span>
                  </button>
                ))}
              </div>
            </div>
          )}
        </section>
      )}

      <div className="empty-hints" aria-hidden="true">
        <span>
          <kbd className="mono">/</kbd> Command Palette
        </span>
        <span>
          <kbd className="mono">@</kbd> Mention Files
        </span>
        <span>
          <kbd className="mono">{modKeyLabel("I")}</kbd> Focus Console
        </span>
      </div>

      <p className="empty-note">
        {status.guardActive
          ? "Tools execute locally under strict scope containment. Chat instructions and task summaries are routed through your configured LLM gateway."
          : status.enabled
          ? "Tools execute locally. Load Authorized Scope in the project Overview to enforce scope containment. Chat instructions and task summaries are routed through your configured LLM gateway."
          : "Tools execute locally. Chat instructions and task summaries are routed through your configured LLM gateway."}
      </p>
    </div>
  );
}
