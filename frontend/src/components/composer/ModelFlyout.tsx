import { connectionStatus } from "../../lib/providerStatus";
import { ProviderState } from "../ProviderState";
import {
  useEffect,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
} from "react";
import { createPortal } from "react-dom";
import {
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  PlugIcon,
  SlidersIcon,
} from "../icons";
import {
  customProviderModels,
  getSettings,
  saveSettings,
  type CustomProvider,
} from "../../lib/wails";
import { providerErrorText } from "../../lib/providerErrors";
import { useProviderStore } from "../../stores/providerStore";

export interface ModelFlyoutProps {
  onOpenSettings?: () => void;
  disabled?: boolean;
}

interface PendingConfirm {
  id: string;
  name: string;
  model: string;
  token: string;
  desiredModel?: string;
}

function errText(err: unknown): string {
  return String(err instanceof Error ? err.message : err).replace(/^Error:\s*/, "");
}

export function ModelFlyout({ onOpenSettings, disabled }: ModelFlyoutProps) {
  // Shared provider state: switching here propagates to Settings/Library/status
  // surfaces without reload, and no raw credentials are stored.
  const info = useProviderStore((s) => s.info);
  const customs = useProviderStore((s) => s.customs);
  const customActive = useProviderStore((s) => s.customActive);
  const identityLoading = useProviderStore((s) => s.identityLoading);
  const modelsLoadingStore = useProviderStore((s) => s.modelsLoading);

  const [switching, setSwitching] = useState(false);
  const [, setSwitchingTo] = useState("");

  // Thinking effort state
  const [effort, setEffort] = useState("");
  const [effortMenuOpen, setEffortMenuOpen] = useState(false);
  const [effortCustom, setEffortCustom] = useState("");
  const [effortError, setEffortError] = useState<string | null>(null);

  // Menu / flyout state
  const [modelMenuOpen, setModelMenuOpen] = useState(false);
  const [modelSetting, setModelSetting] = useState(false);
  const [inlineError, setInlineError] = useState<string | null>(null);
  const [pendingConfirm, setPendingConfirm] = useState<PendingConfirm | null>(null);
  const [flyoutId, setFlyoutId] = useState("");
  const [flyoutModels, setFlyoutModels] = useState<Record<string, string[]>>({});
  const [flyoutErr, setFlyoutErr] = useState<Record<string, string>>({});
  const [flyoutLoading, setFlyoutLoading] = useState("");
  const [flyoutPos, setFlyoutPos] = useState<{ top: number; left: number } | null>(null);

  const modelSelectRef = useRef<HTMLDivElement>(null);
  const effortSelectRef = useRef<HTMLDivElement | null>(null);
  const flyoutRef = useRef<HTMLDivElement | null>(null);
  const flyoutCloseTimer = useRef<number | null>(null);
  const flyoutRequestIds = useRef<Record<string, number>>({});
  const actionRef = useRef(false);

  const models = info?.models ?? [];
  const model = info?.model ?? "";
  const configured = info ? Boolean(info.custom || info.hasKey) : null;
  const hasKey = configured !== false;
  const activeCustomId = info?.custom
    ? customActive ||
      customs.find((c) =>
        c.protocol === info.protocol && (c.name === info.customName || c.baseUrl === info.baseUrl)
      )?.id ||
      ""
    : "";
  const activeCustom = customs.find((c) => c.id === activeCustomId);
  const providerLabel = info?.custom
    ? info.customName || activeCustom?.name || "Custom"
    : "Agent1337";
  const modelsLoading = modelsLoadingStore || (identityLoading && !info);

  // Ensure shared provider state is hydrated if App hasn't done it yet.
  useEffect(() => {
    const st = useProviderStore.getState();
    if (st.identityStatus === "uninitialized") void st.loadIdentity();
    if (st.catalogStatus === "uninitialized") void st.loadCatalog();
    getSettings()
      .then((settings) =>
        setEffort((settings["provider.reasoning_effort"] ?? "").replace(/^"|"$/g, "")),
      )
      .catch(() => undefined);
  }, []);

  // Fetch discovery models once per configured route when cache is empty.
  useEffect(() => {
    if (!info) return;
    if (!(info.custom || info.hasKey)) return;
    if (info.models && info.models.length > 0) return;
    const st = useProviderStore.getState();
    if (st.modelsLoading) return;
    void st.loadModels().catch(() => undefined);
  }, [info?.custom, info?.hasKey, info?.baseUrl, info?.model, info?.models?.length]);

  // Click outside + Escape for effort menu
  useEffect(() => {
    if (!effortMenuOpen) return;
    const handleClickOutside = (e: MouseEvent) => {
      if (effortSelectRef.current && !effortSelectRef.current.contains(e.target as Node)) {
        setEffortMenuOpen(false);
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setEffortMenuOpen(false);
    };
    document.addEventListener("mousedown", handleClickOutside);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handleClickOutside);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [effortMenuOpen]);

  // Click outside + Escape for model menu
  useEffect(() => {
    if (!modelMenuOpen) return;
    const handleClickOutside = (e: MouseEvent) => {
      const t = e.target as Node;
      if (modelSelectRef.current && !modelSelectRef.current.contains(t)) {
        if (flyoutRef.current && flyoutRef.current.contains(t)) return;
        setModelMenuOpen(false);
        setFlyoutId("");
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setModelMenuOpen(false);
        setFlyoutId("");
        setPendingConfirm(null);
      }
    };
    window.addEventListener("mousedown", handleClickOutside);
    window.addEventListener("keydown", handleKeyDown);
    return () => {
      window.removeEventListener("mousedown", handleClickOutside);
      window.removeEventListener("keydown", handleKeyDown);
    };
  }, [modelMenuOpen]);

  const closeAndResetFlyout = () => {
    setModelMenuOpen(false);
    setFlyoutId("");
    setPendingConfirm(null);
    setFlyoutModels({});
    setFlyoutErr({});
  };

  const selectEffort = async (next: string) => {
    if (next === effort) {
      setEffortMenuOpen(false);
      return;
    }
    const previous = effort;
    setInlineError(null);
    setEffortError(null);
    try {
      await saveSettings({ "provider.reasoning_effort": next });
      setEffort(next);
      setEffortMenuOpen(false);
    } catch (err) {
      // Preserve the previous effort value; keep the menu open with inline error.
      setEffort(previous);
      setEffortError(`Could not save thinking effort: ${errText(err)}`);
    }
    if (flyoutCloseTimer.current !== null) {
      window.clearTimeout(flyoutCloseTimer.current);
    }
    flyoutCloseTimer.current = window.setTimeout(() => {
      setFlyoutId("");
      flyoutCloseTimer.current = null;
    }, 280);
  };

  const cancelFlyoutClose = () => {
    if (flyoutCloseTimer.current !== null) {
      window.clearTimeout(flyoutCloseTimer.current);
      flyoutCloseTimer.current = null;
    }
  };

  const applyCustomEffort = async () => {
    const v = effortCustom.trim().toLowerCase();
    if (!v) return;
    setEffortCustom("");
    await selectEffort(v);
  };

  const effortLabel = (v: string) => {
    if (!v) return "Auto";
    if (v === "xhigh") return "X-High";
    return v[0].toUpperCase() + v.slice(1);
  };

  const openFlyout = (id: string, anchor?: HTMLElement) => {
    if (flyoutCloseTimer.current !== null) {
      window.clearTimeout(flyoutCloseTimer.current);
      flyoutCloseTimer.current = null;
    }
    if (anchor) {
      const r = anchor.getBoundingClientRect();
      const width = 250;
      const flip = r.right + width + 8 > window.innerWidth;
      setFlyoutPos({
        top: Math.max(8, Math.min(r.top - 4, window.innerHeight - 200)),
        left: flip ? Math.max(8, r.left - width - 2) : r.right + 2,
      });
    }
    setFlyoutId(id);
    if (id === "__agent1337") {
      if ((!info?.models || info.models.length === 0) && info && (info.custom || info.hasKey)) {
        void useProviderStore.getState().loadModels().catch(() => undefined);
      }
      return;
    }
    if (flyoutModels[id] || flyoutErr[id] || flyoutLoading === id) return;
    const req = (flyoutRequestIds.current[id] ?? 0) + 1;
    flyoutRequestIds.current[id] = req;
    setFlyoutErr((prev) => {
      const next = { ...prev };
      delete next[id];
      return next;
    });
    setFlyoutLoading(id);
    customProviderModels(id)
      .then((ids) => {
        if (flyoutRequestIds.current[id] !== req) return;
        setFlyoutModels((m) => ({ ...m, [id]: ids }));
      })
      .catch((err) => {
        if (flyoutRequestIds.current[id] !== req) return;
        setFlyoutErr((e) => ({
          ...e,
          [id]: providerErrorText(undefined, errText(err)),
        }));
        if (id === activeCustomId) {
          // Backend discovery failure updates session verification evidence.
          void useProviderStore.getState().loadIdentity();
        }
      })
      .finally(() => {
        if (flyoutRequestIds.current[id] === req) setFlyoutLoading("");
      });
  };

  const scheduleFlyoutClose = () => {
    if (flyoutCloseTimer.current !== null) {
      window.clearTimeout(flyoutCloseTimer.current);
    }
    flyoutCloseTimer.current = window.setTimeout(() => {
      setFlyoutId("");
      flyoutCloseTimer.current = null;
    }, 280);
  };

  // Switch to a custom provider (optionally selecting a model) or built-in.
  // Confirmation-required is surfaced inline and never mutates active state
  // until the user explicitly confirms.
  const activateCustomTarget = async (
    id: string,
    desiredModel?: string,
    token?: string,
  ): Promise<boolean> => {
    const previousActiveId = activeCustomId;
    const st = useProviderStore.getState();
    const res = await st.activateCustom(
      id,
      token ? { confirmationToken: token } : {},
    );
    if (res.outcome === "confirmation_required") {
      setPendingConfirm({
        id,
        name: res.provider.name,
        model: res.model,
        token: res.confirmationToken ?? "",
        desiredModel,
      });
      setInlineError(null);
      return false;
    }
    if (res.outcome === "blocked") {
      setPendingConfirm(null);
      setInlineError(providerErrorText(res.failureKind, res.error));
      return false;
    }
    setPendingConfirm(null);
    if (desiredModel) {
      try {
        await useProviderStore.getState().setModel(desiredModel);
      } catch (err) {
        // Roll back the provider switch on model-selection failure so the
        // previous provider/model preference is preserved where possible.
        try {
          if (previousActiveId) {
            await useProviderStore
              .getState()
              .activateCustom(previousActiveId, {});
          } else {
            await useProviderStore.getState().deactivateCustom();
          }
        } catch {
          // Best-effort rollback; surface the original failure.
        }
        setInlineError(providerErrorText(undefined, errText(err)));
        return false;
      }
    }
    return true;
  };

  const switchProvider = async (activateId: string | null) => {
    if (switching || actionRef.current) return;
    actionRef.current = true;
    const target = activateId ?? "__developer";
    setSwitching(true);
    setSwitchingTo(target);
    setInlineError(null);
    try {
      if (activateId) {
        const ok = await activateCustomTarget(activateId);
        if (!ok) return;
      } else {
        await useProviderStore.getState().deactivateCustom();
      }
      closeAndResetFlyout();
    } catch (err) {
      setInlineError(providerErrorText(undefined, errText(err)));
    } finally {
      actionRef.current = false;
      setSwitching(false);
      setSwitchingTo("");
    }
  };

  const selectProviderModel = async (providerId: string, m: string) => {
    if (switching || actionRef.current) return;
    actionRef.current = true;
    setSwitching(true);
    setSwitchingTo(providerId);
    setInlineError(null);
    try {
      if (providerId === "__agent1337") {
        const previousActiveId = activeCustomId;
        if (previousActiveId !== "") {
          await useProviderStore.getState().deactivateCustom();
        }
        try {
          await useProviderStore.getState().setModel(m);
        } catch (err) {
          if (previousActiveId !== "") {
            try {
              await useProviderStore
                .getState()
                .activateCustom(previousActiveId, {});
            } catch {
              // Best-effort rollback of active route.
            }
          }
          throw err;
        }
        closeAndResetFlyout();
        return;
      }
      const ok = await activateCustomTarget(providerId, m);
      if (ok) closeAndResetFlyout();
    } catch (err) {
      setInlineError(providerErrorText(undefined, errText(err)));
    } finally {
      actionRef.current = false;
      setSwitching(false);
      setSwitchingTo("");
    }
  };

  const confirmPendingActivation = async () => {
    if (!pendingConfirm || switching || actionRef.current) return;
    actionRef.current = true;
    const pending = pendingConfirm;
    setSwitching(true);
    setSwitchingTo(pending.id);
    setInlineError(null);
    try {
      const ok = await activateCustomTarget(pending.id, pending.desiredModel, pending.token);
      if (ok) closeAndResetFlyout();
    } catch (err) {
      setInlineError(providerErrorText(undefined, errText(err)));
    } finally {
      actionRef.current = false;
      setSwitching(false);
      setSwitchingTo("");
    }
  };

  const cancelPendingActivation = () => {
    setPendingConfirm(null);
    setInlineError(null);
  };

  const selectModel = async (next: string) => {
    if (next === model || modelSetting) {
      if (next === model) setModelMenuOpen(false);
      return;
    }
    if (actionRef.current) return;
    actionRef.current = true;
    setModelSetting(true);
    setInlineError(null);
    try {
      await useProviderStore.getState().setModel(next);
      closeAndResetFlyout();
    } catch (err) {
      // Keep the menu open, preserve the previous model, and show inline error.
      setInlineError(providerErrorText(undefined, errText(err)));
    } finally {
      actionRef.current = false;
      setModelSetting(false);
    }
  };

  const onModelMenuKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    const items = Array.from(
      e.currentTarget.querySelectorAll<HTMLButtonElement>(".model-item"),
    );
    if (items.length === 0) return;
    const idx = items.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "ArrowDown") {
      e.preventDefault();
      items[idx === -1 ? 0 : (idx + 1) % items.length].focus();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      items[idx === -1 ? items.length - 1 : (idx - 1 + items.length) % items.length].focus();
    } else if (e.key === "Home") {
      e.preventDefault();
      items[0].focus();
    } else if (e.key === "End") {
      e.preventDefault();
      items[items.length - 1].focus();
    }
  };

  return (
    <>
      <div className="model-select" ref={modelSelectRef}>
        <button
          type="button"
          className={
            "model-trigger" +
            (modelMenuOpen ? " is-open" : "") +
            (configured === false ? " is-unconfigured" : "")
          }
          onClick={() => setModelMenuOpen((v) => !v)}
          disabled={disabled || switching}
          title={
            configured === false
              ? "Developer API key not configured — click to configure or switch provider"
              : model
              ? "Model: " + model + " · " + connectionStatus(info).label
              : "Choose a model"
          }
          aria-label={
            "Model: " +
            (model || (configured === false ? "not configured" : "choose"))
          }
          aria-description={connectionStatus(info).label}
          aria-haspopup="menu"
          aria-expanded={modelMenuOpen}
          aria-busy={switching || modelsLoading}
        >
          <PlugIcon size={14} className="model-trigger-icon" />
          {switching ? (
            <span className="model-trigger-provider is-pulse">Switching…</span>
          ) : (
            <span className="model-trigger-provider">{providerLabel}</span>
          )}
          {switching || (modelsLoading && models.length === 0) ? (
            <span className="model-trigger-label mono is-pulse">
              {switching ? "please wait" : "loading models…"}
            </span>
          ) : model ? (
            <span className="model-trigger-label mono">{model}</span>
          ) : configured === false ? (
            <span className="model-trigger-label mono text-muted">Not configured</span>
          ) : (
            <span className="model-trigger-label mono">Select model</span>
          )}
          <ChevronDownIcon size={13} className="model-trigger-chevron" />
        </button>
        {modelMenuOpen && (
          <div
            className="model-menu"
            role="menu"
            aria-label="Provider and model"
            onKeyDown={onModelMenuKeyDown}
          >
            {inlineError && (
              <div className="model-menu-error" role="alert">
                {inlineError}
              </div>
            )}
            {pendingConfirm && (
              <div
                className="provider-confirm"
                role="alertdialog"
                aria-label="Confirm manual model activation"
              >
                <div className="provider-confirm-title">Confirm activation without verification</div>
                <p className="provider-confirm-text">
                  {pendingConfirm.name} does not support{" "}
                  <span className="mono">/models</span> discovery. Activate with manual model{" "}
                  <span className="mono">{pendingConfirm.model}</span>? It will be marked{" "}
                  <strong>Active · not verified</strong>.
                </p>
                <div className="provider-confirm-actions">
                  <button
                    type="button"
                    className="btn btn--primary btn--sm"
                    disabled={switching}
                    onClick={() => void confirmPendingActivation()}
                  >
                    {switching ? "…" : "Activate without verification"}
                  </button>
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    disabled={switching}
                    onClick={cancelPendingActivation}
                  >
                    Cancel
                  </button>
                </div>
              </div>
            )}
            <div className="model-menu-header">
              <span className="model-menu-title">Providers</span>
              <span className="model-menu-sub">Hover or click a provider for its models</span>
            </div>
            <div className="model-menu-list">
              <div
                className={"provider-item-wrap" + (flyoutId === "__agent1337" ? " is-open" : "")}
                onMouseEnter={(e) => openFlyout("__agent1337", e.currentTarget)}
                onMouseLeave={scheduleFlyoutClose}
              >
                <button
                  type="button"
                  className={
                    "model-item provider-item" + (activeCustomId === "" ? " is-active" : "")
                  }
                  role="menuitemradio"
                  aria-checked={activeCustomId === ""}
                  aria-haspopup="menu"
                  aria-expanded={flyoutId === "__agent1337"}
                  disabled={switching}
                  title="Built-in Agent1337 API"
                  onClick={() => void switchProvider(null)}
                >
                  {activeCustomId === "" && (
                    <span className="model-item-check" aria-hidden="true">
                      <CheckIcon size={12} />
                    </span>
                  )}
                  <span className="model-item-label">Agent1337</span>
                  {configured === false && activeCustomId === "" && (
                    <span className="badge badge--warning text-xs">No key</span>
                  )}
                  {info && !info.custom && configured && <ProviderState info={info} />}
                  <ChevronRightIcon size={13} className="provider-flyout-chevron" />
                </button>
              </div>
              {customs.map((c) => {
                const isOpen = flyoutId === c.id;
                return (
                  <div
                    key={c.id}
                    className={"provider-item-wrap" + (isOpen ? " is-open" : "")}
                    onMouseEnter={(e) => openFlyout(c.id, e.currentTarget)}
                    onMouseLeave={scheduleFlyoutClose}
                  >
                    <button
                      type="button"
                      className={
                        "model-item provider-item" + (activeCustomId === c.id ? " is-active" : "")
                      }
                      role="menuitemradio"
                      aria-checked={activeCustomId === c.id}
                      aria-haspopup="menu"
                      aria-expanded={isOpen}
                      disabled={switching}
                      title={c.baseUrl}
                      onClick={() => void switchProvider(c.id)}
                    >
                      {activeCustomId === c.id && (
                        <span className="model-item-check" aria-hidden="true">
                          <CheckIcon size={12} />
                        </span>
                      )}
                      <span className="model-item-label">{c.name}</span>
                      {activeCustomId === c.id && <ProviderState info={info} />}
                      <ChevronRightIcon size={13} className="provider-flyout-chevron" />
                    </button>
                  </div>
                );
              })}
            </div>
            <div className="model-menu-divider" />
            <div className="model-menu-header">
              <span className="model-menu-title">Models — {providerLabel}</span>
            </div>
            {models.length > 0 ? (
              <div className="model-menu-list">
                {models.map((m) => (
                  <button
                    key={m}
                    type="button"
                    className={"model-item" + (m === model ? " is-active" : "")}
                    role="menuitemradio"
                    aria-checked={m === model}
                    disabled={modelSetting || switching}
                    onClick={() => void selectModel(m)}
                  >
                    <span className="model-item-label mono">{m}</span>
                    {m === model && (
                      <span className="model-item-check" aria-hidden="true">
                        <CheckIcon size={14} />
                      </span>
                    )}
                  </button>
                ))}
              </div>
            ) : configured === false ? (
              <div className="model-menu-unconfigured">
                <span className="model-unconfigured-text">
                  Developer API key is not configured.
                </span>
                {onOpenSettings && (
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => {
                      setModelMenuOpen(false);
                      onOpenSettings();
                    }}
                  >
                    Configure in Settings
                  </button>
                )}
              </div>
            ) : (
              <div className="model-menu-empty" role="status">
                {modelsLoading ? "Loading models…" : "No models returned from endpoint"}
              </div>
            )}
          </div>
        )}
      </div>

      {models.length > 0 && info?.protocol !== "anthropic" && (
        <div className="model-select effort-select" ref={effortSelectRef}>
          <button
            type="button"
            className={"model-trigger" + (effortMenuOpen ? " is-open" : "")}
            onClick={() => setEffortMenuOpen((v) => !v)}
            disabled={disabled}
            title="Thinking effort — only reasoning models accept it; Auto never sends the field"
            aria-label={"Thinking effort: " + (effort || "auto")}
            aria-haspopup="menu"
            aria-expanded={effortMenuOpen}
          >
            <SlidersIcon size={14} className="model-trigger-icon" />
            <span className="model-trigger-label">{effortLabel(effort)}</span>
            <ChevronDownIcon size={13} className="model-trigger-chevron" />
          </button>
          {effortMenuOpen && (
            <div className="model-menu" role="menu" aria-label="Thinking effort">
              {effortError && (
                <div className="model-menu-error" role="alert">{effortError}</div>
              )}
              <div className="model-menu-header">
                <span className="model-menu-title">Thinking effort</span>
                <span className="model-menu-sub">
                  Only reasoning models accept this — Auto never sends it (safest).
                  Extended levels (minimal/xhigh/max) are newer-model only.
                </span>
              </div>
              <div className="model-menu-list">
                {[
                  ["", "Auto"],
                  ["minimal", "Minimal"],
                  ["low", "Low"],
                  ["medium", "Medium"],
                  ["high", "High"],
                  ["xhigh", "X-High"],
                  ["max", "Max"],
                ].map(([value, label]) => (
                  <button
                    key={label}
                    type="button"
                    className={"model-item" + (effort === value ? " is-active" : "")}
                    role="menuitemradio"
                    aria-checked={effort === value}
                    onClick={() => void selectEffort(value)}
                  >
                    <span className="model-item-label">{label}</span>
                    {effort === value && (
                      <span className="model-item-check" aria-hidden="true">
                        <CheckIcon size={14} />
                      </span>
                    )}
                  </button>
                ))}
              </div>
              <div className="model-menu-divider" />
              <div className="effort-custom-row">
                <input
                  className="input settings-input mono"
                  placeholder="Custom value (none, provider-specific…)"
                  aria-label="Custom thinking effort"
                  value={effortCustom}
                  onChange={(e) => setEffortCustom(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") void applyCustomEffort();
                  }}
                />
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  disabled={!effortCustom.trim()}
                  onClick={() => void applyCustomEffort()}
                >
                  Set
                </button>
              </div>
            </div>
          )}
        </div>
      )}

      {createPortal(
        (() => {
          const isBuiltin = flyoutId === "__agent1337";
          const c = isBuiltin
            ? ({ id: "__agent1337", name: "Agent1337" } as Pick<CustomProvider, "id" | "name">)
            : customs.find((x) => x.id === flyoutId);
          if (!c || !flyoutPos) return null;
          const list = isBuiltin ? models : flyoutModels[c.id];
          const err = flyoutErr[c.id];
          const loading = flyoutLoading === c.id;
          const activeModel =
            isBuiltin && activeCustomId === "" ? model : activeCustomId === c.id ? model : "";
          return (
            <div
              ref={flyoutRef}
              className="provider-flyout"
              role="menu"
              aria-label={c.name + " models"}
              style={{ top: flyoutPos.top, left: flyoutPos.left }}
              onMouseEnter={cancelFlyoutClose}
              onMouseLeave={scheduleFlyoutClose}
            >
              <div className="model-menu-header">
                <span className="model-menu-title">{c.name}</span>
              </div>
              {loading && <span className="model-menu-sub is-pulse">loading models…</span>}
              {err && (
                <span className="model-menu-sub text-error" role="alert">
                  {err}
                </span>
              )}
              {isBuiltin && configured === false && (!list || list.length === 0) && (
                <div className="model-menu-unconfigured">
                  <span className="model-unconfigured-text">
                    Developer API key not configured
                  </span>
                  {onOpenSettings && (
                    <button
                      type="button"
                      className="btn btn--ghost btn--sm"
                      onClick={() => {
                        setModelMenuOpen(false);
                        setFlyoutId("");
                        onOpenSettings();
                      }}
                    >
                      Open Settings
                    </button>
                  )}
                </div>
              )}
              {list &&
                list.map((m) => (
                  <button
                    key={m}
                    type="button"
                    className={"model-item" + (m === activeModel ? " is-active" : "")}
                    role="menuitem"
                    disabled={switching || modelSetting}
                    onClick={() => void selectProviderModel(c.id, m)}
                  >
                    <span className="model-item-label mono">{m}</span>
                    {m === activeModel && (
                      <span className="model-item-check" aria-hidden="true">
                        <CheckIcon size={14} />
                      </span>
                    )}
                  </button>
                ))}
            </div>
          );
        })(),
        document.body,
      )}
    </>
  );
}
