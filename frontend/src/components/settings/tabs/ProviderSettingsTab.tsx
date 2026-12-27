import type { ProviderSettingsController } from "../hooks/useProviderSettings";
import { EyeIcon, EyeOffIcon, PlusIcon } from "../../icons";

function formatCredits(n: number): string {
  if (Number.isInteger(n)) return n.toLocaleString();
  return n.toLocaleString(undefined, { maximumFractionDigits: 2 });
}

export interface ProviderSettingsTabProps {
  provider: ProviderSettingsController;
}

export function ProviderSettingsTab({ provider }: ProviderSettingsTabProps) {
  const {
    info,
    account,
    balanceMsg,
    apiKey,
    setApiKey,
    activating,
    saved,
    testing,
    testResult,
    customs,
    customActive,
    providerView,
    setProviderView,
    providerDraft,
    setProviderDraft,
    showProviderKey,
    setShowProviderKey,
    savingProvider,
    cpName,
    setCpName,
    cpUrl,
    setCpUrl,
    cpKey,
    setCpKey,
    cpMsg,
    presets,
    cpModel,
    setCpModel,
    pickedPreset,
    setPickedPreset,
    presetKey,
    setPresetKey,
    presetModel,
    setPresetModel,
    presetBusy,
    cpBusy,
    refreshBalance,
    startAddProvider,
    addPresetAndActivate,
    addCustom,
    openCustom,
    saveProviderDraft,
    removeCustom,
    activateCustom,
    deactivateCustom,
    activate,
    test,
  } = provider;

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
                    onClick={startAddProvider}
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
                          {info?.custom ? (
                            <span className="pill pill--muted mono">inactive</span>
                          ) : info?.hasKey ? (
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
                                    Inactive — active provider is{" "}
                                    <span className="mono">{info.customName || "a custom provider"}</span>.
                                  </>
                                ) : (
                                  <>
                                    Agent1337 — <span className="mono">{info?.baseUrl || "…"}</span>
                                    {info?.model ? (
                                      <> · model <span className="mono">{info.model}</span></>
                                    ) : null}
                                  </>
                                )}
                              </div>
                            </div>
                          </div>

                          <div className="settings-row">
                            <div className="settings-row-text">
                              <div className="settings-row-title">API key</div>
                              <div className="settings-row-desc">
                                {info?.custom ? (
                                  "Managed credential status is hidden while a custom provider is active. Paste a managed key to switch back to the built-in Developer API."
                                ) : info?.hasKey ? (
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
                                disabled={testing || Boolean(info?.custom)}
                                title={
                                  info?.custom
                                    ? "Managed endpoint test is unavailable while a custom provider is active"
                                    : "Test the active provider connection"
                                }
                              >
                                {testing ? "…" : "Test"}
                              </button>
                            </div>
                          </div>

                          <div className="settings-row">
                            <div className="settings-row-text">
                              <div className="settings-row-title">Credits &amp; usage</div>
                              <div className="settings-row-desc">
                                {info?.custom ? (
                                  "Credits & usage are available only while the Agent1337 Developer API is active."
                                ) : balanceLine ? (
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
                                onClick={() => void refreshBalance()}
                                disabled={Boolean(info?.custom)}
                                title={
                                  info?.custom
                                    ? "Managed balance is unavailable while a custom provider is active"
                                    : "Refresh balance and usage"
                                }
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
  );
}
