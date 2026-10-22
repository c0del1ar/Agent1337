import {
  CompassIcon,
  GlobeIcon,
  PlugIcon,
  RadioIcon,
} from "../icons";
import { useChatStore } from "../../stores/chatStore";
import { useTaskStore } from "../../stores/taskStore";
import { Agent1337Logo } from "../Agent1337Logo";

interface QuickPreset {
  label: string;
  prompt: string;
}

interface QuickAction {
  icon: typeof RadioIcon;
  tag: string;
  title: string;
  sub: string;
  prompt: string;
  presets: QuickPreset[];
}

const QUICK_ACTIONS: QuickAction[] = [
  {
    icon: RadioIcon,
    tag: "L3 Network",
    title: "Host Discovery",
    sub: "Discover live hosts via TCP ping / ARP probe",
    prompt: "Discover live hosts in the 127.0.0.1/32 subnet using TCP ping",
    presets: [
      { label: "127.0.0.1/32", prompt: "Discover live hosts in 127.0.0.1/32 using TCP ping" },
      { label: "192.168.1.0/24", prompt: "Discover live hosts in the 192.168.1.0/24 subnet" },
      { label: "Active Subnet", prompt: "Discover live hosts across my currently active subnet" },
    ],
  },
  {
    icon: PlugIcon,
    tag: "L4 Services",
    title: "Port Scan",
    sub: "Scan TCP ports and fingerprint active services",
    prompt: "Check open TCP ports on my targets",
    presets: [
      { label: "Top 20 Ports", prompt: "Perform a fast port scan of the top 20 ports on my targets" },
      { label: "Web: 80,443,8080", prompt: "Scan ports 80, 443, 8080, 8443 on my targets" },
      { label: "Full Range", prompt: "Run a full TCP port scan (1-65535) with service detection" },
    ],
  },
  {
    icon: CompassIcon,
    tag: "L7 DNS",
    title: "Subdomain Enumeration",
    sub: "Enumerate DNS records and discover web targets",
    prompt: "Enumerate subdomains for a domain",
    presets: [
      { label: "Active Domain", prompt: "Enumerate all subdomains and DNS records for my target domain" },
      { label: "Brute Force", prompt: "Run DNS brute-forcing with the standard wordlist" },
      { label: "Reverse Lookup", prompt: "Perform reverse DNS lookups on discovered IP addresses" },
    ],
  },
  {
    icon: GlobeIcon,
    tag: "Scope & Policy",
    title: "Workspace Scope",
    sub: "Inspect allowed targets, boundaries & workspace data",
    prompt: "Show me the workspace info and the active scan scope",
    presets: [
      { label: "View Policy", prompt: "Show active scan scope and boundary restrictions" },
      { label: "Audit Log", prompt: "Summarize recent tool executions and audit trail" },
      { label: "System Health", prompt: "Display local workspace status and active MCP servers" },
    ],
  },
];

function HeroStatus() {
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
      <span className="hero-status-item">Scope enforced</span>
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

  const applyPrompt = (text: string) => {
    setComposerText(text);
    const input =
      document.getElementById("chat-composer-input") ??
      document.querySelector<HTMLTextAreaElement>(".composer-input");
    input?.focus();
  };

  return (
    <div className="empty-state">
      <div className="empty-logo-box">
        <Agent1337Logo size={34} />
      </div>
      <span className="empty-badge">AGENT1337 Autonomous SecOps</span>
      <h1 className="empty-title">What would you like to assess?</h1>
      <p className="empty-subtitle">
        Choose an offensive reconnaissance workflow below or describe your security objective in the
        composer.
      </p>
      <HeroStatus />

      <div className="quick-grid" role="group" aria-label="Quick reconnaissance workflows">
        {QUICK_ACTIONS.map((a) => (
          <div
            key={a.title}
            className="quick-tile"
            onClick={() => applyPrompt(a.prompt)}
            role="button"
            tabIndex={0}
            onKeyDown={(e) => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                applyPrompt(a.prompt);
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
                    applyPrompt(p.prompt);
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
          <kbd className="mono">Tab</kbd> Jump to Composer
        </span>
      </div>

      <p className="empty-note">
        Tools execute locally under strict scope containment. Chat instructions and task summaries
        are routed through your configured LLM gateway.
      </p>
    </div>
  );
}
