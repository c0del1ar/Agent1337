import type { ReactNode, RefObject } from "react";
import {
  BoxIcon,
  FileTextIcon,
  GaugeIcon,
  GlobeIcon,
  ListIcon,
  PlugIcon,
  ShieldIcon,
  SlidersIcon,
  TerminalIcon,
} from "../icons";
import type { SettingsTab } from "./types";

const TABS: { id: SettingsTab; label: string; icon: ReactNode }[] = [
  { id: "basic", label: "Basic Settings", icon: <SlidersIcon size={14} /> },
  { id: "performance", label: "Performance", icon: <GaugeIcon size={14} /> },
  { id: "api", label: "API & Provider", icon: <PlugIcon size={14} /> },
  { id: "shell", label: "Shell & Security", icon: <TerminalIcon size={14} /> },
  { id: "mcp", label: "MCP Servers", icon: <BoxIcon size={14} /> },
  { id: "platforms", label: "Bug Hunting Platform", icon: <GlobeIcon size={14} /> },
  { id: "playbooks", label: "Playbooks", icon: <ListIcon size={14} /> },
  { id: "skills", label: "Skills", icon: <FileTextIcon size={14} /> },
  { id: "privacy", label: "Privacy & Audit", icon: <ShieldIcon size={14} /> },
  { id: "desktop", label: "Desktop", icon: <SlidersIcon size={14} /> },
];

export interface SettingsSidebarProps {
  activeTab: SettingsTab;
  onSelectTab: (tab: SettingsTab) => void;
  navRef: RefObject<HTMLElement | null>;
}

export function SettingsSidebar({ activeTab, onSelectTab, navRef }: SettingsSidebarProps) {
  return (
    <nav className="settings-nav-sidebar" aria-label="Settings categories" ref={navRef}>
      <div className="settings-nav-section-title">Categories</div>
      {TABS.map((tab) => (
        <button
          key={tab.id}
          type="button"
          className={`settings-nav-item ${activeTab === tab.id ? "is-active" : ""}`}
          aria-current={activeTab === tab.id ? "page" : undefined}
          onClick={() => onSelectTab(tab.id)}
        >
          {tab.icon}
          <span>{tab.label}</span>
        </button>
      ))}
    </nav>
  );
}
