import type { RefObject } from "react";
import { BoxIcon, FileTextIcon, GaugeIcon, GlobeIcon, PlugIcon, ShieldIcon, SlidersIcon } from "../icons";
import { categories, type Category } from "./categories";

const groups = [
  ["Application", [["general", SlidersIcon], ["skills", FileTextIcon]]],
  ["AI & connections", [["runtime", PlugIcon], ["connections", BoxIcon]]],
  ["Execution & safety", [["execution", GaugeIcon], ["security", ShieldIcon]]],
  ["Platforms", [["platforms", GlobeIcon]]],
] as const;

interface SettingsSidebarProps {
  activeTab: Category;
  onSelectTab: (tab: Category) => void;
  navRef: RefObject<HTMLElement | null>;
}

export function SettingsSidebar({ activeTab, onSelectTab, navRef }: SettingsSidebarProps) {
  return (
    <nav className="settings-nav-sidebar" aria-label="Settings categories" ref={navRef}>
      {groups.map(([title, items]) => (
        <div key={title} role="group" aria-label={title}>
          <div className="settings-nav-section-title">{title}</div>
          {items.map(([id, Icon]) => (
            <button key={id} type="button"
              className={`settings-nav-item ${activeTab === id ? "is-active" : ""}`}
              aria-current={activeTab === id ? "page" : undefined}
              onClick={() => onSelectTab(id)}>
              <Icon size={14} />
              <span>{categories[id][0]}</span>
            </button>
          ))}
        </div>
      ))}
    </nav>
  );
}
