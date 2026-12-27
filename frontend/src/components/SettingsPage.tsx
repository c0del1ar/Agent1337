import { useEffect, useRef, useState } from "react";
import type { Theme } from "../lib/wails";
import { useFocusTrap } from "../lib/focusTrap";
import { SettingsHeader } from "./settings/SettingsHeader";
import { SettingsSidebar } from "./settings/SettingsSidebar";
import { BasicSettingsTab } from "./settings/tabs/BasicSettingsTab";
import { PerformanceSettingsTab } from "./settings/tabs/PerformanceSettingsTab";
import { ProviderSettingsTab } from "./settings/tabs/ProviderSettingsTab";
import { ShellSecurityTab } from "./settings/tabs/ShellSecurityTab";
import { PlatformsSettingsTab } from "./settings/tabs/PlatformsSettingsTab";
import { SkillsSettingsTab } from "./settings/tabs/SkillsSettingsTab";
import { DesktopSettingsTab } from "./settings/tabs/DesktopSettingsTab";
import { PrivacySettingsTab } from "./settings/tabs/PrivacySettingsTab";
import { useProviderSettings } from "./settings/hooks/useProviderSettings";
import { useSecuritySettings } from "./settings/hooks/useSecuritySettings";
import { usePolicyToggles } from "./settings/hooks/usePolicyToggles";
import { useWorkspaceSettings } from "./settings/hooks/useWorkspaceSettings";
import { useSkillsSettings } from "./settings/hooks/useSkillsSettings";
import { useDesktopSettings } from "./settings/hooks/useDesktopSettings";
import { usePrivacySettings } from "./settings/hooks/usePrivacySettings";
import { MCPPanel } from "./MCPPanel";
import { PlaybooksPanel } from "./PlaybooksPanel";
import { BoxIcon, ListIcon } from "./icons";
import type { SettingsTab } from "./settings/types";

export type { SettingsTab } from "./settings/types";

export interface SettingsPageProps {
  open: boolean;
  theme: Theme;
  nativeBypass: boolean;
  showThinking: boolean;
  smartAgent: boolean;
  initialTab?: SettingsTab;
  onClose: () => void;
  onToggleTheme: () => void;
  onToggleNativeBypass: () => void;
  onToggleShowThinking: () => void;
  onToggleSmartAgent: () => void;
}

export function SettingsPage({
  open,
  theme,
  nativeBypass,
  showThinking,
  smartAgent,
  initialTab,
  onClose,
  onToggleTheme,
  onToggleNativeBypass,
  onToggleShowThinking,
  onToggleSmartAgent,
}: SettingsPageProps) {
  const [activeTab, setActiveTab] = useState<SettingsTab>(initialTab ?? "basic");
  useEffect(() => {
    if (open && initialTab) setActiveTab(initialTab);
  }, [open, initialTab]);

  const provider = useProviderSettings();
  const security = useSecuritySettings();
  const workspace = useWorkspaceSettings();
  const skills = useSkillsSettings();
  const desktop = useDesktopSettings();
  const policy = usePolicyToggles();
  const privacy = usePrivacySettings();

  useEffect(() => {
    if (!open) return;
    let alive = true;
    const isAlive = () => alive;
    provider.loadIdentity(isAlive);
    security.load(isAlive);
    workspace.load(isAlive);
    provider.loadCatalog(isAlive);
    skills.load(isAlive);
    desktop.load(isAlive);
    policy.load(isAlive);
    return () => {
      alive = false;
    };
  }, [open]);

  // Support pressing Escape to go back to workspace
  useEffect(() => {
    if (!open) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        onClose();
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [open, onClose]);

  const paneRef = useRef<HTMLElement>(null);
  const navRef = useRef<HTMLElement>(null);
  const pageRef = useRef<HTMLDivElement | null>(null);
  // Settings menutupi seluruh layar, jadi Tab tidak boleh lolos ke
  // workspace di belakangnya.
  useFocusTrap(pageRef, open);

  // A category switch starts at the top — the pane must not keep the
  // previous category's scroll position.
  useEffect(() => {
    if (paneRef.current) paneRef.current.scrollTop = 0;
  }, [activeTab]);

  // The nav is a sibling of the scroll pane (their parents are
  // overflow:hidden), so a wheel over the nav never reaches the content.
  // Forward it whenever the nav can't absorb it itself. Native non-passive
  // listener: React registers onWheel as passive, so preventDefault would
  // be ignored there.
  useEffect(() => {
    const nav = navRef.current;
    const pane = paneRef.current;
    if (!open || !nav || !pane) return;
    const onWheel = (e: WheelEvent) => {
      const dy =
        e.deltaMode === 1 ? e.deltaY * 16 : e.deltaMode === 2 ? e.deltaY * pane.clientHeight : e.deltaY;
      const canScroll = nav.scrollHeight > nav.clientHeight + 1;
      const atTop = nav.scrollTop <= 0;
      const atBottom = nav.scrollTop + nav.clientHeight >= nav.scrollHeight - 1;
      const navHandles =
        canScroll && !(dy < 0 && atTop) && !(dy > 0 && atBottom);
      if (navHandles) return;
      pane.scrollTop += dy;
      e.preventDefault();
    };
    nav.addEventListener("wheel", onWheel, { passive: false });
    return () => nav.removeEventListener("wheel", onWheel);
  }, [open]);

  if (!open) return null;

  return (
    <div
      ref={pageRef}
      className="settings-page"
      role="dialog"
      aria-modal="true"
      aria-label="Settings Page"
      tabIndex={-1}
    >
      <SettingsHeader theme={theme} onClose={onClose} onToggleTheme={onToggleTheme} />

      {/* Main Settings Body */}
      <div className="settings-page-body">
        <SettingsSidebar activeTab={activeTab} onSelectTab={setActiveTab} navRef={navRef} />

        {/* Scrollable Content Container */}
        <main className="settings-content-pane" ref={paneRef}>
          <div className="settings-content-container">
            {activeTab === "basic" && (
              <BasicSettingsTab
                theme={theme}
                showThinking={showThinking}
                wsInfo={workspace.wsInfo}
                copiedPath={workspace.copiedPath}
                onCopyPath={workspace.copyPath}
                onToggleTheme={onToggleTheme}
                onToggleShowThinking={onToggleShowThinking}
              />
            )}

            {activeTab === "performance" && (
              <PerformanceSettingsTab
                smartAgent={smartAgent}
                onToggleSmartAgent={onToggleSmartAgent}
              />
            )}

            {activeTab === "api" && <ProviderSettingsTab provider={provider} />}

            {activeTab === "shell" && (
              <ShellSecurityTab
                nativeBypass={nativeBypass}
                onToggleNativeBypass={onToggleNativeBypass}
                denyList={security.denyList}
                setDenyList={security.setDenyList}
                denyMsg={security.denyMsg}
                savingDeny={security.savingDeny}
                saveDenyList={security.saveDenyList}
                pathDenyList={security.pathDenyList}
                setPathDenyList={security.setPathDenyList}
                pathDenyMsg={security.pathDenyMsg}
                savingPathDeny={security.savingPathDeny}
                savePathDenyList={security.savePathDenyList}
                computerEnabled={policy.computerEnabled}
                computerMsg={policy.computerMsg}
                toggleComputerControl={policy.toggleComputerControl}
              />
            )}

            {/* MCP Servers Card */}
            {activeTab === "mcp" && (
              <section className="settings-card" id="settings-mcp">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}>
                    <span className="settings-card-icon">
                      <BoxIcon size={16} />
                    </span>
                    <span>Model Context Protocol (MCP) Servers</span>
                  </div>
                </div>
                <p className="settings-card-desc">
                  Configure external MCP servers to equip Agent1337 with external tools and
                  resources.
                </p>
                <MCPPanel onDismiss={onClose} />
              </section>
            )}

            {activeTab === "platforms" && (
              <PlatformsSettingsTab
                bugHuntingMode={policy.bugHuntingMode}
                bugHuntingMsg={policy.bugHuntingMsg}
                toggleBugHuntingMode={policy.toggleBugHuntingMode}
              />
            )}

            {activeTab === "skills" && (
              <SkillsSettingsTab
                skillsItems={skills.skillsItems}
                skillsBusy={skills.skillsBusy}
                skillsMsg={skills.skillsMsg}
                toggleSkill={skills.toggleSkill}
                skillsOpenFolder={skills.skillsOpenFolder}
              />
            )}

            {activeTab === "playbooks" && (
              <section className="settings-card" id="settings-playbooks">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}>
                    <span className="settings-card-icon">
                      <ListIcon size={16} />
                    </span>
                    <span>Playbooks</span>
                  </div>
                </div>
                <p className="settings-card-desc">
                  Pre-scripted multi-turn agent execution workflows.
                </p>
                <PlaybooksPanel />
              </section>
            )}

            {activeTab === "desktop" && (
              <DesktopSettingsTab
                desktopPrefs={desktop.desktopPrefs}
                desktopStatus={desktop.desktopStatus}
                desktopError={desktop.desktopError}
                onToggleDesktopPref={desktop.toggleDesktopPref}
              />
            )}

            {activeTab === "privacy" && (
              <PrivacySettingsTab
                exportMsg={privacy.exportMsg}
                onExportAudit={privacy.exportAuditLog}
              />
            )}
          </div>
        </main>
      </div>
    </div>
  );
}
