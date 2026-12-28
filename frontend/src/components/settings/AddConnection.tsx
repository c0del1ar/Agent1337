import { useEffect, useRef, useState } from "react";
import { normalizeEndpointForUi, type ProviderSettingsController } from "./hooks/useProviderSettings";
import { endpointError, storageCopy } from "./providerFields";
import { ModelChoices } from "./ModelChoices";

type Props = { provider: ProviderSettingsController };

export function AddConnection({ provider: p }: Props) {
  const stepHeading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    stepHeading.current?.focus();
  }, [p.setup]);
  const [search, setSearch] = useState("");
  const { providerDraft: draft, setProviderDraft, preset, cpMsg } = p;
  const required = preset && !preset.keyOptional;
  const urlError = endpointError(draft.baseUrl, draft.protocol);
  const duplicate = p.customs.find(
    (c) =>
      c.name.toLowerCase() === draft.name.trim().toLowerCase() ||
      (c.protocol === draft.protocol &&
        normalizeEndpointForUi(c.baseUrl) === normalizeEndpointForUi(draft.baseUrl)),
  );
  const matches = p.presets.filter((item) => item.name.toLowerCase().includes(search.trim().toLowerCase()));
  return (
    <fieldset className="runtime-fields provider-form" disabled={p.busy}>
      <div className="runtime-actions">
        <h2 ref={stepHeading} tabIndex={-1} className="runtime-step-heading">
          Step {p.setup} of 3 · {p.setup === 1 ? "Choose provider type" : "Endpoint and authentication"}
        </h2>
        <button className="btn btn--ghost" onClick={p.cancelSetup}>
          Cancel
        </button>
      </div>
      {p.setup === 1 ? (
        <>
          <section>
            <strong>Custom</strong>
            <button className="connection-entry" onClick={() => p.chooseType()}>
              Custom OpenAI-compatible endpoint<span>Chat Completions API · Bearer token</span>
            </button>
            <button className="connection-entry" onClick={() => p.chooseType(undefined, "anthropic")}>
              Custom Anthropic-compatible endpoint<span>Messages API · x-api-key</span>
            </button>
          </section>
          {p.presetsLoading && <p role="status">Loading provider presets…</p>}
          {p.presets.length > 5 && (
            <input
              className="input"
              type="search"
              aria-label="Filter presets"
              placeholder="Filter presets"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          )}
          {search && !matches.length && <p>No matching presets.</p>}
          {[false, true].map((local) => {
            const items = matches.filter((item) => Boolean(item.keyOptional) === local);
            return (
              items.length > 0 && (
                <section key={String(local)}>
                  <strong>{local ? "Local or self-hosted" : "Hosted services"}</strong>
                  {items.map((item) => (
                    <div key={item.id} className="setup-choice">
                      <button className="connection-entry" onClick={() => p.chooseType(item)}>
                        {item.name}
                        <span>
                          {item.description || item.baseUrl}
                          {local && " · Key optional"}
                        </span>
                      </button>
                      {item.docs?.startsWith("https://") && (
                        <a
                          href={item.docs}
                          target="_blank"
                          rel="noreferrer"
                          aria-label={item.name + " documentation"}
                        >
                          Docs ↗
                        </a>
                      )}
                    </div>
                  ))}
                </section>
              )
            );
          })}
        </>
      ) : (
        <>
          {draft.protocol === "anthropic" && (
            <p>
              Anthropic Messages · Checks /models and sends new turns to /messages. Keys use the x-api-key
              header.
            </p>
          )}
          <label className="field">
            Name
            <input
              aria-label="Custom provider name"
              className="input"
              required
              aria-describedby={!draft.name.trim() ? "setup-name-hint" : undefined}
              value={draft.name}
              onChange={(e) => setProviderDraft({ ...draft, name: e.target.value })}
            />
          </label>
          {!draft.name.trim() && <span id="setup-name-hint">Enter a connection name.</span>}
          <label className="field">
            Base URL
            <input
              aria-label="Custom provider base URL"
              aria-describedby={duplicate ? "endpoint-guide setup-duplicate" : "endpoint-guide"}
              aria-invalid={(!!draft.baseUrl && !!urlError) || !!duplicate}
              className="input"
              value={draft.baseUrl}
              onChange={(e) => setProviderDraft({ ...draft, baseUrl: e.target.value, apiKey: "" })}
            />
          </label>
          <span id="endpoint-guide">
            {(draft.baseUrl && urlError) ||
              "Include the API prefix, such as https://example.org/v1. Changing this URL clears the draft key."}
          </span>
          {duplicate && !p.busy && (
            <p id="setup-duplicate" role="alert">
              Already saved as {duplicate.name}. Select that connection to edit it.
            </p>
          )}
          <label className="field">
            API key {required ? "(required)" : "(optional for servers without authentication)"}
            <input
              className="input"
              required={required}
              aria-describedby="setup-storage"
              autoComplete="off"
              aria-label={(preset?.name || "Custom provider") + " API key"}
              type={p.showProviderKey ? "text" : "password"}
              value={draft.apiKey}
              onChange={(e) => setProviderDraft({ ...draft, apiKey: e.target.value })}
            />
          </label>
          <button className="btn btn--ghost" onClick={() => p.setShowProviderKey(!p.showProviderKey)}>
            {p.showProviderKey ? "Hide key" : "Show key"}
          </button>
          <span className="settings-note" id="setup-storage">
            {storageCopy}
          </span>
          <p>
            Save this connection as inactive, then check its model list. Your current route stays unchanged.
          </p>
          <div className="runtime-actions">
            <button className="btn btn--ghost" onClick={p.backToTypes}>
              Back
            </button>
            <button
              className="btn btn--primary"
              disabled={!!duplicate || !!urlError || !draft.name.trim() || (required && !draft.apiKey.trim())}
              onClick={p.saveInactive}
            >
              {p.busy ? "Saving…" : "Save & continue"}
            </button>
          </div>
          {cpMsg && (
            <p role="alert">
              {cpMsg.msg}{" "}
              <button className="btn btn--ghost" onClick={() => p.loadCatalog()}>
                Reload catalog
              </button>
            </p>
          )}
        </>
      )}
    </fieldset>
  );
}

export function SetupModels({ provider: p }: Props) {
  const { discovery, providerDraft: draft } = p;
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    heading.current?.focus();
  }, []);
  const valid = draft.model.trim() && (discovery?.models?.includes(draft.model) || discovery?.error);
  return (
    <>
      <h2 ref={heading} tabIndex={-1} className="runtime-step-heading">
        Step 3 of 3 · Choose model and verify
      </h2>
      <p>Saved as inactive. Leaving setup keeps this connection.</p>
      <ModelChoices provider={p} />
      <fieldset className="runtime-fields" disabled={p.busy || p.draftStale}>
        {discovery?.error && (
          <>
            <label className="field">
              Manual model ID
              <input
                className="input"
                aria-describedby="setup-manual-warning"
                value={draft.model}
                onChange={(e) => p.setProviderDraft({ ...draft, model: e.target.value })}
              />
            </label>
            <p id="setup-manual-warning">
              Manual IDs are unverified and chat may fail. Activation checks again. Only unsupported discovery
              can prompt for unverified activation.
            </p>
          </>
        )}
        <div className="runtime-actions">
          <button className="btn btn--ghost" onClick={() => p.setEditing(true)}>
            Back to configuration
          </button>
          <button className="btn btn--ghost" onClick={p.discardAndReloadDraft}>
            Discard model choice
          </button>
          <button className="btn btn--ghost" disabled={!valid} onClick={() => p.finishSetup(false)}>
            Save only
          </button>
          <button className="btn btn--primary" disabled={!valid} onClick={() => p.finishSetup(true)}>
            {p.busy
              ? "Checking…"
              : discovery?.error
                ? "Save and retry activation"
                : "Save & use for new turns"}
          </button>
        </div>
      </fieldset>
    </>
  );
}
