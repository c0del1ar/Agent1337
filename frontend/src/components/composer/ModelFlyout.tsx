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
  customProviderActivate,
  customProviderDeactivate,
  customProviderModels,
  customProvidersList,
  getSettings,
  providerGet,
  providerModels,
  providerSetModel,
  requireActivatedProvider,
  saveSettings,
  type CustomProvider,
} from "../../lib/wails";
import { useChatStore } from "../../stores/chatStore";

export interface ModelFlyoutProps {
  onOpenSettings?: () => void;
  disabled?: boolean;
}

export function ModelFlyout({ onOpenSettings, disabled }: ModelFlyoutProps) {
  const setChatError = useChatStore((s) => s.setChatError);
  const setProviderConfigured = useChatStore((s) => s.setProviderConfigured);

  // Model picker state
  const [model, setModel] = useState<string>("");
  const [models, setModels] = useState<string[]>([]);
  const [builtinModels, setBuiltinModels] = useState<string[]>([]);
  const [hasKey, setHasKey] = useState(true);
  const [providerLabel, setProviderLabel] = useState("Agent1337");
  const [customs, setCustoms] = useState<CustomProvider[]>([]);
  const [customActive, setCustomActive] = useState("");
  const [switching, setSwitching] = useState(false);
  const [, setSwitchingTo] = useState("");

  // Thinking effort state
  const [effort, setEffort] = useState("");
  const [effortMenuOpen, setEffortMenuOpen] = useState(false);
  const [effortCustom, setEffortCustom] = useState("");

  // Loading UX
  const [modelsLoading, setModelsLoading] = useState(false);
  const [modelMenuOpen, setModelMenuOpen] = useState(false);
  const [modelSetting, setModelSetting] = useState(false);

  // Flyout per provider
  const [flyoutId, setFlyoutId] = useState("");
  const [flyoutModels, setFlyoutModels] = useState<Record<string, string[]>>({});
  const [flyoutErr, setFlyoutErr] = useState<Record<string, string>>({});
  const [flyoutLoading, setFlyoutLoading] = useState("");
  const [flyoutPos, setFlyoutPos] = useState<{ top: number; left: number } | null>(null);

  const modelSelectRef = useRef<HTMLDivElement>(null);
  const effortSelectRef = useRef<HTMLDivElement | null>(null);
  const flyoutRef = useRef<HTMLDivElement | null>(null);
  const flyoutCloseTimer = useRef<number | null>(null);

  // Initial load
  useEffect(() => {
    let active = true;
    providerGet()
      .then((info) => {
        if (!active) return;
        if (info) {
          if (info.model) setModel(info.model);
          setProviderLabel(info.custom ? info.customName || "Custom" : "Agent1337");
          setHasKey(Boolean(info.hasKey || info.custom));
          setProviderConfigured(Boolean(info.hasKey || info.custom));
          if (!info.custom && info.models && info.models.length > 0) {
            setBuiltinModels(info.models);
          }
        }
        if (info?.models && info.models.length > 0) {
          setModels(info.models);
          setModelsLoading(false);
          return;
        }
        if (info?.custom || info?.hasKey) {
          setModelsLoading(true);
          return providerModels()
            .then((ids) => {
              if (active) {
                setModels(ids);
                if (!info?.custom) setBuiltinModels(ids);
              }
            })
            .catch(() => undefined)
            .finally(() => {
              if (active) setModelsLoading(false);
            });
        }
        return undefined;
      })
      .catch(() => undefined);

    customProvidersList().then((r) => {
      if (!active) return;
      setCustoms(r.list ?? []);
      setCustomActive(r.active);
    });

    getSettings()
      .then((settings) =>
        setEffort((settings["provider.reasoning_effort"] ?? "").replace(/^"|"$/g, "")),
      )
      .catch(() => undefined);

    return () => {
      active = false;
    };
  }, []);

  const refreshProviderInner = async () => {
    const info = await providerGet();
    if (info) {
      if (info.model) setModel(info.model);
      setProviderLabel(info.custom ? info.customName || "Custom" : "Agent1337");
      setHasKey(Boolean(info.hasKey || info.custom));
      setProviderConfigured(Boolean(info.hasKey || info.custom));
      if (!info.custom && info.models && info.models.length > 0) {
        setBuiltinModels(info.models);
      }
    }
    if (info?.models && info.models.length > 0) {
      setModels(info.models);
    } else {
      try {
        const fetched = await providerModels();
        setModels(fetched);
        if (!info?.custom) setBuiltinModels(fetched);
      } catch {
        setModels([]);
      }
    }
    const r = await customProvidersList();
    setCustoms(r.list ?? []);
    setCustomActive(r.active);
  };

  const refreshProvider = async () => {
    setModelsLoading(true);
    try {
      await refreshProviderInner();
    } finally {
      setModelsLoading(false);
    }
  };

  const switchProvider = async (activateId: string | null) => {
    if (switching) return;
    const target = activateId ?? "__developer";
    setSwitching(true);
    setSwitchingTo(target);
    try {
      if (activateId) {
        requireActivatedProvider(await customProviderActivate(activateId));
      } else {
        await customProviderDeactivate();
      }
      await refreshProvider();
      setModelMenuOpen(false);
    } finally {
      setSwitching(false);
      setSwitchingTo("");
    }
  };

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
      if (e.key === "Escape") setModelMenuOpen(false);
    };
    window.addEventListener("mousedown", handleClickOutside);
    window.addEventListener("keydown", handleKeyDown);
    return () => {
      window.removeEventListener("mousedown", handleClickOutside);
      window.removeEventListener("keydown", handleKeyDown);
    };
  }, [modelMenuOpen]);

  const selectEffort = async (next: string) => {
    setEffortMenuOpen(false);
    if (next === effort) return;
    setEffort(next);
    try {
      await saveSettings({ "provider.reasoning_effort": next });
    } catch {
      // Failed to save effort setting; session-only is fine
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
      const agentModels = customActive === "" ? models : builtinModels;
      setFlyoutModels((m) => ({ ...m, __agent1337: agentModels }));
      return;
    }
    if (flyoutModels[id] || flyoutErr[id] || flyoutLoading === id) return;
    setFlyoutLoading(id);
    customProviderModels(id)
      .then((ids) => setFlyoutModels((m) => ({ ...m, [id]: ids })))
      .catch((err) =>
        setFlyoutErr((e) => ({
          ...e,
          [id]: String(err).replace(/^Error:\s*/, ""),
        })),
      )
      .finally(() => setFlyoutLoading(""));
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

  const cancelFlyoutClose = () => {
    if (flyoutCloseTimer.current !== null) {
      window.clearTimeout(flyoutCloseTimer.current);
      flyoutCloseTimer.current = null;
    }
  };

  const selectProviderModel = async (providerId: string, m: string) => {
    if (switching) return;
    const target = providerId;
    setSwitching(true);
    setSwitchingTo(target);
    try {
      if (providerId === "__agent1337") {
        if (customActive !== "") await customProviderDeactivate();
        try {
          const info = await providerSetModel(m);
          if (info.model) setModel(info.model);
          if (info.models) setModels(info.models);
        } catch {
          // Model unavailable on endpoint
        }
        await refreshProvider();
        setModelMenuOpen(false);
        return;
      }
      requireActivatedProvider(await customProviderActivate(providerId));
      try {
        const info = await providerSetModel(m);
        if (info.model) setModel(info.model);
        if (info.models) setModels(info.models);
      } catch {
        // Model unavailable on endpoint
      }
      await refreshProvider();
      setModelMenuOpen(false);
    } finally {
      setSwitching(false);
      setSwitchingTo("");
      setFlyoutId("");
    }
  };

  const selectModel = async (next: string) => {
    if (next === model) {
      setModelMenuOpen(false);
      return;
    }
    setModelSetting(true);
    try {
      const info = await providerSetModel(next);
      setModel(info.model || next);
      if (info.models) setModels(info.models);
      setModelMenuOpen(false);
    } catch (err) {
      setChatError(String(err));
    } finally {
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
            (!hasKey && customActive === "" ? " is-unconfigured" : "")
          }
          onClick={() => setModelMenuOpen((v) => !v)}
          disabled={disabled || switching}
          title={
            !hasKey && customActive === ""
              ? "Developer API key not configured — click to configure or switch provider"
              : model
              ? "Model: " + model
              : "Choose a model"
          }
          aria-label={
            "Model: " +
            (model || (!hasKey && customActive === "" ? "not configured" : "choose"))
          }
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
          ) : !hasKey && customActive === "" ? (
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
                    "model-item provider-item" + (customActive === "" ? " is-active" : "")
                  }
                  role="menuitemradio"
                  aria-checked={customActive === ""}
                  aria-haspopup="menu"
                  aria-expanded={flyoutId === "__agent1337"}
                  disabled={switching}
                  title="Built-in Agent1337 API"
                  onClick={() => void switchProvider(null)}
                >
                  {customActive === "" && (
                    <span className="model-item-check" aria-hidden="true">
                      <CheckIcon size={12} />
                    </span>
                  )}
                  <span className="model-item-label">Agent1337</span>
                  {!hasKey && customActive === "" && (
                    <span className="badge badge--warning text-xs">No key</span>
                  )}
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
                        "model-item provider-item" + (customActive === c.id ? " is-active" : "")
                      }
                      role="menuitemradio"
                      aria-checked={customActive === c.id}
                      aria-haspopup="menu"
                      aria-expanded={isOpen}
                      disabled={switching}
                      title={c.baseUrl}
                      onClick={() => void switchProvider(c.id)}
                    >
                      {customActive === c.id && (
                        <span className="model-item-check" aria-hidden="true">
                          <CheckIcon size={12} />
                        </span>
                      )}
                      <span className="model-item-label">{c.name}</span>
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
            ) : !hasKey && customActive === "" ? (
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
              <div className="model-menu-empty">
                {modelsLoading ? "Loading models…" : "No models returned from endpoint"}
              </div>
            )}
          </div>
        )}
      </div>

      {models.length > 0 && (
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
            ? { id: "__agent1337", name: "Agent1337" }
            : customs.find((x) => x.id === flyoutId);
          if (!c || !flyoutPos) return null;
          const list = flyoutModels[c.id];
          const err = flyoutErr[c.id];
          const loading = flyoutLoading === c.id;
          const activeModel =
            isBuiltin && customActive === "" ? model : customActive === c.id ? model : "";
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
                <span className="model-menu-sub">
                  model list unavailable — click the provider to activate with its saved model
                </span>
              )}
              {isBuiltin && !hasKey && (!list || list.length === 0) && (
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
                    disabled={switching}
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
