import { useEffect, useRef, useState } from "react";
import {
  auditExport,
  desktopGet,
  desktopSave,
  getSettings,
  getWorkspaceInfo,
  pathDenyGet,
  pathDenySet,
  customProviderActivate,
  customProviderDeactivate,
  customProvidersList,
  customProvidersSave,
  providerActivate,
  providerBalance,
  providerGet,
  skillsList,
  skillsOpenFolder,
  skillsToggle,
  parseSetting,
  saveSettings,
  SETTING_BUG_HUNTING,
  SETTING_COMPUTER_ENABLED,
  type SkillInfo,
  providerPresets,
  type ProviderPreset,
  type CustomProvider,
  providerTest,
  toolDenyGet,
  toolDenySet,
  type ProviderAccount,
  type ProviderInfo,
  type Theme,
  type WorkspaceInfo,
  type DesktopPreferences,
  type DesktopStatus,
} from "../lib/wails";
import { useFocusTrap } from "../lib/focusTrap";
import { notifyBugHuntingChanged } from "../lib/bugHuntingStatus";
import { DynamicListField } from "./DynamicFieldList";
import { MCPPanel } from "./MCPPanel";
import { PlatformSessionsPanel } from "./PlatformSessionsPanel";
import { PlaybooksPanel } from "./PlaybooksPanel";
import {
  ArrowLeftIcon,
  BoxIcon,
  EyeIcon,
  EyeOffIcon,
  GaugeIcon,
  GlobeIcon,
  LayersIcon,
  ListIcon,
  MoonIcon,
  PlugIcon,
  PlusIcon,
  ShieldIcon,
  SlidersIcon,
  SunIcon,
  TerminalIcon,
  FileTextIcon,
  XIcon,
} from "./icons";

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

export type SettingsTab =
  | "basic"
  | "performance"
  | "api"
  | "shell"
  | "mcp"
  | "platforms"
  | "playbooks"
  | "skills"
  | "privacy"
  | "desktop";

function formatCredits(n: number): string {
  if (Number.isInteger(n)) return n.toLocaleString();
  return n.toLocaleString(undefined, { maximumFractionDigits: 2 });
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
  const [info, setInfo] = useState<ProviderInfo | null>(null);
  const [account, setAccount] = useState<ProviderAccount | null>(null);
  const [balanceMsg, setBalanceMsg] = useState<string | null>(null);
  const [apiKey, setApiKey] = useState("");
  const [activating, setActivating] = useState(false);
  const [saved, setSaved] = useState<{ kind: "ok" | "warn" | "error"; msg: string } | null>(null);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<string | null>(null);
  const [exportMsg, setExportMsg] = useState<string | null>(null);
  const [denyList, setDenyList] = useState<string[]>([]);
  const [denyMsg, setDenyMsg] = useState<{ kind: "ok" | "error"; msg: string } | null>(null);
  const [savingDeny, setSavingDeny] = useState(false);
  const [pathDenyList, setPathDenyList] = useState<string[]>([]);
  const [pathDenyMsg, setPathDenyMsg] = useState<{ kind: "ok" | "error"; msg: string } | null>(null);
  const [savingPathDeny, setSavingPathDeny] = useState(false);
  const [wsInfo, setWsInfo] = useState<WorkspaceInfo | null>(null);
  /** Skills (opt-in/out + usage). */
  const [skillsItems, setSkillsItems] = useState<SkillInfo[]>([]);
  const [skillsBusy, setSkillsBusy] = useState("");
  const [copiedPath, setCopiedPath] = useState(false);
  /** Custom providers (BYO endpoint). */
  const [customs, setCustoms] = useState<CustomProvider[]>([]);
  const [customActive, setCustomActive] = useState("");
  /** Master-detail provider views (ZCode-style). */
  const [providerView, setProviderView] = useState<
    { kind: "builtin" } | { kind: "custom"; id: string } | { kind: "add" }
  >({ kind: "builtin" });
  const [providerDraft, setProviderDraft] = useState({ name: "", baseUrl: "", apiKey: "", model: "" });
  const [showProviderKey, setShowProviderKey] = useState(false);
  const [savingProvider, setSavingProvider] = useState(false);
  const [cpName, setCpName] = useState("");
  const [cpUrl, setCpUrl] = useState("");
  const [cpKey, setCpKey] = useState("");
  const [cpMsg, setCpMsg] = useState<{ kind: "ok" | "error"; msg: string } | null>(null);
  const [presets, setPresets] = useState<ProviderPreset[]>([]);
  const [cpModel, setCpModel] = useState("");
  /** Opt-in: preset terpilih + form inline-nya. */
  const [pickedPreset, setPickedPreset] = useState<ProviderPreset | null>(null);
  const [presetKey, setPresetKey] = useState("");
  const [presetModel, setPresetModel] = useState("");
  const [presetBusy, setPresetBusy] = useState(false);
  const [cpBusy, setCpBusy] = useState("");
  const [desktopPrefs, setDesktopPrefs] = useState<DesktopPreferences>({ notifications: false, closeToTray: false, startAtLogin: false });
  const [desktopStatus, setDesktopStatus] = useState<DesktopStatus | null>(null);
  const [desktopError, setDesktopError] = useState("");
  /** Mode Bug Hunting Platform global (workspace-wide). */
  const [bugHuntingMode, setBugHuntingMode] = useState(false);
  const [bugHuntingMsg, setBugHuntingMsg] = useState<{ kind: "ok" | "error"; msg: string } | null>(null);
  /** Opt-in kontrol komputer (computer_* tools). */
  const [computerEnabled, setComputerEnabled] = useState(false);
  const [computerMsg, setComputerMsg] = useState<{ kind: "ok" | "error"; msg: string } | null>(null);

  useEffect(() => {
    if (!open) return;
    providerGet().then((p) => {
      if (p) setInfo(p);
    });
    refreshBalance();
    setDenyMsg(null);
    toolDenyGet().then((patterns) => setDenyList(patterns));
    pathDenyGet().then((patterns) => setPathDenyList(patterns));
    getWorkspaceInfo().then((w) => w && setWsInfo(w));
    customProvidersList().then((r) => {
      setCustoms(r.list ?? []);
      setCustomActive(r.active);
    });
    providerPresets().then(setPresets);
    skillsList().then(setSkillsItems);
    desktopGet().then((view) => {
      if (view) {
        setDesktopPrefs(view.preferences);
        setDesktopStatus(view.status);
      }
    });
    getSettings().then((settings) => {
      setBugHuntingMode(parseSetting(settings[SETTING_BUG_HUNTING]) === "true");
      setComputerEnabled(parseSetting(settings[SETTING_COMPUTER_ENABLED]) === "true");
    });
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

  const refreshBalance = () => {
    setBalanceMsg(null);
    providerBalance()
      .then((a) => {
        if (a) setAccount(a);
      })
      .catch((err) => {
        setAccount(null);
        setBalanceMsg(String(err).replace(/^Error:\s*/, ""));
      });
  };

  // Opt-in satu langkah: tambah provider dari preset lalu aktifkan.
  // Sudah pernah ditambahkan → langsung aktifkan.
  const addPresetAndActivate = async () => {
    if (!pickedPreset || presetBusy) return;
    setPresetBusy(true);
    setCpMsg(null);
    try {
      const existing = customs.find(
        (c) => c.baseUrl === pickedPreset.baseUrl && c.name === pickedPreset.name,
      );
      let id = existing?.id ?? "";
      if (id) {
        // Sudah ada: aktifkan apa adanya — key/model tersimpan menang,
        // jangan ditimpa field form yang kosong.
        const cp = await customProviderActivate(id);
        const next = await providerGet();
        if (next) setInfo(next);
        await reloadCustoms();
        setPickedPreset(null);
        setPresetKey("");
        setPresetModel("");
        setCpMsg({ kind: "ok", msg: "Active — " + cp.name + " (model: " + (cp.model || "?") + ")" });
        setPresetBusy(false);
        return;
      }
      if (!id) {
        const saved = await customProvidersSave([
          ...customs,
          {
            id: "",
            name: pickedPreset.name,
            baseUrl: pickedPreset.baseUrl,
            apiKey: presetKey.trim(),
            model: (presetModel.trim() || pickedPreset.defaultModel || "").trim(),
          },
        ]);
        const added = (saved.list ?? []).find(
          (c) => c.baseUrl === pickedPreset.baseUrl && c.name === pickedPreset.name,
        );
        id = added?.id ?? "";
      }
      if (!id) throw new Error("provider not saved");
      const cp = await customProviderActivate(id);
      const next = await providerGet();
      if (next) setInfo(next);
      await reloadCustoms();
      setPickedPreset(null);
      setPresetKey("");
      setPresetModel("");
      setCpMsg({ kind: "ok", msg: `Active — ${cp.name} (model: ${cp.model || "?"})` });
    } catch (err) {
      setCpMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setPresetBusy(false);
    }
  };

  const reloadCustoms = async () => {
    const r = await customProvidersList();
    setCustoms(r.list ?? []);
    setCustomActive(r.active);
  };

  const addCustom = async () => {
    setCpMsg(null);
    setCpBusy("add");
    try {
      await customProvidersSave([
        ...customs,
        {
          id: "",
          name: cpName.trim(),
          baseUrl: cpUrl.trim(),
          apiKey: cpKey.trim(),
          model: cpModel.trim(),
        },
      ]);
      setCpName("");
      setCpUrl("");
      setCpKey("");
      setCpModel("");
      await reloadCustoms();
      setCpMsg({ kind: "ok", msg: "Provider saved — activate it below." });
    } catch (err) {
      setCpMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setCpBusy("");
    }
  };

  /** Buka detail provider custom: view + draft dari data tersimpan. */
  const openCustom = (id: string) => {
    const c = customs.find((x) => x.id === id);
    setProviderView({ kind: "custom", id });
    setProviderDraft({
      name: c?.name ?? "",
      baseUrl: c?.baseUrl ?? "",
      // Never prefill a stored credential: leave blank to keep the existing
      // key, or type a replacement. The backend preserves empty/masked values.
      apiKey: "",
      model: c?.model ?? "",
    });
    setShowProviderKey(false);
  };

  /** Simpan hasil edit detail ke list custom (id tetap — status aktif
      ikut terjaga), lalu refresh daftar + info provider aktif. */
  const saveProviderDraft = async () => {
    if (providerView.kind !== "custom") return;
    const id = providerView.id;
    setSavingProvider(true);
    try {
      const next = customs.map((c) =>
        c.id === id
          ? {
              ...c,
              name: providerDraft.name.trim(),
              baseUrl: providerDraft.baseUrl.trim(),
              apiKey: providerDraft.apiKey,
              model: providerDraft.model.trim() || undefined,
            }
          : c,
      );
      await customProvidersSave(next);
      const r = await customProvidersList();
      setCustoms(r.list ?? []);
      setCustomActive(r.active);
      const p = await providerGet();
      if (p) setInfo(p);
      setSaved({ kind: "ok", msg: "Provider saved." });
    } catch (err) {
      setSaved({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setSavingProvider(false);
    }
  };

  const removeCustom = async (id: string) => {
    setCpMsg(null);
    try {
      await customProvidersSave(customs.filter((c) => c.id !== id));
      if (customActive === id) setCustomActive("");
      await reloadCustoms();
    } catch (err) {
      setCpMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    }
  };

  const activateCustom = async (id: string) => {
    setCpMsg(null);
    setCpBusy(id);
    try {
      const cp = await customProviderActivate(id);
      await reloadCustoms();
      const next = await providerGet();
      if (next) setInfo(next);
      setCpMsg({ kind: "ok", msg: `Active — ${cp.name} (model: ${cp.model || "?"})` });
    } catch (err) {
      setCpMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setCpBusy("");
    }
  };

  const deactivateCustom = async () => {
    setCpMsg(null);
    setCpBusy("off");
    try {
      await customProviderDeactivate();
      await reloadCustoms();
      const next = await providerGet();
      if (next) setInfo(next);
      setCpMsg({ kind: "ok", msg: "Back to the Agent1337 API." });
    } catch (err) {
      setCpMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setCpBusy("");
    }
  };

  const toggleSkill = async (name: string, enabled: boolean) => {
    setSkillsBusy(name);
    try {
      setSkillsItems(await skillsToggle(name, enabled));
    } catch (err) {
      setCpMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setSkillsBusy("");
    }
  };

  const toggleBugHuntingMode = async () => {
    const next = !bugHuntingMode;
    setBugHuntingMode(next);
    setBugHuntingMsg(null);
    try {
      await saveSettings({ [SETTING_BUG_HUNTING]: next ? "true" : "false" });
      notifyBugHuntingChanged();
      setBugHuntingMsg({
        kind: "ok",
        msg: next ? "Bug Hunting Platform mode enabled globally." : "Bug Hunting Platform mode disabled — neutral toolkit.",
      });
    } catch (err) {
      setBugHuntingMode(!next);
      const detail = String(err).replace(/^Error:\s*/, "");
      setBugHuntingMsg({
        kind: "error",
        msg: `Could not save Bug Hunting mode. Check workspace storage and retry (${detail}).`,
      });
    }
  };

  const toggleComputerControl = async () => {
    const next = !computerEnabled;
    if (next) {
      const ok = window.confirm(
        "Enable computer control? The agent will be able to see your screen and control the mouse and keyboard on this computer. Actions are high risk and ask for approval unless the conversation runs in Full Access mode. All actions are audited.",
      );
      if (!ok) return;
    }
    setComputerEnabled(next);
    setComputerMsg(null);
    try {
      await saveSettings({ [SETTING_COMPUTER_ENABLED]: next ? "true" : "false" });
      notifyBugHuntingChanged();
      setComputerMsg({
        kind: "ok",
        msg: next
          ? "Computer control enabled — computer-control tools are callable (approval-gated in Standard/Cautious; skipped in Full Access; audited)."
          : "Computer control disabled.",
      });
    } catch (err) {
      setComputerEnabled(!next);
      const detail = String(err).replace(/^Error:\s*/, "");
      setComputerMsg({
        kind: "error",
        msg: `Could not save computer control. Check workspace storage and retry (${detail}).`,
      });
    }
  };

  if (!open) return null;

  const activate = async () => {
    setActivating(true);
    setSaved(null);
    try {
      const next = await providerActivate(apiKey.trim());
      setInfo(next);
      setApiKey("");
      setSaved({ kind: "ok", msg: `Activated — model: ${next.model || "?"}` });
      refreshBalance();
    } catch (err) {
      setSaved({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setActivating(false);
    }
  };

  const test = async () => {
    setTesting(true);
    setTestResult(null);
    try {
      const res = await providerTest();
      setTestResult(
        res.ok
          ? `OK — ${res.latencyMs} ms`
          : `Failed: ${res.error ?? "unknown"}`,
      );
    } finally {
      setTesting(false);
    }
  };

  const saveDenyList = async () => {
    setSavingDeny(true);
    setDenyMsg(null);
    try {
      const patterns = denyList
        .map((p) => p.trim())
        .filter((p) => p && !p.startsWith("#"));
      const saved = await toolDenySet(patterns);
      setDenyList(saved);
      setDenyMsg({
        kind: "ok",
        msg: saved.length
          ? `Saved — ${saved.length} pattern${saved.length > 1 ? "s" : ""} active.`
          : "Saved — deny list is empty.",
      });
    } catch (err) {
      setDenyMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setSavingDeny(false);
    }
  };

  const savePathDenyList = async () => {
    setSavingPathDeny(true);
    setPathDenyMsg(null);
    try {
      const patterns = pathDenyList
        .map((p) => p.trim())
        .filter((p) => p && !p.startsWith("#"));
      const saved = await pathDenySet(patterns);
      setPathDenyList(saved);
      setPathDenyMsg({
        kind: "ok",
        msg: saved.length
          ? `Saved — ${saved.length} protected path${saved.length > 1 ? "s" : ""} active.`
          : "Saved — protected paths list is empty.",
      });
    } catch (err) {
      setPathDenyMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setSavingPathDeny(false);
    }
  };

  const balanceLine = account
    ? account.creditBalance !== undefined && account.creditBalance !== null
      ? `${formatCredits(account.creditBalance)} credits`
      : "balance not reported"
    : null;

  const usageLine =
    account?.usage &&
    (account.usage.requests ||
      account.usage.creditsUsed !== undefined ||
      account.usage.tokensIn ||
      account.usage.tokensOut)
      ? `Used: ${[
          account.usage.requests ? `${account.usage.requests} requests` : null,
          account.usage.creditsUsed !== undefined ? `${formatCredits(account.usage.creditsUsed)} credits` : null,
          account.usage.tokensIn ? `${account.usage.tokensIn} tok in` : null,
          account.usage.tokensOut ? `${account.usage.tokensOut} tok out` : null,
        ]
          .filter(Boolean)
          .join(" · ")}`
      : null;

  return (
    <div
      ref={pageRef}
      className="settings-page"
      role="dialog"
      aria-modal="true"
      aria-label="Settings Page"
      tabIndex={-1}
    >
      {/* Top Header Bar */}
      <header className="settings-page-header">
        <div className="settings-page-header-left">
          <button
            type="button"
            className="settings-back-btn"
            onClick={onClose}
            title="Back to workspace (Esc)"
            aria-label="Back to workspace"
          >
            <ArrowLeftIcon size={16} />
            <span>Back to Workspace</span>
            <kbd className="settings-back-kbd mono">Esc</kbd>
          </button>
          <div className="settings-page-title-group">
            <SlidersIcon size={16} />
            <span className="settings-page-title">Settings &amp; Configuration</span>
          </div>
        </div>

        <div className="settings-page-header-right">
          <button
            type="button"
            className="btn btn--ghost"
            onClick={onToggleTheme}
            title={`Switch to ${theme === "dark" ? "light" : "dark"} theme`}
          >
            {theme === "dark" ? <SunIcon size={14} /> : <MoonIcon size={14} />}
            <span>{theme === "dark" ? "Light theme" : "Dark theme"}</span>
          </button>
        </div>
      </header>

      {/* Main Settings Body */}
      <div className="settings-page-body">
        {/* Navigation Sidebar */}
        <nav className="settings-nav-sidebar" aria-label="Settings categories" ref={navRef}>
          <div className="settings-nav-section-title">Categories</div>
          <button
            type="button"
            className={`settings-nav-item ${activeTab === "basic" ? "is-active" : ""}`}
            aria-current={activeTab === "basic" ? "page" : undefined}
            onClick={() => setActiveTab("basic")}
          >
            <SlidersIcon size={14} />
            <span>Basic Settings</span>
          </button>
          <button
            type="button"
            className={`settings-nav-item ${activeTab === "performance" ? "is-active" : ""}`}
            aria-current={activeTab === "performance" ? "page" : undefined}
            onClick={() => setActiveTab("performance")}
          >
            <GaugeIcon size={14} />
            <span>Performance</span>
          </button>
          <button
            type="button"
            className={`settings-nav-item ${activeTab === "api" ? "is-active" : ""}`}
            aria-current={activeTab === "api" ? "page" : undefined}
            onClick={() => setActiveTab("api")}
          >
            <PlugIcon size={14} />
            <span>API &amp; Provider</span>
          </button>
          <button
            type="button"
            className={`settings-nav-item ${activeTab === "shell" ? "is-active" : ""}`}
            aria-current={activeTab === "shell" ? "page" : undefined}
            onClick={() => setActiveTab("shell")}
          >
            <TerminalIcon size={14} />
            <span>Shell &amp; Security</span>
          </button>
          <button
            type="button"
            className={`settings-nav-item ${activeTab === "mcp" ? "is-active" : ""}`}
            aria-current={activeTab === "mcp" ? "page" : undefined}
            onClick={() => setActiveTab("mcp")}
          >
            <BoxIcon size={14} />
            <span>MCP Servers</span>
          </button>
          <button
            type="button"
            className={`settings-nav-item ${activeTab === "platforms" ? "is-active" : ""}`}
            aria-current={activeTab === "platforms" ? "page" : undefined}
            onClick={() => setActiveTab("platforms")}
          >
            <GlobeIcon size={14} />
            <span>Bug Hunting Platform</span>
          </button>
          <button
            type="button"
            className={`settings-nav-item ${activeTab === "playbooks" ? "is-active" : ""}`}
            aria-current={activeTab === "playbooks" ? "page" : undefined}
            onClick={() => setActiveTab("playbooks")}
          >
            <ListIcon size={14} />
            <span>Playbooks</span>
          </button>
          <button
            type="button"
            className={`settings-nav-item ${activeTab === "skills" ? "is-active" : ""}`}
            aria-current={activeTab === "skills" ? "page" : undefined}
            onClick={() => setActiveTab("skills")}
          >
            <FileTextIcon size={14} />
            <span>Skills</span>
          </button>
          <button
            type="button"
            className={`settings-nav-item ${activeTab === "privacy" ? "is-active" : ""}`}
            aria-current={activeTab === "privacy" ? "page" : undefined}
            onClick={() => setActiveTab("privacy")}
          >
            <ShieldIcon size={14} />
            <span>Privacy &amp; Audit</span>
          </button>
          <button
            type="button"
            className={`settings-nav-item ${activeTab === "desktop" ? "is-active" : ""}`}
            aria-current={activeTab === "desktop" ? "page" : undefined}
            onClick={() => setActiveTab("desktop")}
          >
            <SlidersIcon size={14} />
            <span>Desktop</span>
          </button>
        </nav>

        {/* Scrollable Content Container */}
        <main className="settings-content-pane" ref={paneRef}>
          <div className="settings-content-container">
            {/* Basic Settings: workspace info + appearance (the general tab) */}
            {activeTab === "basic" && (
              <>
                <section className="settings-card" id="settings-basic-info">
                  <div className="settings-card-head">
                    <div className="settings-card-title" role="heading" aria-level={2}>
                      <span className="settings-card-icon">
                        <SlidersIcon size={16} />
                      </span>
                      <span>Workspace &amp; App Info</span>
                    </div>
                  </div>

                  <div className="storage-metrics-grid">
                    <div className="storage-metric-card">
                      <span className="storage-metric-label">SQLite Database (app.db)</span>
                      <span className="storage-metric-val mono">
                        {wsInfo?.dbSizeBytes !== undefined ? (
                          wsInfo.dbSizeBytes < 1024
                            ? `${wsInfo.dbSizeBytes} B`
                            : wsInfo.dbSizeBytes < 1024 * 1024
                            ? `${(wsInfo.dbSizeBytes / 1024).toFixed(1)} KB`
                            : `${(wsInfo.dbSizeBytes / (1024 * 1024)).toFixed(2)} MB`
                        ) : (
                          "Loading…"
                        )}
                      </span>
                      <span className="storage-metric-sub">
                        WAL Mode · Auto-Compaction Active
                      </span>
                    </div>

                    <div className="storage-metric-card">
                      <span className="storage-metric-label">Audit Trail Log</span>
                      <span className="storage-metric-val mono">workspace/audit/</span>
                      <span className="storage-metric-sub">
                        SHA-256 Hash Chained · Append-Only
                      </span>
                    </div>

                    <div className="storage-metric-card">
                      <span className="storage-metric-label">Active Workspace Root</span>
                      <div className="storage-metric-path mono" title={wsInfo?.path || ""}>
                        {wsInfo?.path || "Loading…"}
                      </div>
                      {wsInfo?.path && (
                        <button
                          type="button"
                          className="btn btn--ghost zcode-btn-sm settings-metric-copy"
                          onClick={() => {
                            navigator.clipboard?.writeText(wsInfo.path).then(() => {
                              setCopiedPath(true);
                              setTimeout(() => setCopiedPath(false), 2000);
                            });
                          }}
                        >
                          {copiedPath ? "Copied Path!" : "Copy Path"}
                        </button>
                      )}
                    </div>
                  </div>
                </section>

                <section className="settings-card" id="settings-appearance">
                  <div className="settings-card-head">
                    <div className="settings-card-title" role="heading" aria-level={2}>
                      <span className="settings-card-icon">
                        <SunIcon size={16} />
                      </span>
                      <span>Appearance &amp; UI</span>
                    </div>
                  </div>

                  <div className="settings-sublabel">Theme</div>
                  <div className="settings-segmented" role="radiogroup" aria-label="Theme">
                    <button
                      type="button"
                      role="radio"
                      aria-checked={theme === "dark"}
                      className={`btn ${theme === "dark" ? "is-selected" : ""}`}
                      onClick={() => theme !== "dark" && onToggleTheme()}
                    >
                      Dark
                    </button>
                    <button
                      type="button"
                      role="radio"
                      aria-checked={theme === "light"}
                      className={`btn ${theme === "light" ? "is-selected" : ""}`}
                      onClick={() => theme !== "light" && onToggleTheme()}
                    >
                      Light
                    </button>
                  </div>

                  <div className="settings-sublabel">Zoom</div>
                  <p className="settings-note text-muted">
                    Zoom the interface with <kbd className="shortcut-kbd mono">Ctrl</kbd>{" "}
                    <kbd className="shortcut-kbd mono">+</kbd> /{" "}
                    <kbd className="shortcut-kbd mono">-</kbd> and reset with{" "}
                    <kbd className="shortcut-kbd mono">Ctrl</kbd>{" "}
                    <kbd className="shortcut-kbd mono">0</kbd> — 50% to 200%, just like a browser.
                  </p>

                  <div className="settings-sublabel">Model Thinking Output</div>
                  <div className="settings-row">
                    <div className="settings-row-text">
                      <div className="settings-row-title">Show thought process</div>
                      <div className="settings-row-desc">
                        Streams the model&apos;s reasoning into a live “Thought process” block and
                        keeps it in message history. Thinking models emit this continuously; on
                        long turns it can make the window feel sluggish, so turning it off keeps
                        the same answers without the extra rendering. Reasoning is still stored
                        locally and reappears when you turn this back on.
                      </div>
                    </div>
                    <div className="settings-switch-group">
                      <span
                        className={`settings-switch-state ${showThinking ? "is-on" : "is-off"}`}
                      >
                        {showThinking ? "On" : "Off"}
                      </span>
                      <button
                        type="button"
                        role="switch"
                        aria-checked={showThinking}
                        className="settings-switch"
                        onClick={onToggleShowThinking}
                        aria-label="Show model thinking output"
                      >
                        <span className="settings-switch-track">
                          <span className="settings-switch-thumb" />
                        </span>
                      </button>
                    </div>
                  </div>
                </section>
              </>
            )}

            {/* Performance: resource budget while tools run */}
            {activeTab === "performance" && (
              <>
                <section className="settings-card" id="settings-performance">
                  <div className="settings-card-head">
                    <div className="settings-card-title" role="heading" aria-level={2}>
                      <span className="settings-card-icon">
                        <GaugeIcon size={16} />
                      </span>
                      <span>Resource Usage</span>
                    </div>
                    {smartAgent && (
                      <span className="pill pill--ok mono settings-card-pill">Active</span>
                    )}
                  </div>
                  <p className="settings-card-desc">
                    Scanning is network-bound, so most of the load this app creates is
                    concurrency: parallel tool calls, parallel workers, and a stream of
                    UI updates. Smart Agent lowers all three so the rest of your machine
                    stays responsive. Results are identical — they just arrive a little
                    more gradually.
                  </p>

                  <div className="settings-row">
                    <div className="settings-row-text">
                      <div className="settings-row-title">Smart Agent</div>
                      <div className="settings-row-desc">
                        Caps per-tool concurrency at 2 (instead of up to 50 for{" "}
                        <span className="mono">web_fuzz</span>), runs at most 2 tool calls at
                        once, limits multi-agent to 3 live workers, and throttles UI stream
                        updates to about 8 per second. Turn it on when you are working
                        alongside a scan, on battery, or on a low-core machine.
                      </div>
                    </div>
                    <div className="settings-switch-group">
                      <span className={`settings-switch-state ${smartAgent ? "is-on" : "is-off"}`}>
                        {smartAgent ? "On" : "Off"}
                      </span>
                      <button
                        type="button"
                        role="switch"
                        aria-checked={smartAgent}
                        className="settings-switch"
                        onClick={onToggleSmartAgent}
                        aria-label="Smart Agent resource saving"
                      >
                        <span className="settings-switch-track">
                          <span className="settings-switch-thumb" />
                        </span>
                      </button>
                    </div>
                  </div>
                </section>

                <section className="settings-card" id="settings-performance-detail">
                  <div className="settings-card-head">
                    <div className="settings-card-title" role="heading" aria-level={2}>
                      <span className="settings-card-icon">
                        <SlidersIcon size={16} />
                      </span>
                      <span>What changes</span>
                    </div>
                  </div>
                  <div className="settings-sublabel">Active budget</div>
                  <div className="settings-kv-list">
                    <div className="settings-kv">
                      <span className="settings-kv-key">Per-tool concurrency</span>
                      <span className="settings-kv-val mono">
                        {smartAgent ? "2" : "tool default (up to 50)"}
                      </span>
                    </div>
                    <div className="settings-kv">
                      <span className="settings-kv-key">Parallel tool calls</span>
                      <span className="settings-kv-val mono">{smartAgent ? "2" : "4"}</span>
                    </div>
                    <div className="settings-kv">
                      <span className="settings-kv-key">Live agents</span>
                      <span className="settings-kv-val mono">{smartAgent ? "3" : "10"}</span>
                    </div>
                    <div className="settings-kv">
                      <span className="settings-kv-key">Stream update rate</span>
                      <span className="settings-kv-val mono">
                        {smartAgent ? "~8 / s" : "~20 / s"}
                      </span>
                    </div>
                    <div className="settings-kv">
                      <span className="settings-kv-key">Task event flush</span>
                      <span className="settings-kv-val mono">
                        {smartAgent ? "500 ms" : "200 ms"}
                      </span>
                    </div>
                  </div>
                  <p className="settings-card-desc settings-card-desc--tight">
                    Changes apply to the next turn; a scan already running keeps its current
                    workers. Tool calls you ask for directly from the tool panel use the same
                    limit.
                  </p>
                </section>
              </>
            )}

            {/* Providers — master-detail (ZCode-style): list kiri, form kanan */}
            {(activeTab === "api") && (
              <>
                <div className="settings-page-head">
                  <div>
                    <div className="settings-page-title">Providers</div>
                    <p className="settings-page-desc">
                      Registered API forms and custom OpenAI-compatible endpoints — the active
                      provider routes every new conversation.
                    </p>
                  </div>
                  <button
                    type="button"
                    className="btn btn--primary"
                    onClick={() => {
                      setProviderView({ kind: "add" });
                      setCpName("");
                      setCpUrl("");
                      setCpKey("");
                      setCpModel("");
                    }}
                  >
                    <PlusIcon size={14} />
                    <span>Add provider</span>
                  </button>
                </div>

                <div className="providers-layout">
                  {/* master list */}
                  <aside className="providers-list">
                    <div className="section-label">Registered</div>
                    <button
                      type="button"
                      className={`provider-row ${providerView.kind === "builtin" ? "is-selected" : ""}`}
                      onClick={() => setProviderView({ kind: "builtin" })}
                    >
                      <span className="provider-row-name">Agent1337 Developer API</span>
                      <span
                        className={`provider-dot ${!info?.custom && info?.hasKey ? "is-on" : ""}`}
                        title={!info?.custom && info?.hasKey ? "Active" : "Not active"}
                      />
                    </button>
                    <div className="section-label">Custom providers</div>
                    {customs.map((c) => (
                      <button
                        key={c.id}
                        type="button"
                        className={`provider-row ${
                          providerView.kind === "custom" && providerView.id === c.id ? "is-selected" : ""
                        }`}
                        onClick={() => openCustom(c.id)}
                      >
                        <span className="provider-row-name">{c.name}</span>
                        <span
                          className={`provider-dot ${customActive === c.id ? "is-on" : ""}`}
                          title={customActive === c.id ? "Active" : "Inactive"}
                        />
                      </button>
                    ))}
                    {customs.length === 0 && (
                      <p className="provider-list-empty">No custom providers yet — use Add provider.</p>
                    )}
                  </aside>

                  {/* detail pane */}
                  <div className="provider-detail">
                    {providerView.kind === "builtin" && (
                      <>
                        <div className="provider-detail-head">
                          <span className="provider-detail-name">Agent1337 Developer API</span>
                          {info?.hasKey ? (
                            <span className="pill pill--ok mono">Active</span>
                          ) : (
                            <span className="pill pill--muted mono">not set</span>
                          )}
                        </div>
                        <div className="settings-rows">
                          <div className="settings-row">
                            <div className="settings-row-text">
                              <div className="settings-row-title">Endpoint</div>
                              <div className="settings-row-desc">
                                {info?.custom ? (
                                  <>
            Custom — <span className="mono">{info.customName}</span>{" "}
            <span className="mono">{info.baseUrl}</span>
                                  </>
                                ) : (
                                  <>
            Agent1337 — <span className="mono">{info?.baseUrl || "…"}</span>
                                  </>
                                )}
                                {info?.model ? (
                                  <> · model <span className="mono">{info.model}</span></>
                                ) : null}
                              </div>
                            </div>
                          </div>

                          <div className="settings-row">
                            <div className="settings-row-text">
                              <div className="settings-row-title">API key</div>
                              <div className="settings-row-desc">
                                {info?.hasKey ? (
                                  <>
            Stored <span className="mono">{info.keyMask}</span>
                                    {info.fromEnv ? " · from env" : ""} — paste a new key to re-activate.
                                  </>
                                ) : (
                                  "Paste your key to activate the built-in Developer API."
                                )}
                              </div>
                            </div>
                            <div className="settings-row-control">
                              <input
                                className="input settings-input mono"
                                type="password"
                                placeholder="sk-…"
                                aria-label="Developer API key"
                                value={apiKey}
                                onChange={(e) => setApiKey(e.target.value)}
                                onKeyDown={(e) => {
                                  if (e.key === "Enter" && apiKey.trim()) void activate();
                                }}
                              />
                              <button
                                type="button"
                                className="btn btn--primary btn--sm"
                                onClick={activate}
                                disabled={activating || !apiKey.trim()}
                              >
                                {activating ? "…" : "Activate"}
                              </button>
                              <button
                                type="button"
                                className="btn btn--ghost btn--sm"
                                onClick={test}
                                disabled={testing}
                                title="Test the active provider connection"
                              >
                                {testing ? "…" : "Test"}
                              </button>
                            </div>
                          </div>

                          <div className="settings-row">
                            <div className="settings-row-text">
                              <div className="settings-row-title">Credits &amp; usage</div>
                              <div className="settings-row-desc">
                                {balanceLine ? (
                                  <>
                                    Balance: <strong>{balanceLine}</strong>
                                    {usageLine ? <> — {usageLine}</> : null}
                                  </>
                                ) : (
                                  <>
                                    {balanceMsg ??
                                      (info?.hasKey
                                        ? "Loading balance…"
                                        : "Not activated yet — paste your developer API key above.")}
                                  </>
                                )}
                              </div>
                            </div>
                            <div className="settings-row-control">
                              <button
                                type="button"
                                className="btn btn--ghost btn--sm"
                                onClick={refreshBalance}
                                title="Refresh balance and usage"
                              >
                                Refresh
                              </button>
                            </div>
                          </div>
                        </div>

                        {saved && (
                          <p
                            className={`settings-feedback ${
                              saved.kind === "ok" ? "text-ok" : saved.kind === "warn" ? "text-warn" : "text-error"
                            }`}
                          >
                            {saved.msg}
                          </p>
                        )}
                        {testResult && (
                          <p
                            className={`settings-feedback ${
                              testResult.startsWith("OK") ? "text-ok" : "text-error"
                            }`}
                          >
                            {testResult}
                          </p>
                        )}
                        <p className="text-muted settings-note">
                          The key is stored locally in the app settings (plaintext, S11) and sent as a
                          Bearer token to the gateway only. It is never logged, never placed in the audit
                          trail, and never leaves the machine except to the endpoint above.
                        </p>
                      </>
                    )}

                    {providerView.kind === "custom" && (
                      <>
                        <div className="provider-detail-head">
                          <span className="provider-detail-name">{providerDraft.name || "Provider"}</span>
                          {customActive === providerView.id ? (
                            <span className="pill pill--ok mono">Active</span>
                          ) : (
                            <span className="pill pill--muted mono">inactive</span>
                          )}
                        </div>
                        <div className="provider-form">
                          <label className="field">
                            <span>Name</span>
                            <input
                              className="input settings-input"
                              value={providerDraft.name}
                              aria-label="Provider name"
                              onChange={(e) => setProviderDraft({ ...providerDraft, name: e.target.value })}
                            />
                          </label>
                          <label className="field">
                            <span>Base URL</span>
                            <input
                              className="input settings-input mono"
                              value={providerDraft.baseUrl}
                              aria-label="Provider base URL"
                              onChange={(e) => setProviderDraft({ ...providerDraft, baseUrl: e.target.value })}
                            />
                          </label>
                          <label className="field">
                            <span>API key (optional for local servers)</span>
                            <div className="provider-key-wrap">
                              <input
                                className="input settings-input mono"
                                type={showProviderKey ? "text" : "password"}
                                value={providerDraft.apiKey}
                                aria-label="Provider API key"
                                placeholder={
                                  customs.find((c) => c.id === providerView.id)?.apiKey
                                    ? "Stored key present — leave blank to keep, or type a new key"
                                    : "Optional for local endpoints"
                                }
                                onChange={(e) => setProviderDraft({ ...providerDraft, apiKey: e.target.value })}
                              />
                              <button
                                type="button"
                                className="icon-btn"
                                aria-label={showProviderKey ? "Hide API key" : "Show API key"}
                                onClick={() => setShowProviderKey((v) => !v)}
                              >
                                {showProviderKey ? <EyeOffIcon size={14} /> : <EyeIcon size={14} />}
                              </button>
                            </div>
                          </label>
                          <label className="field">
                            <span>Model (optional)</span>
                            <input
                              className="input settings-input mono"
                              value={providerDraft.model}
                              aria-label="Provider model"
                              title="Needed for endpoints without a working /models list"
                              onChange={(e) => setProviderDraft({ ...providerDraft, model: e.target.value })}
                            />
                          </label>
                        </div>
                        <div className="settings-actions">
                          <button
                            type="button"
                            className="btn btn--primary"
                            disabled={savingProvider || !providerDraft.name.trim() || !providerDraft.baseUrl.trim().startsWith("http")}
                            onClick={() => void saveProviderDraft()}
                          >
                            {savingProvider ? "Saving…" : "Save changes"}
                          </button>
                          {customActive === providerView.id ? (
                            <button
                              type="button"
                              className="btn btn--ghost"
                              disabled={cpBusy === "off"}
                              onClick={() => void deactivateCustom()}
                            >
                              {cpBusy === "off" ? "…" : "Deactivate"}
                            </button>
                          ) : (
                            <button
                              type="button"
                              className="btn btn--ghost"
                              disabled={cpBusy === providerView.id}
                              title="Test GET /models and route chats through this provider"
                              onClick={() => void activateCustom(providerView.id)}
                            >
                              {cpBusy === providerView.id ? "Testing…" : "Activate"}
                            </button>
                          )}
                          <button
                            type="button"
                            className="btn btn--danger btn--sm provider-remove"
                            onClick={() => {
                              void removeCustom(providerView.id);
                              setProviderView({ kind: "builtin" });
                            }}
                          >
                            Remove
                          </button>
                          {cpMsg && (
                            <span className={cpMsg.kind === "ok" ? "text-ok" : "text-error"}>
                              {cpMsg.msg}
                            </span>
                          )}
                        </div>
                      </>
                    )}

                    {providerView.kind === "add" && (
                      <>
                        <div className="provider-detail-head">
                          <span className="provider-detail-name">Add provider</span>
                        </div>
                        <div className="settings-sublabel">Quick add — known providers</div>
                        {presets.length > 0 && (
                          <div className="provider-cards" role="group" aria-label="Choose a provider">
                            {presets.map((p) => {
                              const added = customs.find((c) => c.baseUrl === p.baseUrl);
                              const picked = pickedPreset?.id === p.id;
                              return (
                                <div key={p.id} className="provider-card-wrap">
                                  <button
                                    type="button"
                                    className={"provider-card" + (picked ? " is-picked" : "")}
                                    title={p.docs || p.baseUrl}
                                    onClick={() => {
                                      if (picked) {
                                        setPickedPreset(null);
                                        return;
                                      }
                                      setPickedPreset(p);
                                      setPresetModel(p.defaultModel ?? "");
                                      setPresetKey("");
                                    }}
                                  >
                                    <span className="provider-card-name">{p.name}</span>
                                    {p.description && (
                                      <span className="provider-card-desc">{p.description}</span>
                                    )}
                                    {customActive && added?.id === customActive ? (
                                      <span className="pill pill--ok">active</span>
                                    ) : added ? (
                                      <span className="pill">added</span>
                                    ) : null}
                                  </button>
                                  {picked && (
                                    <div className="provider-card-config">
                                      <input
                                        className="input settings-input mono"
                                        type="password"
                                        placeholder={p.keyOptional ? "API key (not needed locally)" : "API key"}
                                        aria-label={`${p.name} API key`}
                                        value={presetKey}
                                        onChange={(e) => setPresetKey(e.target.value)}
                                      />
                                      <input
                                        className="input settings-input mono"
                                        placeholder="Model"
                                        aria-label={`${p.name} model`}
                                        value={presetModel}
                                        onChange={(e) => setPresetModel(e.target.value)}
                                      />
                                      <button
                                        type="button"
                                        className="btn btn--primary btn--sm"
                                        disabled={
                                          presetBusy || (!added && !presetKey.trim() && !p.keyOptional)
                                        }
                                        title={added ? "Activate with the stored key and model" : undefined}
                                        onClick={() => void addPresetAndActivate()}
                                      >
                                        {presetBusy ? "…" : added ? "Activate" : "Add & Activate"}
                                      </button>
                                    </div>
                                  )}
                                </div>
                              );
                            })}
                          </div>
                        )}

                        <div className="settings-sublabel">Create custom provider</div>
                        <div className="provider-form">
                          <div className="provider-form-grid">
                            <label className="field">
                              <span>Name</span>
                              <input
                                className="input settings-input"
                                placeholder="My provider"
                                aria-label="Custom provider name"
                                value={cpName}
                                onChange={(e) => setCpName(e.target.value)}
                              />
                            </label>
                            <label className="field">
                              <span>Base URL</span>
                              <input
                                className="input settings-input mono"
                                placeholder="http://localhost:11434/v1"
                                aria-label="Custom provider base URL"
                                value={cpUrl}
                                onChange={(e) => setCpUrl(e.target.value)}
                              />
                            </label>
                            <label className="field">
                              <span>API key (optional)</span>
                              <input
                                className="input settings-input mono"
                                type="password"
                                placeholder="API key (optional)"
                                aria-label="Custom provider API key"
                                value={cpKey}
                                onChange={(e) => setCpKey(e.target.value)}
                              />
                            </label>
                            <label className="field">
                              <span>Model (optional)</span>
                              <input
                                className="input settings-input mono"
                                placeholder="Model (optional)"
                                aria-label="Custom provider model"
                                title="Needed for endpoints without a working /models list"
                                value={cpModel}
                                onChange={(e) => setCpModel(e.target.value)}
                              />
                            </label>
                          </div>
                          <button
                            type="button"
                            className="btn btn--primary"
                            disabled={!cpName.trim() || !cpUrl.trim().startsWith("http") || cpBusy === "add"}
                            onClick={() => void addCustom()}
                          >
                            {cpBusy === "add" ? "…" : "Create provider"}
                          </button>
                        </div>
                        {cpMsg && (
                          <p className={`settings-feedback ${cpMsg.kind === "ok" ? "text-ok" : "text-error"}`}>
                            {cpMsg.msg}
                          </p>
                        )}
                      </>
                    )}
                  </div>
                </div>
              </>
            )}

            {/* Shell & Security Card */}
            {(activeTab === "shell") && (
              <section className="settings-card" id="settings-shell">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}>
                    <span className="settings-card-icon">
                      <TerminalIcon size={16} />
                    </span>
                    <span>Shell Execution &amp; Native-First Guard</span>
                  </div>
                </div>

                <div className="settings-row">
                  <div className="settings-row-text">
                    <div className="settings-row-title">Native-first guard</div>
                    <div className="settings-row-desc">
                      Inspects shell commands and redirects them to specialized native tools (e.g.{" "}
                      <span className="mono">nmap</span> → <span className="mono">port_scan</span>)
                      so their evidence is captured in reports and ATT&amp;CK matrices. Pipeline and
                      compound shell commands are always allowed.
                    </div>
                  </div>
                  <div className="settings-switch-group">
                    <span
                      className={`settings-switch-state ${nativeBypass ? "is-off" : "is-on"}`}
                    >
                      {nativeBypass ? "Off" : "On"}
                    </span>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={!nativeBypass}
                      className="settings-switch"
                      onClick={onToggleNativeBypass}
                      aria-label="Native-first guard"
                    >
                      <span className="settings-switch-track">
                        <span className="settings-switch-thumb" />
                      </span>
                    </button>
                  </div>
                </div>
                <p className="text-muted settings-note">
                  Disabling native-first is logged in the audit trail.
                </p>

                <div className="settings-sublabel">Computer Control (opt-in)</div>
                <div className="settings-row">
                  <div className="settings-row-text">
                    <div className="settings-row-title">Allow computer control</div>
                    <div className="settings-row-desc">
                      Enables computer-control tools (screen capture, mouse, keyboard, window list)
                      so the agent can drive this computer when asked. Disabled by default. Actions
                      are high risk and require approval unless the conversation runs in{" "}
                      <strong>Full Access</strong> mode; every action is audited.
                    </div>
                  </div>
                  <div className="settings-switch-group">
                    <span className={`settings-switch-state ${computerEnabled ? "is-on" : "is-off"}`}>
                      {computerEnabled ? "On" : "Off"}
                    </span>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={computerEnabled}
                      className="settings-switch"
                      aria-label="Allow computer control"
                      onClick={() => void toggleComputerControl()}
                    >
                      <span className="settings-switch-track">
                        <span className="settings-switch-thumb" />
                      </span>
                    </button>
                  </div>
                </div>
                {computerMsg && (
                  <p
                    className={computerMsg.kind === "ok" ? "text-ok" : "text-error"}
                    role={computerMsg.kind === "ok" ? "status" : "alert"}
                    aria-live="polite"
                  >
                    {computerMsg.msg}
                  </p>
                )}
                <details className="settings-help">
                  <summary>Requirements &amp; safety details</summary>
                  <p>
                    Linux needs xdotool + wtype (plus grim/import/scrot for screenshots and
                    wmctrl/ydotool for windows/pointer depending on session type). Windows uses
                    PowerShell and built-in keyboard/mouse APIs. Full Access mode skips approval
                    prompts — enable computer control only when you intend unattended control. Every
                    call is recorded in the local audit log.
                  </p>
                </details>

                <div className="settings-sublabel">Tool Deny List</div>
                <p className="text-muted settings-note">
                  One regex pattern per row. Tools matching these patterns are never offered to the
                  agent and are rejected even if called directly (audited as{" "}
                  <span className="mono">policy.deny</span>). MCP tools are formatted as{" "}
                  <span className="mono">mcp_&lt;server&gt;__&lt;tool&gt;</span>.
                </p>
                <DynamicListField
                  value={denyList}
                  onChange={setDenyList}
                  placeholder="http_.* / mcp_untrusted__.*"
                  mono
                  addLabel="Add pattern"
                  ariaLabel="Tool deny list patterns"
                />
                <div className="settings-actions">
                  <button
                    type="button"
                    className="btn btn--primary"
                    onClick={saveDenyList}
                    disabled={savingDeny}
                  >
                    {savingDeny ? "Saving…" : "Save deny list"}
                  </button>
                  {denyMsg && (
                    <span className={denyMsg.kind === "ok" ? "text-ok" : "text-error"}>
                      {denyMsg.msg}
                    </span>
                  )}
                </div>

                <div className="settings-sublabel">Protected Paths (file-tool deny list)</div>
                <p className="text-muted settings-note">
                  One path prefix per row (<span className="mono">~</span> = home). File tools — read,
                  write, edit, grep, and shell working-directory — can never resolve a path under
                  these prefixes, in every autonomy mode including Full Access (audited as{" "}
                  <span className="mono">rejected</span>). Note: a shell command's own text is not
                  constrained by this list.
                </p>
                <DynamicListField
                  value={pathDenyList}
                  onChange={setPathDenyList}
                  placeholder="~/.ssh"
                  mono
                  addLabel="Add protected path"
                  ariaLabel="Protected path prefixes"
                />
                <div className="settings-actions">
                  <button
                    type="button"
                    className="btn btn--primary"
                    onClick={savePathDenyList}
                    disabled={savingPathDeny}
                  >
                    {savingPathDeny ? "Saving…" : "Save protected paths"}
                  </button>
                  {pathDenyMsg && (
                    <span className={pathDenyMsg.kind === "ok" ? "text-ok" : "text-error"}>
                      {pathDenyMsg.msg}
                    </span>
                  )}
                </div>
              </section>
            )}

            {/* MCP Servers Card */}
            {(activeTab === "mcp") && (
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

            {/* Bug Hunting Platform (ADR 0002 + mode opt-in) */}
            {activeTab === "platforms" && (
              <section className="settings-card" id="settings-platforms">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}>
                    <span className="settings-card-icon">
                      <GlobeIcon size={16} />
                    </span>
                    <span>Bug Hunting Platform</span>
                  </div>
                </div>
                <p className="settings-card-desc">
                  An opt-in layer on top of the neutral toolkit. Projects can override the global
                  default in their Scope panel.
                </p>
                <div className="settings-sublabel">Mode</div>
                <div className="settings-row">
                  <div className="settings-row-text">
                    <div className="settings-row-title">Bug Hunting Platform mode (global default)</div>
                    <div className="settings-row-desc">
                      ON: scope-first prompting, automatic scope enforcement when scope is loaded,
                      and restricted exploit tools require loaded scope. OFF (default): neutral
                      toolkit. Projects can override this default.
                    </div>
                  </div>
                  <div className="settings-switch-group">
                    <span className={`settings-switch-state ${bugHuntingMode ? "is-on" : "is-off"}`}>
                      {bugHuntingMode ? "On" : "Off"}
                    </span>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={bugHuntingMode}
                      className="settings-switch"
                      aria-label="Toggle Bug Hunting Platform mode globally"
                      onClick={() => void toggleBugHuntingMode()}
                    >
                      <span className="settings-switch-track">
                        <span className="settings-switch-thumb" />
                      </span>
                    </button>
                  </div>
                </div>
                {bugHuntingMsg && (
                  <p
                    className={bugHuntingMsg.kind === "ok" ? "text-ok" : "text-error"}
                    role={bugHuntingMsg.kind === "ok" ? "status" : "alert"}
                    aria-live="polite"
                  >
                    {bugHuntingMsg.msg}
                  </p>
                )}

                <div className="settings-sublabel">Platform sessions</div>
                <p className="settings-card-desc">
                  Log in once to Bugcrowd / HackerOne; the agent&apos;s browser reuses that session
                  to read engagements and draft reports. Credentials are typed by you in the login
                  window — never by the agent, model, or audit log.
                </p>
                <details className="settings-help">
                  <summary>Browser behavior &amp; approval details</summary>
                  <p>
                    The agent browser is detected from what&apos;s installed (Chromium-family via CDP,
                    Firefox-family via BiDi) and follows your OS default unless you pin one. Clicks
                    and typing by the agent always require your approval unless the conversation
                    runs in Full Access mode. Switching browser or headless mode closes open sessions.
                  </p>
                </details>
                <PlatformSessionsPanel />
              </section>
            )}

            {/* Playbooks Card */}
            {(activeTab === "skills") && (
              <section className="settings-card" id="settings-skills">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}>
                    <span className="settings-card-icon">
                      <FileTextIcon size={16} />
                    </span>
                    <span>Skills — project playbooks</span>
                  </div>
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    title="Open the workspace .skills folder"
                    onClick={() => void skillsOpenFolder()}
                  >
                    Open .skills folder
                  </button>
                </div>
                <p className="settings-card-desc">
                  Skills are markdown playbooks the agent can load on demand
                  (<span className="mono">.skills/&lt;name&gt;/SKILL.md</span> with{" "}
                  <span className="mono">name</span> /{" "}
                  <span className="mono">description</span> frontmatter). Disabled skills
                  leave the model's index and cannot be loaded; usage counts come from the
                  audit trail.
                </p>
                {skillsItems.length === 0 ? (
                  <p className="settings-note text-muted">
                    No skills discovered yet — create{" "}
                    <span className="mono">.skills/&lt;name&gt;/SKILL.md</span> in this
                    workspace or any project folder, then reopen Settings.
                  </p>
                ) : (
                  <div className="settings-rows">
                    {skillsItems.map((sk) => (
                      <div className="settings-row" key={sk.name + sk.source}>
                        <div className="settings-row-text">
                          <div className="settings-row-title">
                            {sk.name}{" "}
                            <span className="pill">{sk.source}</span>
                            {sk.loadCount > 0 && (
                              <span className="pill mono">loaded ×{sk.loadCount}</span>
                            )}
                          </div>
                          <div className="settings-row-desc">
                            {sk.description || "No description."}
                          </div>
                        </div>
                        <div className="settings-row-control">
                          <button
                            type="button"
                            className="btn btn--ghost btn--sm"
                            title="Reveal this skill's folder"
                            onClick={() => void skillsOpenFolder(sk.path)}
                          >
                            Reveal
                          </button>
                          <div className="settings-switch-group">
                            <span
                              className={`settings-switch-state ${sk.enabled ? "is-on" : "is-off"}`}
                            >
                              {sk.enabled ? "On" : "Off"}
                            </span>
                            <button
                              type="button"
                              role="switch"
                              aria-checked={sk.enabled}
                              className="settings-switch"
                              aria-label={`Toggle skill ${sk.name}`}
                              disabled={skillsBusy === sk.name}
                              onClick={() => void toggleSkill(sk.name, !sk.enabled)}
                            >
                              <span className="settings-switch-track">
                                <span className="settings-switch-thumb" />
                              </span>
                            </button>
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </section>
            )}

            {(activeTab === "playbooks") && (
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
              <section className="settings-card" id="settings-desktop">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}><SlidersIcon size={16} /><span>Desktop behavior</span></div>
                </div>
                {desktopStatus?.devMode && <p className="settings-note text-muted">Native desktop features are unavailable in browser development mode.</p>}
                {!desktopStatus?.devMode && <p className="settings-note text-muted">Platform: {desktopStatus?.platform ?? "checking"} · Notifications: {desktopStatus?.permission ?? "checking"}</p>}
                {([[
                  "notifications", "Desktop notifications", "Notify when work finishes, fails, needs approval, or is interrupted.",
                ], ["closeToTray", "Close to tray", "Keep Agent1337 running in the tray while work is active.",
                ], ["startAtLogin", "Start at login", "Start hidden in the tray when you sign in.",
                ]] as const).map(([key, title, description]) => (
                  <div className="settings-row" key={key}>
                    <div className="settings-row-text"><div className="settings-row-title">{title}</div><div className="settings-row-desc">{description}</div></div>
                    <button type="button" role="switch" className="settings-switch" aria-checked={desktopPrefs[key]} aria-label={title} disabled={desktopStatus?.devMode} onClick={() => {
                      const next = { ...desktopPrefs, [key]: !desktopPrefs[key] };
                      setDesktopError("");
                      void desktopSave(next).then(setDesktopPrefs).catch((err) => setDesktopError(String(err).replace(/^Error:\\s*/, "")));
                    }}><span className="settings-switch-track"><span className="settings-switch-thumb" /></span></button>
                  </div>
                ))}
                {desktopError && <p className="settings-feedback text-error">{desktopError}</p>}
              </section>
            )}

            {/* Privacy & Audit Card */}
            {(activeTab === "privacy") && (
              <section className="settings-card" id="settings-privacy">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}>
                    <span className="settings-card-icon">
                      <ShieldIcon size={16} />
                    </span>
                    <span>Privacy, Local Storage &amp; Database Health</span>
                  </div>
                </div>

                <div className="settings-sublabel">Audit Trail Export</div>
                <p className="text-muted settings-note">
                  Full local audit log is persisted in <span className="mono">workspace/audit/</span>. You can export the audit trail as a single JSONL file for compliance reviews.
                </p>
                <div className="settings-actions">
                  <button
                    type="button"
                    className="btn btn--ghost"
                    onClick={async () => {
                      setExportMsg(null);
                      try {
                        const path = await auditExport();
                        if (path) setExportMsg(`Exported to ${path}`);
                      } catch (err) {
                        setExportMsg(String(err));
                      }
                    }}
                  >
                    Export audit log (JSONL)
                  </button>
                  {exportMsg && <span className="text-ok settings-note">{exportMsg}</span>}
                </div>

                <div className="settings-sublabel">Security &amp; Privacy Guarantees</div>
                <div className="privacy-guarantees-list">
                  <div className="privacy-item">
                    <span className="privacy-bullet">✓</span>
                    <div>
                      <strong>Zero Cloud Telemetry:</strong> No telemetry, analytics, or behavioral data is tracked or sent to third-party endpoints.
                    </div>
                  </div>
                  <div className="privacy-item">
                    <span className="privacy-bullet">✓</span>
                    <div>
                      <strong>Strict Scope Containment:</strong> Security tools execute locally within allowed IP/host boundaries. Absolute paths and environment variables are filtered from tool summaries.
                    </div>
                  </div>
                  <div className="privacy-item">
                    <span className="privacy-bullet">✓</span>
                    <div>
                      <strong>Automated History Compaction:</strong> Large conversation transcripts are automatically compacted into structured SQLite summaries to preserve your LLM token budget.
                    </div>
                  </div>
                </div>
              </section>
            )}
          </div>
        </main>
      </div>
    </div>
  );
}
