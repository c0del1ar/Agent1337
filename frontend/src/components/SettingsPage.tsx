import { useEffect, useRef, useState } from "react";
import type { Theme } from "../lib/wails";
import { useFocusTrap } from "../lib/focusTrap";
import { SettingsHeader } from "./settings/SettingsHeader";
import { SettingsSidebar } from "./settings/SettingsSidebar";
import { BasicSettingsTab } from "./settings/tabs/BasicSettingsTab";
import { PerformanceSettingsTab } from "./settings/tabs/PerformanceSettingsTab";
import { ProviderSettingsTab } from "./settings/tabs/ProviderSettingsTab";
import { AccessPolicies, ShellSecurityTab } from "./settings/tabs/ShellSecurityTab";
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
import { categories, resolveCategory } from "./settings/categories";
import "./settings/workspace.css";
import type { SettingsTab } from "./settings/types";

export type { SettingsTab } from "./settings/types";

export interface SettingsPageProps {
  open: boolean;
  theme: Theme;
  nativeBypass: boolean;
  showThinking: boolean;
  smartAgent: boolean;
  initialTab?: SettingsTab;
  /** Legacy deep-link target: Settings → Playbooks now redirects to Library. */
  onOpenLibraryPlaybooks?: () => void;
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
  onOpenLibraryPlaybooks,
  onClose,
  onToggleTheme,
  onToggleNativeBypass,
  onToggleShowThinking,
  onToggleSmartAgent,
}: SettingsPageProps) {
  const [activeTab, setActiveTab] = useState(() => resolveCategory(initialTab));
  const [pendingClose, setPendingClose] = useState(false);
  useEffect(() => {
    if (!open) return;
    if (initialTab === "playbooks") {
      setActiveTab("general");
      onOpenLibraryPlaybooks?.();
      return;
    }
    setActiveTab(resolveCategory(initialTab));
  }, [open, initialTab, onOpenLibraryPlaybooks]);

  const provider = useProviderSettings();
  const security = useSecuritySettings();
  const workspace = useWorkspaceSettings();
  const skills = useSkillsSettings();
  const desktop = useDesktopSettings();
  const policy = usePolicyToggles();
  const privacy = usePrivacySettings();

  // Load each domain once per open session. Switching categories must
  // neither discard unsaved fields nor fetch unrelated account data.
  const visited = useRef(new Set<string>());
  useEffect(() => () => { visited.current = new Set(); }, [open]);
  useEffect(() => {
    const session = visited.current;
    const domain = activeTab === "platforms" ? "execution" : activeTab;
    if (!open || session.has(domain)) return;
    session.add(domain);
    const alive = () => visited.current === session;
    switch (domain) {
      case "general":
        workspace.load(alive);
        desktop.load(alive);
        break;
      case "runtime":
        provider.loadIdentity(alive);
        provider.loadCatalog(alive);
        break;
      case "security": security.load(alive); break;
      case "skills": skills.load(alive); break;
      case "execution": policy.load(alive); break;
    }
  }, [open, activeTab]);

  const requestClose = () => {
    if (provider.isDirty) {
      setPendingClose(true);
      return;
    }
    onClose();
  };

  // Support pressing Escape to go back to workspace, guarding unsaved drafts.
  useEffect(() => {
    if (!open) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      if (pendingClose) {
        setPendingClose(false);
        return;
      }
      requestClose();
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [open, onClose, provider.isDirty, pendingClose]);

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
    if (open && initialTab === "desktop" && activeTab === "general") {
      const target = paneRef.current?.querySelector<HTMLElement>("#settings-desktop");
      target?.scrollIntoView?.({ block: "start" });
      target?.focus();
    }
  }, [activeTab, open, initialTab]);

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
      <SettingsHeader theme={theme} onClose={requestClose} onToggleTheme={onToggleTheme} />

      {/* Main Settings Body */}
      {pendingClose && (
        <div className="settings-confirm-layer" role="presentation">
          <div
            className="provider-confirm"
            role="alertdialog"
            aria-modal="true"
            aria-label="Discard unsaved provider changes"
          >
            <div className="provider-confirm-title">Discard unsaved provider changes?</div>
            <p className="provider-confirm-text">
              Provider settings contain an unsaved draft. Closing now will discard it; the active
              provider is unchanged.
            </p>
            <div className="provider-confirm-actions">
              <button
                type="button"
                className="btn btn--danger btn--sm"
                onClick={() => {
                  provider.discardDraft();
                  setPendingClose(false);
                  onClose();
                }}
              >
                Discard and close
              </button>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                onClick={() => setPendingClose(false)}
              >
                Keep editing
              </button>
            </div>
          </div>
        </div>
      )}
      <div className="settings-page-body">
        <SettingsSidebar activeTab={activeTab} onSelectTab={setActiveTab} navRef={navRef} />

        {/* Scrollable Content Container */}
        <main className="settings-content-pane" ref={paneRef}>
          <div className="settings-content-container">
            <header className="workspace-heading">
              <div>
                <h1>{categories[activeTab][0]}</h1>
                <p>{categories[activeTab][1]}</p>
              </div>
              {activeTab === "runtime" && (
                <button className="btn btn--primary" disabled={provider.busy} onClick={provider.startAddProvider}>Add provider</button>
              )}
            </header>
            {activeTab === "general" && (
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

            {activeTab === "execution" && (
              <PerformanceSettingsTab
                smartAgent={smartAgent}
                onToggleSmartAgent={onToggleSmartAgent}
              />
            )}

            {activeTab === "runtime" && <ProviderSettingsTab provider={provider} />}

            {activeTab === "execution" && (
              <ShellSecurityTab
                nativeBypass={nativeBypass}
                onToggleNativeBypass={onToggleNativeBypass}
                computerEnabled={policy.computerEnabled}
                computerMsg={policy.computerMsg}
                toggleComputerControl={policy.toggleComputerControl}
              />
            )}

            {activeTab === "security" && (
              <AccessPolicies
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
              />
            )}

            {activeTab === "connections" && <MCPPanel onDismiss={requestClose} />}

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

            {activeTab === "general" && (
              <DesktopSettingsTab
                desktopPrefs={desktop.desktopPrefs}
                desktopStatus={desktop.desktopStatus}
                desktopError={desktop.desktopError}
                onToggleDesktopPref={desktop.toggleDesktopPref}
              />
            )}

            {activeTab === "security" && (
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
