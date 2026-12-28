import { useEffect, type RefObject } from "react";
import { BoxIcon, GaugeIcon, GlobeIcon, PlugIcon, ShieldIcon, SlidersIcon } from "../icons";
import { categories, type Category } from "./categories";

const groups = [
  ["Application", [["general", SlidersIcon]]],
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
  // Keep a deep-linked category visible in the compact navigation strip.
  useEffect(() => {
    const nav = navRef.current;
    if (!nav) return;
    const reveal = () => {
      if (nav.scrollWidth <= nav.clientWidth) return;
      nav.querySelector('[aria-current="page"]')?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    };
    reveal();
    window.addEventListener("resize", reveal);
    return () => window.removeEventListener("resize", reveal);
  }, [activeTab, navRef]);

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
