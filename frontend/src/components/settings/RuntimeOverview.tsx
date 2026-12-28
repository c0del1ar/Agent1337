import { ProviderState } from "../ProviderState";
import type { ProviderSettingsController, ProviderView } from "./hooks/useProviderSettings";
import { providerStatusView } from "../../lib/providerStatus";

type Props = { provider: ProviderSettingsController };
const managed = "Agent1337 Developer API";

export function ConnectionStatus({ provider: p, id }: Props & { id?: string }) {
  const { info, customActive } = p;
  const active = !info || (id ? id === customActive && !!info.custom : !info.custom);
  return <ProviderState info={info} active={active} />;
}

export function RuntimeOverview({ provider: p }: Props) {
  const { info, customActive, testResult } = p;
  if (!info) return null;
  const configured = info.custom || info.hasKey;
  const status = providerStatusView(null, configured, info.verification || "not_checked");
  const target: ProviderView = info.custom ? { kind: "custom", id: customActive } : { kind: "builtin" };
  const showModel = () => {
    p.requestViewChange(target);
    if (p.isDirty) return;
    requestAnimationFrame(() =>
      (
        document.getElementById("runtime-models") ??
        document.querySelector<HTMLElement>('[aria-label="Developer API key"]')
      )?.focus(),
    );
  };
  return (
    <section className="settings-section current-route" aria-label="Current route">
      <div>
        <h2>Current route</h2>
        <strong>{info.custom ? info.customName || "Custom provider" : managed}</strong>
        <span role="status">
          <ProviderState info={info} />
        </span>
        <p className="mono">
          {info.protocol === "anthropic" && "Anthropic Messages · "}
          {info.baseUrl} · {info.model || "No model selected"}
        </p>
        {status.tone !== "ok" && <p>{status.detail}</p>}
        <p>Checks GET /models for this session. No chat or billing request.</p>
        {testResult && <p role={testResult.startsWith("Endpoint") ? "status" : "alert"}>{testResult}</p>}
      </div>
      <div className="runtime-actions">
        <button
          className="btn btn--ghost"
          disabled={!configured || p.busy || !!p.identityError}
          title="Tests GET /models discovery only — does not test chat inference or billing. Balance is refreshed separately."
          onClick={p.test}
        >
          {p.testing ? "Testing…" : "Test current route"}
        </button>
        <button
          className="btn btn--ghost"
          disabled={p.busy || (!!info.custom && !customActive) || (p.editing && p.activeCustomSelected)}
          onClick={showModel}
        >
          {configured ? "Change model" : "Connect Developer API"}
        </button>
      </div>
    </section>
  );
}

export function ConnectionList({ provider: p }: Props) {
  const { customs, providerView, catalogLoading, catalogLoaded, catalogError } = p;
  function row(name: string, context: string, id?: string) {
    const selected = id
      ? providerView.kind === "custom" && providerView.id === id
      : providerView.kind === "builtin";
    const contextId = "context-" + (id || "managed");
    return (
      <div className="connection-row" key={id}>
        <button
          type="button"
          className="connection-entry"
          aria-describedby={contextId}
          aria-current={selected || undefined}
          disabled={p.busy}
          onClick={() => p.requestViewChange(id ? { kind: "custom", id } : { kind: "builtin" })}
        >
          <strong>{name}</strong>
        </button>
        <div className="connection-context" id={contextId}>
          {context}
          <ConnectionStatus provider={p} id={id} />
        </div>
      </div>
    );
  }
  return (
    <aside className="runtime-list" id="runtime-connections" aria-label="Provider connections" tabIndex={-1}>
      {row(managed, "Managed gateway")}
      <h3>Your endpoints {catalogLoaded && "(" + customs.length + ")"}</h3>
      {catalogLoading && <p role="status">Loading custom providers…</p>}
      {customs.map((c) =>
        row(
          c.name,
          [c.protocol === "anthropic" && "Anthropic Messages", c.baseUrl, c.model]
            .filter(Boolean)
            .join(" · "),
          c.id,
        ),
      )}
      {catalogLoaded && !catalogLoading && !catalogError && !customs.length && (
        <p>No custom providers yet — use Add provider.</p>
      )}
      <button
        className="btn btn--ghost"
        aria-label="Connect another endpoint"
        disabled={p.busy}
        onClick={p.startAddProvider}
      >
        Connect another endpoint
      </button>
    </aside>
  );
}
