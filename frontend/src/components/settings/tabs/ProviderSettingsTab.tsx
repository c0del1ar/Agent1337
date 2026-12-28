import { SettingsConfirmation } from "../SettingsConfirmation";
import { AddConnection, SetupModels } from "../AddConnection";
import { useEffect, useRef, useState } from "react";
import type { ProviderSettingsController } from "../hooks/useProviderSettings";
import { ModelChoices } from "../ModelChoices";
import { CustomFields } from "../CustomFields";
import { ManagedDetail } from "../ManagedDetail";
import { ConnectionList, ConnectionStatus, RuntimeOverview } from "../RuntimeOverview";
import { storageCopy as ENCRYPTION_COPY, endpointError } from "../providerFields";

export interface ProviderSettingsTabProps {
  provider: ProviderSettingsController;
}

export function ProviderSettingsTab({ provider }: ProviderSettingsTabProps) {
  const {
    info,
    identityLoading,
    identityError,
    catalogRevision,
    catalogLoaded,
    catalogLoading,
    catalogError,
    catalogIssues,
    catalogActiveError,
    presetsError,
    customs,
    customActive,
    providerView,
    draftStale,
    discardAndReloadDraft,
    pendingViewChange,
    confirmViewChange,
    cancelViewChange,
    providerDraft,
    hasStoredCustomKey,
    needsEndpointKeyDecision,
    savingProvider,
    activeModelError,
    repairInvalidCatalog,
    cpMsg,
    cpBusy,
    pendingConfirmation,
    confirmManualActivation,
    cancelManualConfirmation,
    saveProviderDraft,
    removeCustom,
    activateCustom,
    deactivateCustom,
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
  const activeCustom = providerView.kind === "custom" && customActive === providerView.id;
  const selectedCustom =
    providerView.kind === "custom" ? customs.find((c) => c.id === providerView.id) : undefined;

  const detailRef = useRef<HTMLDivElement>(null);
  const viewKey = providerView.kind === "custom" ? providerView.id : providerView.kind;
  const previousView = useRef(viewKey);
  useEffect(() => {
    if (previousView.current === viewKey) return;
    previousView.current = viewKey;
    const detail = detailRef.current;
    if (!window.matchMedia?.("(max-width: 900px)").matches || !detail) return;
    if (!detail.contains(document.activeElement)) {
      detail.focus({ preventScroll: true });
      detail.scrollIntoView?.({ block: "start" });
    }
  }, [viewKey]);

  const confirmationPanel = pendingConfirmation && (
    <SettingsConfirmation
      label="Confirm manual model activation"
      title="Confirm activation without endpoint verification"
      confirmLabel={cpBusy === pendingConfirmation.id ? "Activating…" : "Activate without verification"}
      onConfirm={() => void confirmManualActivation()}
      onCancel={cancelManualConfirmation}
      busy={cpBusy === pendingConfirmation.id}
      confirmDisabled={draftStale}
    >
      {pendingConfirmation.name} does not support <span className="mono">/models</span> discovery. Activate
      with manual model <span className="mono">{pendingConfirmation.model}</span>? The route will be marked{" "}
      <strong>Active · not verified</strong> until a later check succeeds.
    </SettingsConfirmation>
  );

  const viewChangePanel = pendingViewChange && (
    <SettingsConfirmation
      label="Discard unsaved provider changes"
      title="Discard unsaved changes?"
      confirmLabel="Discard changes"
      cancelLabel="Keep editing"
      onConfirm={confirmViewChange}
      onCancel={cancelViewChange}
      destructive
    >
      Discard the unsaved changes and leave this view? Your active provider stays in effect.
    </SettingsConfirmation>
  );

  return (
    <>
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
          <span className="project-inline-error-text">Could not load provider presets: {presetsError}</span>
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
            disabled={provider.busy}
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
            disabled={provider.busy}
            onClick={() => void deactivateCustom()}
          >
            {cpBusy === "off" ? "…" : "Deactivate custom provider"}
          </button>
        </div>
      )}
      {repairConfirmOpen && (
        <SettingsConfirmation
          label="Repair provider catalog"
          title="Remove invalid saved entries?"
          confirmLabel="Remove invalid entries"
          onCancel={() => setRepairConfirmOpen(false)}
          onConfirm={() => {
            setRepairConfirmOpen(false);
            void repairInvalidCatalog();
          }}
          busy={provider.busy}
          destructive
        >
          {catalogIssues.some((issue) => issue.index < 0) ? (
            <>
              The saved catalog cannot be read. Repair permanently deletes the entire catalog, including all
              stored provider keys.
            </>
          ) : (
            <>
              Valid providers are preserved. Invalid entries
              {catalogIssues.length > 0 ? ` (${catalogIssues.length})` : ""} and any stored credentials
              attached to them will be removed.
            </>
          )}{" "}
          If the active provider is invalid, the active setting is cleared so new turns use the Agent1337
          Developer API route.
        </SettingsConfirmation>
      )}
      {viewChangePanel}

      <RuntimeOverview provider={provider} />
      <div className="runtime-split">
        <ConnectionList provider={provider} />
        <div
          className="provider-detail"
          ref={detailRef}
          tabIndex={-1}
          role="region"
          aria-label="Connection details"
        >
          <a
            className="runtime-list-return"
            href="#runtime-connections"
            onClick={(event) => {
              event.preventDefault();
              const list = document.getElementById("runtime-connections");
              const target = list?.querySelector<HTMLButtonElement>("button[aria-current]:enabled") ?? list;
              target?.focus();
              target?.scrollIntoView?.({ block: "nearest" });
            }}
          >
            Back to connections
          </a>
          {providerView.kind === "builtin" && <ManagedDetail provider={provider} />}
          {providerView.kind === "custom" && (
            <>
              {draftStale ? (
                <div className="provider-confirm" role="status">
                  The catalog changed. Review the latest provider before saving or removing it.
                  <button type="button" className="btn btn--ghost btn--sm" onClick={discardAndReloadDraft}>
                    Discard draft and review latest
                  </button>
                </div>
              ) : (
                cpMsg?.kind === "error" && (
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    disabled={catalogLoading}
                    onClick={() => loadCatalog()}
                  >
                    Reload provider catalog
                  </button>
                )
              )}
              <div className="provider-detail-head">
                <strong>{selectedCustom?.name || "Provider"}</strong>
                <ConnectionStatus provider={provider} id={providerView.id} />
              </div>
              {provider.setup === 3 && !provider.editing ? (
                <>{pendingConfirmation ? confirmationPanel : <SetupModels provider={provider} />}</>
              ) : provider.editing ? (
                <>
                  {activeCustom && (
                    <p className="text-warn">
                      Saving changes the route for new turns immediately. The saved endpoint will be checked
                      again.
                    </p>
                  )}
                  <fieldset disabled={provider.busy} className="runtime-fields">
                    <CustomFields provider={provider} />
                  </fieldset>
                  <div className="runtime-actions">
                    <button
                      type="button"
                      className="btn btn--primary"
                      disabled={
                        draftStale ||
                        provider.busy ||
                        needsEndpointKeyDecision ||
                        Boolean(activeModelError) ||
                        !providerDraft.name.trim() ||
                        !!endpointError(providerDraft.baseUrl, providerDraft.protocol)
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

                    <button
                      className="btn btn--ghost"
                      disabled={provider.busy}
                      onClick={discardAndReloadDraft}
                    >
                      Cancel edits
                    </button>
                  </div>
                </>
              ) : (
                <>
                  <p className="mono">{selectedCustom?.baseUrl}</p>
                  <p>
                    {selectedCustom?.protocol === "anthropic"
                      ? "Anthropic Messages · x-api-key"
                      : "OpenAI-compatible"}{" "}
                    · {hasStoredCustomKey ? "Stored key" : "No key"}
                  </p>
                  <p className="settings-note">{ENCRYPTION_COPY}</p>
                  {!pendingConfirmation && <ModelChoices key={providerView.id} provider={provider} />}
                  {confirmationPanel}
                  {!pendingConfirmation && (
                    <fieldset
                      className="runtime-fields runtime-actions"
                      disabled={provider.busy || draftStale}
                    >
                      {provider.isDirty ? (
                        <>
                          <p>
                            {activeCustom
                              ? "Saving changes all new turns immediately."
                              : "Saving leaves this provider inactive."}
                          </p>
                          <button className="btn btn--primary" onClick={() => void saveProviderDraft()}>
                            Save model
                          </button>
                          <button className="btn btn--ghost" onClick={discardAndReloadDraft}>
                            Cancel selection
                          </button>
                        </>
                      ) : (
                        <>
                          <button className="btn btn--ghost" onClick={() => provider.setEditing(true)}>
                            Edit configuration
                          </button>
                          {activeCustom ? (
                            <button
                              type="button"
                              className="btn btn--ghost"
                              disabled={provider.busy}
                              onClick={() => void deactivateCustom()}
                            >
                              {cpBusy === "off" ? "…" : "Use managed API"}
                            </button>
                          ) : (
                            <button
                              type="button"
                              className="btn btn--ghost"
                              disabled={draftStale || cpBusy === providerView.id || savingProvider}
                              title="Probe GET /models and route chats through this provider; manual confirmation is required if discovery is unsupported"
                              onClick={() => void activateCustom(providerView.id)}
                            >
                              {cpBusy === providerView.id ? "Checking…" : "Use this provider"}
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
                        </>
                      )}
                    </fieldset>
                  )}
                  {activeCustom && (
                    <p className="settings-note">
                      Switching to the managed API sends new turns there. It requires a managed key.
                    </p>
                  )}
                </>
              )}
              {cpMsg && (
                <span
                  className={
                    cpMsg.kind === "ok" ? "text-ok" : cpMsg.kind === "warn" ? "text-warn" : "text-error"
                  }
                  role={cpMsg.kind === "error" ? "alert" : "status"}
                >
                  {cpMsg.msg}
                </span>
              )}
              {removeConfirmId === providerView.id && (
                <SettingsConfirmation
                  label="Remove provider"
                  title={`Remove ${removeConfirmName}?`}
                  confirmLabel="Remove provider"
                  onCancel={() => setRemoveConfirmId(null)}
                  onConfirm={() => {
                    const id = removeConfirmId;
                    setRemoveConfirmId(null);
                    if (id) void removeCustom(id);
                  }}
                  busy={cpBusy === "remove"}
                  destructive
                >
                  {activeCustom
                    ? "This is the active provider. Removing it switches new turns to the Agent1337 Developer API route; if no Developer API key is configured, chats will remain unconfigured until you activate one."
                    : "This removes the saved endpoint and its stored API key. Existing conversations are not deleted."}
                </SettingsConfirmation>
              )}
            </>
          )}

          {providerView.kind === "add" && <AddConnection provider={provider} />}
        </div>
      </div>
    </>
  );
}
