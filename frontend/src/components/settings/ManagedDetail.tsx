import { useState } from "react";
import type { ProviderSettingsController } from "./hooks/useProviderSettings";
import { ConnectionStatus } from "./RuntimeOverview";
import { storageCopy } from "./providerFields";
import { ModelChoices } from "./ModelChoices";

function formatCredits(n: number): string {
  if (Number.isInteger(n)) return n.toLocaleString();
  return n.toLocaleString(undefined, { maximumFractionDigits: 2 });
}

export function ManagedDetail({ provider }: { provider: ProviderSettingsController }) {
  const {
    info,
    account,
    balanceMsg,
    balanceLoading,
    identityLoading,
    identityStatus,
    identityError,
    apiKey,
    setApiKey,
    activating,
    saved,
    testing,
    canActivateManaged,
    activateManagedFromForm,
    test,
    refreshBalance,
  } = provider;
  const [visible, setVisible] = useState(false);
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
          account.usage.creditsUsed !== undefined
            ? `${formatCredits(account.usage.creditsUsed)} credits`
            : null,
          account.usage.tokensIn ? `${account.usage.tokensIn} tok in` : null,
          account.usage.tokensOut ? `${account.usage.tokensOut} tok out` : null,
        ]
          .filter(Boolean)
          .join(" · ")}`
      : null;

  return (
    <>
      <div className="provider-detail-head">
        <strong>Agent1337 Developer API</strong>
        <ConnectionStatus provider={provider} />
      </div>
      {!info && (identityLoading || identityStatus === "loading") && (
        <div className="provider-status-state" role="status">
          Loading provider status…
        </div>
      )}
      {!info &&
        !(identityLoading || identityStatus === "loading") &&
        (identityError || identityStatus === "error") && (
          <p className="text-muted settings-note" role="status">
            Provider status unavailable — use Retry above.
          </p>
        )}
      {!info &&
        !(identityLoading || identityStatus === "loading") &&
        !identityError &&
        identityStatus !== "error" && (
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
                    </>
                  )}
                </div>
              </div>
            </div>

            {!info.custom && info.hasKey && <ModelChoices provider={provider} />}
            {info.custom && (
              <button
                className="btn btn--ghost"
                disabled={provider.busy || !!apiKey}
                onClick={provider.deactivateCustom}
              >
                Use managed API
              </button>
            )}
            <div className="settings-row">
              <div className="settings-row-text">
                <div className="settings-row-title">API key</div>
                <div className="settings-row-desc">
                  {info.custom ? (
                    "Managed credential status is hidden while a custom provider is active. Paste a managed key to switch back to the built-in Developer API."
                  ) : info.hasKey ? (
                    <>
                      {info.fromEnv
                        ? "From environment (AGENT1337_API_KEY). Saving a key overrides it."
                        : "Stored " + (info.keyMask ?? "key")}
                    </>
                  ) : (
                    "Paste your key to activate the built-in Developer API."
                  )}
                </div>
              </div>
              <div className="settings-row-control">
                <input
                  className="input settings-input mono"
                  type={visible ? "text" : "password"}
                  disabled={activating}
                  autoComplete="off"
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

                <button className="btn btn--ghost" onClick={() => setVisible(!visible)}>
                  {visible ? "Hide key" : "Show key"}
                </button>
                <button
                  type="button"
                  className="btn btn--primary btn--sm"
                  onClick={() => void activateManagedFromForm()}
                  disabled={!canActivateManaged}
                >
                  {activating ? "…" : "Validate & activate"}
                </button>
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  onClick={test}
                  disabled={provider.busy || !!apiKey || testing || Boolean(info.custom) || !info.hasKey}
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

            <p className="settings-note">{storageCopy}</p>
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
            <div className="settings-row">
              <div className="settings-row-text">
                <div className="settings-row-title">Credits &amp; usage</div>
                <div className="settings-row-desc" role={balanceMsg ? "alert" : "status"}>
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
                  disabled={provider.busy || Boolean(info.custom) || !info.hasKey || balanceLoading}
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
        </>
      )}
    </>
  );
}
