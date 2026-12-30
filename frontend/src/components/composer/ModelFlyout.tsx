import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { connectionStatus } from "../../lib/providerStatus";
import { ProviderState } from "../ProviderState";
import { CheckIcon, ChevronDownIcon, PlugIcon, SlidersIcon } from "../icons";
import { getSettings, saveSettings } from "../../lib/wails";
import { discoveryFailure, providerChangeError } from "../../lib/providerErrors";
import { useProviderStore } from "../../stores/providerStore";

export interface ModelFlyoutProps {
  onOpenSettings?: () => void;
  disabled?: boolean;
}

type Menu = "models" | "effort";

function isCompositionKey(event: globalThis.KeyboardEvent) {
  return event.isComposing || event.keyCode === 229;
}

function navigate(e: KeyboardEvent<HTMLDivElement>) {
  if (isCompositionKey(e.nativeEvent)) return;
  const inSearch = e.target instanceof HTMLInputElement;
  if (inSearch && !["ArrowDown", "ArrowUp"].includes(e.key)) return;
  const items = Array.from(
    e.currentTarget.querySelectorAll<HTMLButtonElement>('button[role^="menuitem"]:enabled'),
  );
  if (!items.length) return;
  const index = items.indexOf(document.activeElement as HTMLButtonElement);
  let next: number;
  switch (e.key) {
    case "Home":
      next = 0;
      break;
    case "End":
      next = items.length - 1;
      break;
    case "ArrowDown":
      next = (index + 1) % items.length;
      break;
    case "ArrowUp":
      next = index <= 0 ? items.length - 1 : index - 1;
      break;
    default:
      return;
  }
  e.preventDefault();
  items[next].focus();
}

export function ModelFlyout({ onOpenSettings, disabled }: ModelFlyoutProps) {
  const info = useProviderStore((s) => s.info);
  const identityError = useProviderStore((s) => s.identityError);
  const modelsLoading = useProviderStore((s) => s.modelsLoading);
  const loading = useProviderStore((s) => s.identityLoading);
  const mutating = useProviderStore((s) => s.mutating);
  const [menu, setMenu] = useState<Menu | null>(null);
  const [failure, setFailure] = useState("");
  const [effort, setEffort] = useState<string | null>(null);
  const [effortRead, setEffortRead] = useState(0);
  const [search, setSearch] = useState("");
  const [effortError, setEffortError] = useState("");
  const [savingEffort, setSavingEffort] = useState(false);
  const modelSelectRef = useRef<HTMLDivElement>(null);
  const effortSelectRef = useRef<HTMLDivElement>(null);
  const models = info?.models ?? [];
  const matchedModels = models.filter((id) => id.toLowerCase().includes(search.trim().toLowerCase()));
  const model = info?.model;
  const providerLabel = info?.custom ? info.customName || "Custom provider" : "Agent1337";
  const configured = info && (info.custom || info.hasKey);
  const effortMenuOpen = menu === "effort";
  const modelMenuOpen = menu === "models";
  const active = menu === "effort" ? effortSelectRef : modelSelectRef;
  const maySetEffort = Boolean(configured && model && !identityError && info?.protocol !== "anthropic");
  const effortLevels = info?.reasoningEfforts ?? null;
  const selectedEffort = effort && effortLevels?.includes(effort) ? effort : "";
  const effortChoices = effortMenuOpen ? JSON.stringify(effortLevels) : "";
  const route = JSON.stringify([info?.customName, info?.protocol, info?.baseUrl, info?.keyMask, model]);
  const request = useRef(0);

  useEffect(() => {
    const store = useProviderStore.getState();
    if (store.identityStatus === "uninitialized") void store.loadIdentity();
  }, []);

  useEffect(() => {
    let alive = true;
    getSettings()
      .then((settings) => {
        if (alive) setEffort((settings["provider.reasoning_effort"] ?? "").replace(/^"|"$/g, ""));
      })
      .catch(() => {
        if (alive) setEffortError("Could not load the saved thinking effort.");
      });
    return () => {
      alive = false;
    };
  }, [effortRead]);

  useEffect(() => {
    request.current++;
    setFailure("");
  }, [route]);

  const waitingForModels = modelMenuOpen && (loading || modelsLoading);
  const waitingForEffort = effortMenuOpen && effort === null && !effortError;
  const checkingEffortCapabilities = effortMenuOpen && modelsLoading;

  function close(restore = true) {
    setMenu(null);
    if (restore) active.current?.querySelector("button")?.focus();
  }
  useEffect(() => {
    if (!menu) return;
    if (disabled || (menu === "effort" && !maySetEffort)) {
      setMenu(null);
      return;
    }
    const pane = active.current;
    const popup = pane?.querySelector<HTMLElement>('.model-menu');
    // Keep the keyboard inside the menu during discovery. When results
    // arrive, respect any explicit move to another item while waiting.
    if (!popup?.contains(document.activeElement) || document.activeElement === popup) {
      const searchField = popup?.querySelector<HTMLInputElement>('input[type="search"]');
      const first = searchField ?? (waitingForModels || waitingForEffort
        ? popup
        : popup?.querySelector<HTMLButtonElement>('[aria-checked="true"]:enabled') ??
          popup?.querySelector<HTMLButtonElement>('button[role^="menuitem"]:enabled'));
      first?.focus();
    }
    function outside(e: Event) {
      if (!pane?.contains(e.target as Node)) setMenu(null);
    }
    function escape(e: globalThis.KeyboardEvent) {
      if (e.key !== "Escape") return;
      e.stopPropagation();
      // Leave the default to the IME and keep the workspace shortcut from blurring search.
      if (isCompositionKey(e)) return;
      e.preventDefault();
      setMenu(null);
      pane?.querySelector("button")?.focus();
    }
    document.addEventListener("mousedown", outside);
    document.addEventListener("focusin", outside);
    document.addEventListener("keydown", escape, true);
    return () => {
      document.removeEventListener("mousedown", outside);
      document.removeEventListener("focusin", outside);
      document.removeEventListener("keydown", escape, true);
    };
  }, [menu, disabled, active, waitingForModels, waitingForEffort, checkingEffortCapabilities, effortChoices,
    menu === "effort" && maySetEffort]);

  async function discover() {
    const state = useProviderStore.getState();
    if (state.modelsLoading || state.mutating) return;
    setFailure("");
    if (!state.info || state.identityError) await state.loadIdentity();
    const seq = ++request.current;
    try {
      const latest = useProviderStore.getState();
      if (!latest.identityError && latest.info && (latest.info.custom || latest.info.hasKey))
        await latest.loadModels();
    } catch (error) {
      if (seq === request.current) setFailure(discoveryFailure(error));
    }
  }

  function open(next: Menu) {
    if (menu === next) {
      close();
      return;
    }
    setMenu(next);
    if (next === "models") setSearch("");
    if (configured && !models.length && !loading && !identityError) void discover();
  }

  async function selectModel(next: string) {
    const store = useProviderStore.getState();
    if (store.info !== info || store.mutating || !models.includes(next)) return;
    if (next === model) {
      close();
      return;
    }
    const seq = ++request.current;
    setFailure("");
    try {
      await store.setModel(next);
      if (modelSelectRef.current?.querySelector('.model-menu')) close();
    } catch (error) {
      if (seq === request.current) setFailure(providerChangeError(error));
    }
  }

  async function selectEffort(next: string) {
    const current = useProviderStore.getState();
    if (effort === null || savingEffort || !maySetEffort || current.info !== info ||
        current.mutating || (next && !effortLevels?.includes(next))) return;
    if (effort === next) {
      close();
      return;
    }
    setSavingEffort(true);
    setEffortError("");
    try {
      await saveSettings({ "provider.reasoning_effort": next });
      setEffort(next);
      if (effortSelectRef.current?.querySelector('[role="menu"]')) close();
    } catch {
      setEffortError("Thinking effort was not saved. Try again.");
    } finally {
      setSavingEffort(false);
    }
  }
  const effortLabel = (v: string) =>
    !v ? "Auto" : v === "xhigh" ? "Extra high" : v[0].toUpperCase() + v.slice(1);
  const label = identityError
    ? "Status unavailable"
    : !info
      ? loading
        ? "Loading…"
        : "Status unknown"
      : !configured
        ? "Not configured"
        : model || "Select model";
  const status = identityError ? "Open AI Runtime to review the route." : connectionStatus(info).label;

  return (
    <>
      <div className="model-select composer-model-picker" ref={modelSelectRef}>
        <button
          type="button"
          className={
            "model-trigger" +
            (modelMenuOpen ? " is-open" : "") +
            (configured === false ? " is-unconfigured" : "")
          }
          onClick={() => open("models")}
          onKeyDown={(e) => {
            if (!menu && ["ArrowDown", "ArrowUp"].includes(e.key)) {
              e.preventDefault();
              open("models");
            }
          }}
          disabled={disabled}
          title={[info && providerLabel, label, status].filter(Boolean).join(" · ")}
          aria-description={status}
          aria-haspopup="dialog"
          aria-expanded={modelMenuOpen}
          aria-busy={modelsLoading || loading}
        >
          <PlugIcon size={14} className="model-trigger-icon" />
          <span className="sr-only">Model: </span>
          {info && <span className="model-trigger-provider">{providerLabel}{" "}</span>}
          <span className="model-trigger-label mono">{label}</span>
          <ChevronDownIcon size={13} className="model-trigger-chevron" />
        </button>
        {modelMenuOpen && (
          <div className="model-menu" role="dialog" tabIndex={-1} aria-label="Choose model" onKeyDown={navigate}>
            <div className="model-menu-header">
              <strong>{info ? providerLabel : "AI Runtime"}</strong>
              {info && !identityError && <ProviderState info={info} />}
              {configured && (
                <span className="model-menu-sub">
                  Applies to new turns across conversations until changed.
                </span>
              )}
            </div>
            {configured && !identityError && (
              <div className="model-search" role="none">
                <input type="search" aria-label="Search models" placeholder="Search models"
                  value={search} onChange={(event) => setSearch(event.target.value)} />
              </div>
            )}
            {(identityError || failure) && (
              <div role="alert" className="model-menu-error">
                {identityError ? "Could not refresh the active provider." : failure}
              </div>
            )}
            <div role="menu" aria-label="Provider and model">
            {loading || modelsLoading ? (
              <div className="model-menu-empty" role="status">
                Loading models…
              </div>
            ) : !identityError && configured && models.length > 0 ? (
              <div className="model-menu-list" role="group">
                {matchedModels.length === 0 && <div role="status" className="model-menu-empty">No matching models.</div>}
                {matchedModels.map((m) => (
                  <button
                    key={m}
                    type="button"
                    className={"model-item" + (m === model ? " is-active" : "")}
                    role="menuitemradio"
                    aria-checked={m === model}
                    aria-disabled={!!mutating}
                    onClick={() => void selectModel(m)}
                  >
                    <span className="model-item-label model-option-id mono">{m}</span>
                    {m === model && <CheckIcon size={14} className="model-item-check" aria-hidden="true" />}
                  </button>
                ))}
              </div>
            ) : configured === false && !identityError ? (
              <p className="model-menu-empty">Developer API key is not configured.</p>
            ) : (
              <>
                {!failure && !identityError && (
                  <div role="status" className="model-menu-empty">
                    No models available.
                  </div>
                )}
                <button
                  type="button"
                  role="menuitem"
                  className="model-item"
                  disabled={!!mutating}
                  onClick={() => void discover()}
                >
                  Retry
                </button>
              </>
            )}
            {mutating === "set-model" && <div role="status">Saving model…</div>}
            {onOpenSettings && (
              <button
                type="button"
                role="menuitem"
                className="model-item"
                onClick={() => {
                  close();
                  onOpenSettings();
                }}
              >
                Manage providers
              </button>
            )}
            </div>
          </div>
        )}
      </div>
      {maySetEffort && (
        <div className="model-select effort-select" ref={effortSelectRef}>
          <button
            type="button"
            className={"model-trigger" + (effortMenuOpen ? " is-open" : "")}
            onClick={() => open("effort")}
            onKeyDown={(e) => {
              if (!menu && ["ArrowDown", "ArrowUp"].includes(e.key)) {
                e.preventDefault();
                open("effort");
              }
            }}
            disabled={disabled}
            aria-label={"Thinking effort: " + effortLabel(selectedEffort)}
            aria-haspopup="menu"
            aria-expanded={effortMenuOpen}
            aria-busy={effort === null && !effortError}
          >
            <SlidersIcon size={14} className="model-trigger-icon" />
            <span className="model-trigger-label">{effortLabel(selectedEffort)}</span>
            <ChevronDownIcon size={13} className="model-trigger-chevron" />
          </button>
          {effortMenuOpen && (
            <div className="model-menu" role="menu" tabIndex={-1} onKeyDown={navigate} aria-label="Thinking effort">
              <div className="model-menu-header">
                <strong>Thinking effort</strong>
                <span className="model-menu-sub">
                  {effortLevels?.length ? "Applies to new turns. Auto uses the provider’s default." : "Auto uses the provider’s default."}
                </span>
                {effort && !selectedEffort && <span className="model-menu-sub">Saved preference is {effortLabel(effort)}.</span>}
              </div>
              {effortError && (
                <div className="model-menu-error" role="alert">
                  {effortError}
                </div>
              )}
              {waitingForEffort && <div role="status" className="model-menu-empty">Loading saved preference…</div>}
              {effort === null && effortError && (
                <button type="button" role="menuitem" className="model-item" onClick={() => {
                  setEffortError("");
                  setEffortRead((previous) => previous + 1);
                }}>Retry loading preference</button>
              )}
              <div className="model-menu-list" role="group">
                {["", ...(effortLevels ?? [])].map((value) => (
                  <button
                    key={label}
                    type="button"
                    className={"model-item" + (selectedEffort === value ? " is-active" : "")}
                    role="menuitemradio"
                    aria-checked={selectedEffort === value}
                    disabled={effort === null || !!mutating}
                    aria-disabled={savingEffort}
                    onClick={() => void selectEffort(value)}
                  >
                    <span className="model-item-label">{effortLabel(value)}</span>
                    {selectedEffort === value && (
                      <span className="model-item-check" aria-hidden="true">
                        <CheckIcon size={14} />
                      </span>
                    )}
                  </button>
                ))}
              </div>
              {effortLevels === null && (
                <>
                  {!modelsLoading && (
                    <button type="button" role="menuitem" className="model-item"
                      disabled={!!mutating} onClick={() => void discover()}>Refresh model capabilities</button>
                  )}
                  <div className="model-menu-empty" role="status">
                    {modelsLoading ? "Checking model capabilities…" : "The provider hasn’t reported effort levels."}
                  </div>
                  {failure && <div role="alert" className="model-menu-error">{failure}</div>}
                </>
              )}
              {effortLevels?.length === 0 && (
                <div className="model-menu-empty">This model uses the provider’s default effort.</div>
              )}
              {savingEffort && <div role="status">Saving effort…</div>}
            </div>
          )}
        </div>
      )}
    </>
  );
}
