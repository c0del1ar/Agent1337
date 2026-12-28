import { EyeIcon, EyeOffIcon } from "../icons";
import type { ProviderSettingsController } from "./hooks/useProviderSettings";
import { endpointError, storageCopy } from "./providerFields";

export function CustomFields({ provider }: { provider: ProviderSettingsController }) {
  const {
    providerDraft,
    setProviderDraft,
    showProviderKey,
    setShowProviderKey,
    clearProviderKey,
    setClearProviderKey,
    endpointChanged,
    hasStoredCustomKey,
    activeCustomSelected,
    activeModelError,
    customs,
    providerView,
  } = provider;
  const urlError = endpointError(providerDraft.baseUrl, providerDraft.protocol);
  const selectedCustom =
    providerView.kind === "custom" ? customs.find((c) => c.id === providerView.id) : undefined;
  return (
    <div className="provider-form">
      {providerDraft.protocol === "anthropic" && <p>Anthropic Messages · x-api-key</p>}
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
          aria-invalid={!!urlError}
          aria-describedby={urlError ? "edit-url-error" : undefined}
          onChange={(e) => {
            setProviderDraft({ ...providerDraft, baseUrl: e.target.value, apiKey: "" });
            setClearProviderKey(false);
            setShowProviderKey(false);
          }}
        />
      </label>
      <span className="settings-note">Changing the URL clears any draft key and removal choice.</span>
      {urlError && (
        <p id="edit-url-error" role="alert">
          {urlError}
        </p>
      )}
      {endpointChanged && hasStoredCustomKey && (
        <div className="provider-endpoint-warning" role="alert">
          <p className="settings-note">
            Endpoint changed. The saved API key belongs to the previous endpoint
            {selectedCustom ? (
              <>
                {" "}
                (<span className="mono">{selectedCustom.baseUrl}</span>)
              </>
            ) : null}
            . Enter a new key to replace it, or explicitly choose to continue without a key for the new
            endpoint.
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
            unauthenticated{activeCustomSelected ? " for the active connection" : ""}; this takes effect only
            after you save.{" "}
            {activeCustomSelected ? "The active route stays unchanged until Save succeeds." : ""}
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
      <div className="field">
        <label htmlFor="edit-provider-key">API key (optional for local servers)</label>
        <div className="provider-key-wrap">
          <input
            className="input settings-input mono"
            type={showProviderKey ? "text" : "password"}
            value={providerDraft.apiKey}
            id="edit-provider-key"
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
      </div>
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
          aria-describedby={activeModelError ? "edit-model-error" : undefined}
          title="Used when /models discovery is unsupported; manual activation requires explicit confirmation"
          onChange={(e) => setProviderDraft({ ...providerDraft, model: e.target.value })}
        />
      </label>
      {activeModelError && (
        <p id="edit-model-error" className="settings-feedback text-error" role="alert">
          {activeModelError}
        </p>
      )}
      <p className="text-muted settings-note">
        {storageCopy} Endpoint changes require an explicit key decision; credentials are never reused across
        different endpoints.
      </p>
    </div>
  );
}
