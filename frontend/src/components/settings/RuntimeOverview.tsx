import type { ProviderSettingsController, ProviderView } from "./hooks/useProviderSettings";
import { providerStatusView } from "../../lib/providerStatus";

type Props = { provider: ProviderSettingsController };
const managed = "Agent1337 Developer API";

export function ConnectionStatus({ provider: p, id }: Props & { id?: string }) {
  const { info, customActive } = p;
  const active = id ? id === customActive && info?.custom : info && !info.custom;
  const status = providerStatusView(
    null,
    info && (info.custom || info.hasKey),
    info?.verification || "not_checked",
  );
  const label = !info
    ? "Status unknown"
    : !active
      ? "Inactive"
      : !info.custom && !info.hasKey
        ? "Not configured"
        : status.label.startsWith("Active")
          ? status.label
          : "Active · " + status.label.replace("Configured · ", "");
  return (
    <span className="route-state" data-tone={active ? status.tone : "idle"}>
      {label}
    </span>
  );
}

export function RuntimeOverview({ provider: p }: Props) {
  const { info, customActive, testResult } = p;
  if (!info) return null;
  const configured = info.custom || info.hasKey;
  const status = providerStatusView(null, configured, info.verification || "not_checked");
  const target: ProviderView = info.custom ? { kind: "custom", id: customActive } : { kind: "builtin" };
  const showModel = () => {
    p.requestViewChange(target);
    requestAnimationFrame(() => document.getElementById("runtime-models")?.focus());
  };
  return (
    <section className="settings-section current-route" aria-label="Current route">
      <div>
        <h2>Current route</h2>
        <strong>{info.custom ? info.customName || "Custom provider" : managed}</strong>
        <ConnectionStatus provider={p} id={info.custom ? customActive : undefined} />
        <p className="mono">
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
          disabled={p.busy || (!!info.custom && !customActive)}
          onClick={showModel}
        >
          {configured ? "Change model" : "Connect Developer API"}
        </button>
      </div>
    </section>
  );
}

export function ConnectionList({ provider: p }: Props) {
  const { customs, providerView, info, catalogLoading, catalogLoaded, catalogError } = p;
  function row(name: string, context: string, id?: string) {
    const selected = id
      ? providerView.kind === "custom" && providerView.id === id
      : providerView.kind === "builtin";
    return (
      <button
        key={id}
        className="connection-entry"
        aria-label={name}
        aria-describedby={"context-" + (id || "managed")}
        aria-current={selected || undefined}
        disabled={p.busy}
        onClick={() => p.requestViewChange(id ? { kind: "custom", id } : { kind: "builtin" })}
      >
        <strong>{name}</strong>
        <span id={"context-" + (id || "managed")}>
          {context}
          <ConnectionStatus provider={p} id={id} />
        </span>
      </button>
    );
  }
  return (
    <aside className="runtime-list" aria-label="Provider connections">
      {row(managed, "Managed gateway")}
      <h3>Your endpoints {catalogLoaded && "(" + customs.length + ")"}</h3>
      {catalogLoading && <p role="status">Loading custom providers…</p>}
      {customs.map((c) => row(c.name, [c.baseUrl, c.model].filter(Boolean).join(" · "), c.id))}
      {catalogLoaded && !catalogLoading && !catalogError && !customs.length && (
        <p>No custom providers yet — use Add provider.</p>
      )}
      <button
        className="btn btn--ghost"
        aria-label="Connect another endpoint"
        disabled={p.busy}
        onClick={p.startAddProvider}
      >
        + Add provider
      </button>
    </aside>
  );
}
