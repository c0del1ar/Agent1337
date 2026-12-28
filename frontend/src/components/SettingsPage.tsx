import { useEffect, useRef, useState } from "react";
import type { Theme } from "../lib/wails";
import { useFocusTrap } from "../lib/focusTrap";
import { SettingsHeader } from "./settings/SettingsHeader";
import { SettingsSidebar } from "./settings/SettingsSidebar";
import { BasicSettingsTab } from "./settings/tabs/BasicSettingsTab";
import { PerformanceSettingsTab } from "./settings/tabs/PerformanceSettingsTab";
import { ProviderSettingsTab } from "./settings/tabs/ProviderSettingsTab";
import { PolicyEditor, ShellSecurityTab } from "./settings/tabs/ShellSecurityTab";
import { PlatformsSettingsTab } from "./settings/tabs/PlatformsSettingsTab";
import { DesktopSettingsTab } from "./settings/tabs/DesktopSettingsTab";
import { PrivacySettingsTab } from "./settings/tabs/PrivacySettingsTab";
import { useProviderSettings } from "./settings/hooks/useProviderSettings";
import { useSecuritySettings } from "./settings/hooks/useSecuritySettings";
import { usePolicyToggles } from "./settings/hooks/usePolicyToggles";
import { useWorkspaceSettings } from "./settings/hooks/useWorkspaceSettings";
import { useDesktopSettings } from "./settings/hooks/useDesktopSettings";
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
  onOpenLibrarySkills?: () => void;
  onOpenLibraryPlaybooks?: () => void;
  onClose: () => void;
  preferenceError?: string;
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
  onOpenLibrarySkills,
  onOpenLibraryPlaybooks,
  onClose,
  preferenceError,
  onToggleTheme,
  onToggleNativeBypass,
  onToggleShowThinking,
  onToggleSmartAgent,
}: SettingsPageProps) {
  const [activeTab, setActiveTab] = useState(() => resolveCategory(initialTab));
  const [pendingClose, setPendingClose] = useState(false);
  useEffect(() => {
    if (open) setActiveTab(resolveCategory(initialTab));
  }, [open, initialTab]);

  useEffect(() => {
    if (open && initialTab === "playbooks") onOpenLibraryPlaybooks?.();
    if (open && initialTab === "skills") onOpenLibrarySkills?.();
  }, [open, initialTab, onOpenLibraryPlaybooks, onOpenLibrarySkills]);

  const provider = useProviderSettings();
  const security = useSecuritySettings();
  const workspace = useWorkspaceSettings();
  const desktop = useDesktopSettings();
  const policy = usePolicyToggles();

  // Load each domain once per open session. Switching categories must
  // neither discard unsaved fields nor fetch unrelated account data.
  const visited = useRef(new Set<string>());
  useEffect(
    () => () => {
      visited.current = new Set();
    },
    [open],
  );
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
      case "security":
        security.load(alive);
        break;
      case "execution":
        policy.load(alive);
        break;
    }
  }, [open, activeTab]);

  const [mcpDirty, setMcpDirty] = useState(false);
  const secondaryDirty = mcpDirty || security.tools.dirty || security.paths.dirty;
  const requestClose = () => {
    if (provider.isDirty || secondaryDirty) {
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
  }, [open, onClose, provider.isDirty, secondaryDirty, pendingClose]);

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
      if (e.ctrlKey || e.shiftKey || Math.abs(e.deltaX) > Math.abs(e.deltaY)) return;
      const dy =
        e.deltaMode === 1 ? e.deltaY * 16 : e.deltaMode === 2 ? e.deltaY * pane.clientHeight : e.deltaY;
      const canScroll = nav.scrollHeight > nav.clientHeight + 1;
      const atTop = nav.scrollTop <= 0;
      const atBottom = nav.scrollTop + nav.clientHeight >= nav.scrollHeight - 1;
      const navHandles = canScroll && !(dy < 0 && atTop) && !(dy > 0 && atBottom);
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
            aria-label={secondaryDirty ? "Discard unsaved settings" : "Discard unsaved provider changes"}
          >
            <div className="provider-confirm-title">
              {secondaryDirty ? "Discard unsaved settings?" : "Discard unsaved provider changes?"}
            </div>
            <p className="provider-confirm-text">
              Closing Settings discards unsaved edits. Saved changes stay in effect.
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
              <button type="button" className="btn btn--ghost btn--sm" onClick={() => setPendingClose(false)}>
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
                <button
                  className="btn btn--primary"
                  disabled={provider.busy}
                  onClick={provider.startAddProvider}
                >
                  Add provider
                </button>
              )}
            </header>
            {preferenceError && (
              <p className="text-error" role="alert">
                {preferenceError}
              </p>
            )}
            {activeTab === "general" && (
              <BasicSettingsTab
                theme={theme}
                showThinking={showThinking}
                wsInfo={workspace.wsInfo}
                copiedPath={workspace.copiedPath}
                workspaceError={workspace.workspaceError}
                onCopyPath={workspace.copyPath}
                onToggleTheme={onToggleTheme}
                onToggleShowThinking={onToggleShowThinking}
              />
            )}

            {(activeTab === "execution" || activeTab === "platforms") && policy.failed && (
              <p role="alert">
                Could not load preferences.{" "}
                <button className="btn btn--ghost" onClick={() => policy.load(() => true)}>
                  Retry
                </button>
              </p>
            )}
            {activeTab === "execution" && (
              <PerformanceSettingsTab smartAgent={smartAgent} onToggleSmartAgent={onToggleSmartAgent} />
            )}

            {activeTab === "runtime" && <ProviderSettingsTab provider={provider} />}

            {activeTab === "execution" && (
              <ShellSecurityTab
                nativeBypass={nativeBypass}
                onToggleNativeBypass={onToggleNativeBypass}
                disabled={policy.busy}
                computerEnabled={policy.computerEnabled}
                computerMsg={policy.computerMsg}
                toggleComputerControl={policy.toggleComputerControl}
              />
            )}

            {activeTab === "security" && (
              <>
                <PolicyEditor policy={security.tools} />
                <PolicyEditor policy={security.paths} paths />
              </>
            )}

            {(activeTab === "connections" || visited.current.has("connections")) && (
              <div hidden={activeTab !== "connections"}>
                <MCPPanel onDismiss={requestClose} onDirty={setMcpDirty} />
              </div>
            )}

            {activeTab === "platforms" && (
              <PlatformsSettingsTab
                disabled={policy.busy}
                bugHuntingMode={policy.bugHuntingMode}
                bugHuntingMsg={policy.bugHuntingMsg}
                toggleBugHuntingMode={policy.toggleBugHuntingMode}
              />
            )}

            {activeTab === "general" && (
              <DesktopSettingsTab
                desktopPrefs={desktop.desktopPrefs}
                desktopStatus={desktop.desktopStatus}
                desktopError={desktop.desktopError}
                busy={desktop.busy}
                onToggleDesktopPref={desktop.toggleDesktopPref}
              />
            )}

            {activeTab === "security" && <PrivacySettingsTab />}
          </div>
        </main>
      </div>
    </div>
  );
}
