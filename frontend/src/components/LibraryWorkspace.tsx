import { useEffect, useState } from "react";
import type { WorkspaceEntry } from "../lib/wails";
import { ToolsLibrary } from "./library/ToolsLibrary";
import { PlaybookLibrary } from "./library/PlaybookLibrary";
import { IntegrationsLibrary } from "./library/IntegrationsLibrary";

export type LibraryTab = "tools" | "playbooks" | "integrations";

export interface LibraryWorkspaceProps {
  projects: WorkspaceEntry[];
  initialTab?: LibraryTab;
  onOpenRun: (runId: string) => void;
  onOpenProjects?: () => void;
  onOpenSettingsTab?: (tab: "api" | "mcp" | "playbooks") => void;
  onUseInConversation: (text: string) => void;
}

export function LibraryWorkspace({
  projects,
  initialTab = "tools",
  onOpenRun,
  onOpenProjects,
  onOpenSettingsTab,
  onUseInConversation,
}: LibraryWorkspaceProps) {
  const [tab, setTab] = useState<LibraryTab>(initialTab);
  const [seedTool, setSeedTool] = useState<{ tool: string; nonce: number } | null>(null);

  useEffect(() => {
    setTab(initialTab);
  }, [initialTab]);

  const addToWorkflow = (toolName: string) => {
    setSeedTool((prev) => ({ tool: toolName, nonce: (prev?.nonce ?? 0) + 1 }));
    setTab("playbooks");
  };

  const tabs: { id: LibraryTab; label: string }[] = [
    { id: "tools", label: "Tools" },
    { id: "playbooks", label: "Playbooks" },
    { id: "integrations", label: "Integrations" },
  ];

  return (
    <div className="library-workspace pp-library" data-library-tab={tab}>
      <header className="ops-head library-head">
        <div className="ops-head-copy">
          <span className="ops-eyebrow mono">Library</span>
          <h2 className="ops-title">Capabilities, workflows &amp; connections</h2>
          <p className="ops-sub">
            One catalog over real backend contracts: registered tools with backend-checked
            availability, saved Playbook workflows launched through Phase 3 Runs, and configured
            model providers and MCP servers.
          </p>
        </div>
      </header>

      <nav className="project-ws-tabs ops-tabs library-tabs" role="tablist" aria-label="Library sections">
        {tabs.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            id={`library-tab-${t.id}`}
            aria-selected={tab === t.id}
            aria-controls={`library-panel-${t.id}`}
            className={`project-ws-tab ${tab === t.id ? "is-active" : ""}`}
            onClick={() => setTab(t.id)}
          >
            <span>{t.label}</span>
          </button>
        ))}
      </nav>

      <div
        className="library-body"
        id={`library-panel-${tab}`}
        role="tabpanel"
        aria-labelledby={`library-tab-${tab}`}
      >
        <div hidden={tab !== "tools"} className="library-panel">
          <ToolsLibrary
            onUseInConversation={(name) => onUseInConversation(`Use the ${name} tool to `)}
            onAddToWorkflow={addToWorkflow}
          />
        </div>
        <div hidden={tab !== "playbooks"} className="library-panel">
          <PlaybookLibrary
            projects={projects}
            onOpenRun={onOpenRun}
            onOpenProjects={onOpenProjects}
            onOpenSettingsTab={onOpenSettingsTab ? (t) => onOpenSettingsTab(t) : undefined}
            seedTool={seedTool}
          />
        </div>
        <div hidden={tab !== "integrations"} className="library-panel">
          <IntegrationsLibrary
            onOpenSettingsTab={onOpenSettingsTab
              ? (t) => onOpenSettingsTab(t)
              : undefined}
            onReferenceInConversation={onUseInConversation}
          />
        </div>
      </div>
    </div>
  );
}
