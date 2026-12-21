import { useState } from "react";
import {
  CompassIcon,
  SearchIcon,
  PlugIcon,
  RadioIcon,
  ShieldIcon,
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
import { postureLabel, useBugHuntingStatus } from "../../lib/bugHuntingStatus";
import type { BugHuntingStatus } from "../../lib/wails";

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

const TARGET_PRESETS = [
  "127.0.0.1/32",
  "192.168.1.0/24",
  "api.target.internal",
  "target.domain",
];

function HeroStatus({ status }: { status: BugHuntingStatus }) {
  const providerStatus = useChatStore((s) => s.providerStatus);
  const runningTasks = useTaskStore(
    (s) =>
      Object.values(s.tasks).filter((t) => t.status === "running" || t.status === "queued").length,
  );

  const gatewayLabel = providerStatus
    ? providerStatus.ok
      ? `Gateway ${providerStatus.latencyMs ?? 0}ms`
      : "Gateway offline"
    : "Gateway standby";

  const dotClass = providerStatus ? (providerStatus.ok ? "is-ok" : "is-error") : "is-idle";

  return (
    <div className="hero-status" aria-label="Runtime posture">
      <span className="hero-status-item">
        <span className={`hero-status-dot ${dotClass}`} />
        {gatewayLabel}
      </span>
      <span className="hero-status-sep" />
      <span className="hero-status-item" title={
        status.guardActive
          ? "Program scope guard is enforced in every autonomy mode"
          : status.enabled
          ? "Bug Hunting mode is ON — load program scope in the project Scope panel"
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

export function EmptyState() {
  const setComposerText = useChatStore((s) => s.setComposerText);
  const activeConvId = useChatStore((s) => s.activeConvId);
  const conversations = useChatStore((s) => s.conversations);
  const pendingWorkspaceId = useChatStore((s) => s.pendingWorkspaceId);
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
    <div className="empty-state">
      <div className="empty-logo-box">
        <Agent1337Logo size={34} />
      </div>
      <span className="empty-badge">AGENT1337 · Tactical Investigation Compositor</span>
      <h1 className="empty-title">New Mission</h1>
      <p className="empty-subtitle">
        Define target scope and select an investigation workflow, or enter an objective in the
        operator console.
      </p>
      <HeroStatus status={status} />

      {offensiveHint && showScopeBanner && (
        <div className="mission-scope-hint">
          <OffensiveScopeHintChip onDismiss={dismissOffensiveScopeBanner} />
        </div>
      )}

      {/* Target scope specifier */}
      <div className="mission-target-bar">
        <div className="mission-target-row">
          <label htmlFor="mission-target-input" className="mission-target-label">
            Target Scope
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
            title="Launch surface scan with this target"
          >
            <PlayIcon size={12} />
            <span>Launch (⏎)</span>
          </button>
        </div>
        <div className="mission-target-chips" aria-label="Target presets">
          {TARGET_PRESETS.map((p) => (
            <button
              key={p}
              type="button"
              className="mission-target-chip"
              onClick={() => setTarget(p)}
              title={`Set target to ${p}`}
            >
              {p}
            </button>
          ))}
        </div>
      </div>

      <div className="quick-grid" role="group" aria-label="Quick reconnaissance workflows">
        {QUICK_ACTIONS.map((a) => (
          <div
            key={a.title}
            className="quick-tile"
            onClick={() => applyPrompt(a.defaultPrompt(target))}
            role="button"
            tabIndex={0}
            onKeyDown={(e) => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                applyPrompt(a.defaultPrompt(target));
              }
            }}
          >
            <div className="quick-tile-header">
              <div className="quick-icon-box">
                <a.icon size={18} />
              </div>
              <span className="quick-tag">{a.tag}</span>
            </div>

            <div className="quick-tile-body">
              <div className="quick-title">{a.title}</div>
              <div className="quick-sub">{a.sub}</div>
            </div>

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
          </div>
        ))}
      </div>

      <div className="empty-hints" aria-hidden="true">
        <span>
          <kbd className="mono">/</kbd> Command Palette
        </span>
        <span>
          <kbd className="mono">@</kbd> Mention Files
        </span>
        <span>
          <kbd className="mono">Ctrl+I</kbd> Focus Console
        </span>
      </div>

      <p className="empty-note">
        {status.guardActive
          ? "Tools execute locally under strict scope containment. Chat instructions and task summaries are routed through your configured LLM gateway."
          : status.enabled
          ? "Tools execute locally. Load program scope in the project Scope panel to enforce scope containment. Chat instructions and task summaries are routed through your configured LLM gateway."
          : "Tools execute locally. Chat instructions and task summaries are routed through your configured LLM gateway."}
      </p>
    </div>
  );
}
