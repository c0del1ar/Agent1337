import { useEffect, useState } from "react";
import type { ProviderSettingsController } from "../hooks/useProviderSettings";
import { EyeIcon, EyeOffIcon, PlusIcon } from "../../icons";

function formatCredits(n: number): string {
  if (Number.isInteger(n)) return n.toLocaleString();
  return n.toLocaleString(undefined, { maximumFractionDigits: 2 });
}

function verificationLabel(state?: string): { label: string; tone: "ok" | "warn" | "error" | "idle" } {
  switch (state) {
    case "endpoint_verified":
      return { label: "Endpoint verified", tone: "ok" };
    case "active_unverified":
      return { label: "Active · not verified", tone: "warn" };
    case "auth_failed":
      return { label: "Auth failed", tone: "error" };
    case "connection_failed":
      return { label: "Connection failed", tone: "error" };
    case "model_unavailable":
      return { label: "Model unavailable", tone: "error" };
    case "redirect_blocked":
      return { label: "Redirect blocked", tone: "error" };
    case "timeout":
      return { label: "Timed out", tone: "error" };
    case "verification_unavailable":
      return { label: "Verification unavailable", tone: "warn" };
    case "not_configured":
      return { label: "Not configured", tone: "warn" };
    case "not_checked":
      return { label: "Active · not checked", tone: "idle" };
    default:
      return { label: "Not checked", tone: "idle" };
  }
}

const ENCRYPTION_COPY =
  "Provider API keys are encrypted in local settings. The encryption key is stored in your operating system's keyring when available, with a local key-file fallback.";

export interface ProviderSettingsTabProps {
  provider: ProviderSettingsController;
}

export function ProviderSettingsTab({ provider }: ProviderSettingsTabProps) {
  const {
    info,
    account,
    balanceMsg,
    balanceLoading,
    identityStatus,
    identityLoading,
    identityError,
    catalogRevision,
    catalogLoaded,
    catalogLoading,
    catalogError,
    catalogIssues,
    catalogActiveError,
    presetsLoading,
    presetsError,
    apiKey,
    setApiKey,
    activating,
    saved,
    testing,
    testResult,
    customs,
    customActive,
    providerView,
    draftStale,
    discardAndReloadDraft,
    requestViewChange,
    pendingViewChange,
    confirmViewChange,
    cancelViewChange,
    providerDraft,
    setProviderDraft,
    showProviderKey,
    setShowProviderKey,
    clearProviderKey,
    setClearProviderKey,
    endpointChanged,
    hasStoredCustomKey,
    needsEndpointKeyDecision,
    savingProvider,
    activeCustomSelected,
    activeModelError,
    canActivateManaged,
    activateManagedFromForm,
    repairInvalidCatalog,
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
    pendingConfirmation,
    confirmManualActivation,
    cancelManualConfirmation,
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
    loadIdentity,
    loadCatalog,
  } = provider;

  const [removeConfirmId, setRemoveConfirmId] = useState<string | null>(null);
  const [removeConfirmName, setRemoveConfirmName] = useState("");
  const [repairConfirmOpen, setRepairConfirmOpen] = useState(false);

  useEffect(() => {
    setRepairConfirmOpen(false);
    setRemoveConfirmId(null);
  }, [catalogRevision]);

  // Close a stale remove confirmation if the selected provider/view changes.
  useEffect(() => {
    if (providerView.kind !== "custom" || providerView.id !== removeConfirmId) {
      setRemoveConfirmId(null);
    }
  }, [providerView, removeConfirmId]);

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

  const managedVerification = verificationLabel(info?.verification);
  const customVerification = verificationLabel(info?.verification);
  const activeCustom = providerView.kind === "custom" && customActive === providerView.id;
  const selectedCustom =
    providerView.kind === "custom" ? customs.find((c) => c.id === providerView.id) : undefined;

  const confirmationPanel = pendingConfirmation && (
    <div className="provider-confirm" role="alertdialog" aria-label="Confirm manual model activation">
      <div className="provider-confirm-title">Confirm activation without endpoint verification</div>
      <p className="provider-confirm-text">
        {pendingConfirmation.name} does not support <span className="mono">/models</span> discovery.
        Activate with manual model <span className="mono">{pendingConfirmation.model}</span>? The route
        will be marked <strong>Active · not verified</strong> until a later check succeeds.
      </p>
      <div className="provider-confirm-actions">
        <button
          type="button"
          className="btn btn--primary btn--sm"
          disabled={cpBusy === pendingConfirmation.id}
          onClick={() => void confirmManualActivation()}
        >
          {cpBusy === pendingConfirmation.id ? "Activating…" : "Activate without verification"}
        </button>
        <button type="button" className="btn btn--ghost btn--sm" onClick={cancelManualConfirmation}>
          Cancel
        </button>
      </div>
    </div>
  );

  const viewChangePanel = pendingViewChange && (
    <div className="provider-confirm" role="alertdialog" aria-label="Discard unsaved provider changes">
      <div className="provider-confirm-title">Discard unsaved changes?</div>
      <p className="provider-confirm-text">
        The provider form has unsaved changes. Discard them and leave this view? The active provider is
        unchanged.
      </p>
      <div className="provider-confirm-actions">
        <button type="button" className="btn btn--danger btn--sm" onClick={confirmViewChange}>
          Discard changes
        </button>
        <button type="button" className="btn btn--ghost btn--sm" onClick={cancelViewChange}>
          Keep editing
        </button>
      </div>
    </div>
  );

  return (
    <>
      <div className="settings-page-head">
        <div>
          <div className="settings-page-title">Providers</div>
          <p className="settings-page-desc">
            Registered API forms and custom OpenAI-compatible endpoints — the active provider routes
            every new conversation.
          </p>
        </div>
        <button type="button" className="btn btn--primary" onClick={startAddProvider}>
          <PlusIcon size={14} />
          <span>Add provider</span>
        </button>
      </div>

      {identityLoading && info && (
        <p className="text-muted settings-note" role="status">
          Refreshing provider status…
        </p>
      )}
      {identityError && (
        <div className="project-inline-error project-inline-error--action" role="alert">
          <span className="project-inline-error-text">
            Could not {info ? "refresh" : "load"} provider status: {identityError}
            {info ? ". Showing last loaded status." : ""}
          </span>
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => loadIdentity()}>
            Retry
          </button>
        </div>
      )}
      {catalogError && (
        <div className="project-inline-error project-inline-error--action" role="alert">
          <span className="project-inline-error-text">
            Could not load provider catalog: {catalogError}
            {catalogLoaded ? " — showing last loaded data; reload before changing providers." : ""}
          </span>
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => loadCatalog()}>
            Retry
          </button>
        </div>
      )}
      {presetsError && (
        <div className="project-inline-error project-inline-error--action" role="alert">
          <span className="project-inline-error-text">
            Could not load provider presets: {presetsError}
          </span>
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => loadCatalog()}>
            Retry
          </button>
        </div>
      )}
      {catalogIssues.length > 0 && (
        <div className="project-inline-error project-inline-error--action" role="alert">
          <span className="project-inline-error-text">
            <strong>Saved custom provider catalog has invalid entries.</strong>{" "}
            {catalogIssues.map((issue, i) => (
              <span key={`${issue.index}-${i}`}>
                {i > 0 ? " · " : ""}
                {issue.name || issue.id || "entry"} — {issue.error}
              </span>
            ))}
          </span>
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            disabled={cpBusy === "repair"}
            onClick={() => setRepairConfirmOpen(true)}
          >
            Repair catalog
          </button>
        </div>
      )}
      {catalogActiveError && (
        <div className="project-inline-error project-inline-error--action" role="alert">
          <span className="project-inline-error-text">{catalogActiveError}</span>
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            disabled={cpBusy === "off"}
            onClick={() => void deactivateCustom()}
          >
            {cpBusy === "off" ? "…" : "Deactivate custom provider"}
          </button>
        </div>
      )}
      {repairConfirmOpen && (
        <div className="provider-confirm" role="alertdialog" aria-label="Repair provider catalog">
          <div className="provider-confirm-title">Remove invalid saved entries?</div>
          <p className="provider-confirm-text">
            {catalogIssues.some((issue) => issue.index < 0) ? (
              <>The saved catalog cannot be read. Repair permanently deletes the entire catalog, including all stored provider keys.</>
            ) : (
              <>Valid providers are preserved. Invalid entries
            {catalogIssues.length > 0 ? ` (${catalogIssues.length})` : ""} and any stored credentials
            attached to them will be removed.</>
            )}{" "}
            If the active provider is invalid, the active setting is
            cleared so new conversations use the Agent1337 Developer API route.
          </p>
          <div className="provider-confirm-actions">
            <button
              type="button"
              className="btn btn--danger btn--sm"
              disabled={cpBusy === "repair"}
              onClick={() => {
                setRepairConfirmOpen(false);
                void repairInvalidCatalog();
              }}
            >
              {cpBusy === "repair" ? "Repairing…" : "Remove invalid entries"}
            </button>
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              disabled={cpBusy === "repair"}
              onClick={() => setRepairConfirmOpen(false)}
            >
              Cancel
            </button>
          </div>
        </div>
      )}
      {viewChangePanel}

      <div className="providers-layout">
        {/* master list */}
        <aside className="providers-list">
          <div className="section-label">Registered</div>
          <button
            type="button"
            className={`provider-row ${providerView.kind === "builtin" ? "is-selected" : ""}`}
            onClick={() => requestViewChange({ kind: "builtin" })}
          >
            <span className="provider-row-name">Agent1337 Developer API</span>
            <span
              className={`provider-dot ${!info?.custom && info?.hasKey ? "is-on" : ""}`}
              title={!info?.custom && info?.hasKey ? "Active" : "Not active"}
            />
          </button>
          <div className="section-label">Custom providers</div>
          {catalogLoading && customs.length === 0 && (
            <p className="provider-list-empty" role="status">Loading custom providers…</p>
          )}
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
          {!catalogLoading && !catalogError && customs.length === 0 && (
            <p className="provider-list-empty">No custom providers yet — use Add provider.</p>
          )}
        </aside>

        {/* detail pane */}
        <div className="provider-detail">
          {providerView.kind === "builtin" && (
            <>
              <div className="provider-detail-head">
                <span className="provider-detail-name">Agent1337 Developer API</span>
                {info ? (
                  info.custom ? (
                    <span className="pill pill--muted mono">inactive</span>
                  ) : info.hasKey ? (
                    <span className="pill pill--ok mono">Active</span>
                  ) : (
                    <span className="pill pill--muted mono">not set</span>
                  )
                ) : identityLoading || identityStatus === "loading" ? (
                  <span className="pill pill--muted mono">loading</span>
                ) : identityError || identityStatus === "error" ? (
                  <span className="pill pill--error mono">status unavailable</span>
                ) : (
                  <span className="pill pill--muted mono">unknown</span>
                )}
                {info && !info.custom && info.hasKey && (
                  <span
                    className={`pill pill--${managedVerification.tone === "ok" ? "ok" : managedVerification.tone === "error" ? "error" : managedVerification.tone === "warn" ? "warn" : "muted"} mono`}
                    title="Session verification state for the active route"
                  >
                    {managedVerification.label}
                  </span>
                )}
              </div>
              {!info && (identityLoading || identityStatus === "loading") && (
                <div className="provider-status-state" role="status">
                  Loading provider status…
                </div>
              )}
              {!info && !(identityLoading || identityStatus === "loading") && (identityError || identityStatus === "error") && (
                <p className="text-muted settings-note" role="status">
                  Provider status unavailable — use Retry above.
                </p>
              )}
              {!info && !(identityLoading || identityStatus === "loading") && !identityError && identityStatus !== "error" && (
                <p className="text-muted settings-note" role="status">
                  Provider status is not available in this environment.
                </p>
              )}
              {info && (
                <>
                  <div className="settings-rows">
                    <div className="settings-row">
                      <div className="settings-row-text">
                        <div className="settings-row-title">Endpoint</div>
                        <div className="settings-row-desc">
                          {info.custom ? (
                            <>
                              Inactive — active provider is{" "}
                              <span className="mono">{info.customName || "a custom provider"}</span>.
                            </>
                          ) : (
                            <>
                              Agent1337 — <span className="mono">{info.baseUrl || "…"}</span>
                              {info.model ? (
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
                          {info.custom ? (
                            "Managed credential status is hidden while a custom provider is active. Paste a managed key to switch back to the built-in Developer API."
                          ) : info.hasKey ? (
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
                            if (e.key === "Enter" && canActivateManaged) {
                              e.preventDefault();
                              void activateManagedFromForm();
                            }
                          }}
                        />
                        <button
                          type="button"
                          className="btn btn--primary btn--sm"
                          onClick={() => void activateManagedFromForm()}
                          disabled={!canActivateManaged}
                        >
                          {activating ? "…" : "Activate"}
                        </button>
                        <button
                          type="button"
                          className="btn btn--ghost btn--sm"
                          onClick={test}
                          disabled={testing || Boolean(info.custom) || !info.hasKey}
                          title={
                            info.custom
                              ? "Managed endpoint test is unavailable while a custom provider is active"
                              : "Tests GET /models discovery only — does not test chat inference or billing. Balance is refreshed separately."
                          }
                        >
                          {testing ? "…" : "Test endpoint"}
                        </button>
                      </div>
                    </div>

                    <div className="settings-row">
                      <div className="settings-row-text">
                        <div className="settings-row-title">Credits &amp; usage</div>
                        <div className="settings-row-desc">
                          {info.custom ? (
                            "Credits & usage are available only while the Agent1337 Developer API is active."
                          ) : balanceLoading && !account ? (
                            "Loading balance…"
                          ) : balanceLine ? (
                            <>
                              Balance: <strong>{balanceLine}</strong>
                              {usageLine ? <> — {usageLine}</> : null}
                            </>
                          ) : (
                            <>
                              {balanceMsg ??
                                (info.hasKey
                                  ? "Balance not loaded — use Refresh."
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
                          disabled={Boolean(info.custom) || !info.hasKey || balanceLoading}
                          title={
                            info.custom
                              ? "Managed balance is unavailable while a custom provider is active"
                              : "Refresh balance and usage from /api/me"
                          }
                        >
                          {balanceLoading ? "…" : "Refresh"}
                        </button>
                      </div>
                    </div>
                  </div>

                  {saved && (
                    <p
                      className={`settings-feedback ${
                        saved.kind === "ok" ? "text-ok" : saved.kind === "warn" ? "text-warn" : "text-error"
                      }`}
                      role={saved.kind === "error" ? "alert" : "status"}
                    >
                      {saved.msg}
                    </p>
                  )}
                  {testResult && (
                    <p
                      className={`settings-feedback ${
                        testResult.startsWith("OK") ? "text-ok" : "text-error"
                      }`}
                      role={testResult.startsWith("OK") ? "status" : "alert"}
                    >
                      {testResult}
                    </p>
                  )}
                  <p className="text-muted settings-note">
                    {ENCRYPTION_COPY} Keys are sent only to the active endpoint and are never written to the
                    audit trail or logs.
                  </p>
                </>
              )}
            </>
          )}

          {providerView.kind === "custom" && (
            <>
              {draftStale ? (
                <div className="provider-confirm" role="status">
                  The catalog changed. Review the latest provider before saving or removing it.
                  <button type="button" className="btn btn--ghost btn--sm" onClick={discardAndReloadDraft}>
                    Discard draft and review latest
                  </button>
                </div>
              ) : cpMsg?.kind === "error" && (
                <button type="button" className="btn btn--ghost btn--sm" disabled={catalogLoading} onClick={() => loadCatalog()}>
                  Reload provider catalog
                </button>
              )}
              <div className="provider-detail-head">
                <span className="provider-detail-name">{providerDraft.name || "Provider"}</span>
                {activeCustom ? (
                  <>
                    <span className="pill pill--ok mono">Active</span>
                    <span
                      className={`pill pill--${customVerification.tone === "ok" ? "ok" : customVerification.tone === "error" ? "error" : customVerification.tone === "warn" ? "warn" : "muted"} mono`}
                      title="Session verification state for the active route"
                    >
                      {customVerification.label}
                    </span>
                  </>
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
                {endpointChanged && hasStoredCustomKey && (
                  <div className="provider-endpoint-warning" role="alert">
                    <p className="settings-note">
                      Endpoint changed. The saved API key belongs to the previous endpoint
                      {selectedCustom ? <> (<span className="mono">{selectedCustom.baseUrl}</span>)</> : null}. Enter a new key to
                      replace it, or explicitly choose to continue without a key for the new endpoint.
                    </p>
                    <label className="provider-clear-key">
                      <input
                        type="checkbox"
                        checked={clearProviderKey}
                        aria-label="Clear saved API key and continue without a key"
                        disabled={providerDraft.apiKey.trim().length > 0}
                        onChange={(e) => setClearProviderKey(e.target.checked)}
                      />
                      <span>Clear saved key and continue without a key</span>
                    </label>
                  </div>
                )}
                {!endpointChanged && hasStoredCustomKey && (
                  <div className="provider-endpoint-warning">
                    <p className="settings-note">
                      Leave the API key field blank to keep the stored key. Removing it makes this endpoint
                      unauthenticated{activeCustomSelected ? " for the active connection" : ""}; this takes
                      effect only after you save.{" "}
                      {activeCustomSelected
                        ? "The active route stays unchanged until Save succeeds."
                        : ""}
                    </p>
                    <label className="provider-clear-key">
                      <input
                        type="checkbox"
                        checked={clearProviderKey}
                        aria-label="Remove stored API key and continue without a key"
                        disabled={providerDraft.apiKey.trim().length > 0}
                        onChange={(e) => setClearProviderKey(e.target.checked)}
                      />
                      <span>Remove stored API key and continue without a key</span>
                    </label>
                  </div>
                )}
                <label className="field">
                  <span>API key (optional for local servers)</span>
                  <div className="provider-key-wrap">
                    <input
                      className="input settings-input mono"
                      type={showProviderKey ? "text" : "password"}
                      value={providerDraft.apiKey}
                      aria-label="Provider API key"
                      placeholder={
                        clearProviderKey && !providerDraft.apiKey.trim()
                          ? "Stored key will be removed on save"
                          : hasStoredCustomKey
                            ? endpointChanged
                              ? "Enter a replacement key for the new endpoint"
                              : "Stored key present — leave blank to keep, or type a new key"
                            : "Optional for local endpoints"
                      }
                      onChange={(e) => {
                        setProviderDraft({ ...providerDraft, apiKey: e.target.value });
                        if (e.target.value.trim()) setClearProviderKey(false);
                      }}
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
                  <span>
                    {activeCustomSelected
                      ? "Model (required for the active provider)"
                      : "Model (optional — manual model)"}
                  </span>
                  <input
                    className={`input settings-input mono${activeModelError ? " is-invalid" : ""}`}
                    value={providerDraft.model}
                    aria-label="Provider model"
                    aria-invalid={activeModelError ? true : undefined}
                    title="Used when /models discovery is unsupported; manual activation requires explicit confirmation"
                    onChange={(e) => setProviderDraft({ ...providerDraft, model: e.target.value })}
                  />
                </label>
                {activeModelError && (
                  <p className="settings-feedback text-error" role="alert">
                    {activeModelError}
                  </p>
                )}
                <p className="text-muted settings-note">
                  {ENCRYPTION_COPY} Endpoint changes require an explicit key decision; credentials are
                  never reused across different endpoints.
                </p>
              </div>
              {confirmationPanel}
              <div className="settings-actions">
                <button
                  type="button"
                  className="btn btn--primary"
                  disabled={
                    draftStale ||
                    savingProvider ||
                    needsEndpointKeyDecision ||
                    Boolean(activeModelError) ||
                    !providerDraft.name.trim() ||
                    !providerDraft.baseUrl.trim().startsWith("http")
                  }
                  title={
                    activeModelError
                      ? activeModelError
                      : needsEndpointKeyDecision
                        ? "Enter a replacement key or explicitly choose to continue without a key"
                        : undefined
                  }
                  onClick={() => void saveProviderDraft()}
                >
                  {savingProvider ? "Saving…" : "Save changes"}
                </button>
                {activeCustom ? (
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
                    disabled={draftStale || cpBusy === providerView.id || savingProvider}
                    title="Probe GET /models and route chats through this provider; manual confirmation is required if discovery is unsupported"
                    onClick={() => void activateCustom(providerView.id)}
                  >
                    {cpBusy === providerView.id ? "Checking…" : "Activate"}
                  </button>
                )}
                <button
                  type="button"
                  className="btn btn--danger btn--sm provider-remove"
                  disabled={draftStale || cpBusy === "remove" || savingProvider}
                  onClick={() => {
                    setRemoveConfirmId(providerView.id);
                    setRemoveConfirmName(providerDraft.name || "this provider");
                  }}
                >
                  Remove
                </button>
                {cpMsg && (
                  <span
                    className={cpMsg.kind === "ok" ? "text-ok" : cpMsg.kind === "warn" ? "text-warn" : "text-error"}
                    role={cpMsg.kind === "error" ? "alert" : "status"}
                  >
                    {cpMsg.msg}
                  </span>
                )}
              </div>
              {removeConfirmId === providerView.id && (
                <div className="provider-confirm" role="alertdialog" aria-label="Remove provider">
                  <div className="provider-confirm-title">Remove {removeConfirmName}?</div>
                  <p className="provider-confirm-text">
                    {activeCustom
                      ? "This is the active provider. Removing it switches new conversations to the Agent1337 Developer API route; if no Developer API key is configured, chats will remain unconfigured until you activate one."
                      : "This removes the saved endpoint and its stored API key. Existing conversations are not deleted."}
                  </p>
                  <div className="provider-confirm-actions">
                    <button
                      type="button"
                      className="btn btn--danger btn--sm"
                      disabled={cpBusy === "remove"}
                      onClick={() => {
                        const id = removeConfirmId;
                        setRemoveConfirmId(null);
                        if (id) void removeCustom(id);
                      }}
                    >
                      {cpBusy === "remove" ? "Removing…" : "Remove provider"}
                    </button>
                    <button
                      type="button"
                      className="btn btn--ghost btn--sm"
                      disabled={cpBusy === "remove"}
                      onClick={() => setRemoveConfirmId(null)}
                    >
                      Cancel
                    </button>
                  </div>
                </div>
              )}
            </>
          )}

          {providerView.kind === "add" && (
            <>
              <div className="provider-detail-head">
                <span className="provider-detail-name">Add provider</span>
              </div>
              {confirmationPanel}
              <div className="settings-sublabel">Quick add — known providers</div>
              {presetsLoading && presets.length === 0 && (
                <p className="settings-feedback text-muted" role="status">Loading provider presets…</p>
              )}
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
                              setPresetKey("");
                              setPresetModel("");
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
                              title={
                                added
                                  ? "Activate with the stored key and model"
                                  : "Save this endpoint and probe GET /models; manual confirmation may be required"
                              }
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
                    <span>Model (optional — manual model)</span>
                    <input
                      className="input settings-input mono"
                      placeholder="Model (optional)"
                      aria-label="Custom provider model"
                      title="Used when /models discovery is unsupported; manual activation requires explicit confirmation"
                      value={cpModel}
                      onChange={(e) => setCpModel(e.target.value)}
                    />
                  </label>
                </div>
                <p className="text-muted settings-note">{ENCRYPTION_COPY}</p>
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
                <p
                  className={`settings-feedback ${cpMsg.kind === "ok" ? "text-ok" : cpMsg.kind === "warn" ? "text-warn" : "text-error"}`}
                  role={cpMsg.kind === "error" ? "alert" : "status"}
                >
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
