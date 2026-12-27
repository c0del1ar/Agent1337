import { useCallback, useEffect, useMemo, useState } from "react";
import {
  mcpServerDiag,
  mcpServerRestart,
  mcpServerTest,
  mcpServerTools,
  mcpSettings,
  mcpSettingsSave,
  type MCPServerDiag,
  type MCPServerStatus,
  type MCPServerToolInfo,
  type MCPSettingsView,
  type ProviderActivationResult,
} from "../../lib/wails";
import { providerErrorText } from "../../lib/providerErrors";
import { useProviderStore } from "../../stores/providerStore";
import { errorText } from "../../stores/toastStore";
import {
  AlertTriangleIcon,
  BoxIcon,
  ChevronRightIcon,
  PlugIcon,
  RotateCcwIcon,
  SearchIcon,
} from "../icons";

export interface IntegrationsLibraryProps {
  onOpenSettingsTab?: (tab: "api" | "mcp") => void;
  onReferenceInConversation?: (text: string) => void;
}

interface Notice {
  kind: "ok" | "warn" | "error";
  msg: string;
}

interface MCPTestState {
  running?: boolean;
  tools?: string[];
  error?: string;
}

function isRemoteTransport(transport?: string): boolean {
  return transport === "http" || transport === "sse";
}

function mcpTarget(server: { transport?: string; url?: string; command?: string; args?: string[] }): string {
  if (isRemoteTransport(server.transport)) return server.url || "No endpoint URL";
  return [server.command || "No command", ...(server.args ?? [])].join(" ");
}

// Short, user-facing classification for the default Integrations row. The
// full sanitized backend error stays behind the Diagnostics disclosure so a
// stack/transport error cannot dominate the catalog.
function mcpErrorSummary(error: string): string {
  const text = error.toLowerCase();
  if (text.includes("unauthorized") || text.includes("forbidden") || text.includes("401") || text.includes("403")) {
    return "Server rejected authentication or authorization.";
  }
  if (text.includes("timeout") || text.includes("timed out") || text.includes("deadline")) {
    return "Server did not respond before the timeout.";
  }
  if (
    text.includes("executable file not found") ||
    text.includes("binary not found") ||
    text.includes("gagal menjalankan") ||
    text.includes("no such file") ||
    text.includes("enoent")
  ) {
    return "Configured command or prerequisite could not be started.";
  }
  if (
    text.includes("connection refused") ||
    text.includes("dial tcp") ||
    text.includes("connect gagal") ||
    text.includes("server_down") ||
    text.includes("connection closed")
  ) {
    return "Endpoint refused the connection or did not respond.";
  }
  return "Server failed its last connection probe.";
}

function MCPStatePill({
  enabled,
  status,
  busy,
}: {
  enabled: boolean;
  status?: MCPServerStatus;
  busy?: string | null;
}) {
  if (busy) {
    return (
      <span className="pill pill--info">
        <span className="pill-dot" />
        {busy}
      </span>
    );
  }
  if (!enabled) {
    return (
      <span className="pill pill--muted">
        <span className="pill-dot" />
        Disabled
      </span>
    );
  }
  if (status?.error) {
    return (
      <span className="pill pill--error" title={status.error}>
        <span className="pill-dot" />
        Error
      </span>
    );
  }
  if (status) {
    return (
      <span className="pill pill--ok">
        <span className="pill-dot" />
        Connected
      </span>
    );
  }
  return (
    <span className="pill pill--muted">
      <span className="pill-dot" />
      Not probed
    </span>
  );
}

export function IntegrationsLibrary({
  onOpenSettingsTab,
  onReferenceInConversation,
}: IntegrationsLibraryProps) {
  const [query, setQuery] = useState("");
  const provider = useProviderStore((s) => s.info);
  const customs = useProviderStore((s) => s.customs);
  const activeCustom = useProviderStore((s) => s.customActive);
  const providerIdentityLoading = useProviderStore((s) => s.identityLoading);
  const providerCatalogLoading = useProviderStore((s) => s.catalogLoading);
  const providerLoaded = useProviderStore((s) => s.identityLoaded);
  const providerError = useProviderStore(
    (s) => s.identityError || s.catalogError || "",
  );
  const storeMutating = useProviderStore((s) => s.mutating);
  const [providerBusy, setProviderBusy] = useState<"test" | "activate" | "deactivate" | null>(null);
  const [providerTestState, setProviderTestState] = useState<{
    ok: boolean;
    latencyMs?: number;
    error?: string;
    failureKind?: string;
  } | null>(null);
  const [pendingConfirm, setPendingConfirm] = useState<{
    id: string;
    name: string;
    model: string;
    token: string;
  } | null>(null);
  const providerLoading = providerIdentityLoading || providerCatalogLoading || !providerLoaded;

  const [mcpView, setMcpView] = useState<MCPSettingsView | null>(null);
  const [mcpLoading, setMcpLoading] = useState(true);
  const [mcpError, setMcpError] = useState("");
  const [mcpBusy, setMcpBusy] = useState<Record<string, "Updating…" | "Testing…" | "Restarting…" | undefined>>({});
  const [mcpTest, setMcpTest] = useState<Record<string, MCPTestState | undefined>>({});
  const [mcpTools, setMcpTools] = useState<Record<string, MCPServerToolInfo[] | undefined>>({});
  const [mcpToolsOpen, setMcpToolsOpen] = useState<Record<string, boolean>>({});
  const [mcpDiag, setMcpDiag] = useState<Record<string, MCPServerDiag | undefined>>({});
  const [mcpDiagOpen, setMcpDiagOpen] = useState<Record<string, boolean>>({});
  const [notice, setNotice] = useState<Notice | null>(null);

  const loadProviders = useCallback(async () => {
    const st = useProviderStore.getState();
    await Promise.all([st.loadIdentity(), st.loadCatalog()]);
  }, []);

  const loadMcp = useCallback(async () => {
    setMcpLoading(true);
    setMcpError("");
    try {
      const view = await mcpSettings();
      setMcpView(view);
    } catch (err) {
      setMcpView(null);
      setMcpError(errorText(err));
    } finally {
      setMcpLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadProviders();
    void loadMcp();
  }, [loadProviders, loadMcp]);

  const testProvider = async () => {
    setProviderBusy("test");
    setProviderTestState(null);
    setNotice(null);
    try {
      const res = await useProviderStore.getState().testProvider();
      if (!res) return;
      setProviderTestState({
        ok: res.ok,
        latencyMs: res.latencyMs,
        error: res.error,
        failureKind: res.failureKind,
      });
    } catch (err) {
      setProviderTestState({ ok: false, error: errorText(err) });
    } finally {
      setProviderBusy(null);
    }
  };

  const handleActivationResult = (res: ProviderActivationResult) => {
    if (res.outcome === "activated") {
      setPendingConfirm(null);
      setProviderTestState(null);
      setNotice({
        kind: "ok",
        msg: `Activated ${res.provider.name}${res.model ? ` (model: ${res.model})` : ""}.${
          res.verification === "active_unverified" ? " Endpoint not verified." : ""
        }`,
      });
      return;
    }
    if (res.outcome === "confirmation_required") {
      setPendingConfirm({
        id: res.provider.id,
        name: res.provider.name,
        model: res.model,
        token: res.confirmationToken ?? "",
      });
      setNotice({
        kind: "warn",
        msg: `${res.provider.name} requires manual confirmation: ${res.error || "/models discovery is unavailable"}`,
      });
      return;
    }
    setPendingConfirm(null);
    setNotice({
      kind: "error",
      msg: `Could not activate provider: ${providerErrorText(res.failureKind, res.error)}`,
    });
  };

  const activateProvider = async (id: string) => {
    setProviderBusy("activate");
    setNotice(null);
    try {
      const res = await useProviderStore.getState().activateCustom(id, {});
      handleActivationResult(res);
    } catch (err) {
      setPendingConfirm(null);
      setNotice({
        kind: "error",
        msg: `Could not activate provider: ${errorText(err)}`,
      });
    } finally {
      setProviderBusy(null);
    }
  };

  const confirmManualActivation = async () => {
    if (!pendingConfirm) return;
    setProviderBusy("activate");
    setNotice(null);
    try {
      const res = await useProviderStore
        .getState()
        .activateCustom(pendingConfirm.id, { confirmationToken: pendingConfirm.token });
      handleActivationResult(res);
    } catch (err) {
      setNotice({
        kind: "error",
        msg: `Could not activate provider: ${errorText(err)}`,
      });
    } finally {
      setProviderBusy(null);
    }
  };

  const deactivateProvider = async () => {
    setProviderBusy("deactivate");
    setNotice(null);
    try {
      await useProviderStore.getState().deactivateCustom();
      setProviderTestState(null);
      setPendingConfirm(null);
      setNotice({ kind: "ok", msg: "Returned to the built-in Agent1337 API." });
    } catch (err) {
      setNotice({ kind: "error", msg: `Could not deactivate provider: ${errorText(err)}` });
    } finally {
      setProviderBusy(null);
    }
  };

  const toggleMcpEnabled = async (name: string, enabled: boolean) => {
    setMcpBusy((m) => ({ ...m, [name]: "Updating…" }));
    setNotice(null);
    try {
      const fresh = await mcpSettings();
      if (!fresh) throw new Error("MCP settings unavailable");
      const next = await mcpSettingsSave(
        fresh.servers.map((s) => (s.name === name ? { ...s, enabled } : s)),
      );
      setMcpView(next);
      setMcpTest((m) => ({ ...m, [name]: undefined }));
      setNotice({
        kind: "ok",
        msg: enabled ? `${name} enabled.` : `${name} disabled — its tools are withdrawn from the agent.`,
      });
    } catch (err) {
      setNotice({ kind: "error", msg: `${name}: ${errorText(err)}` });
    } finally {
      setMcpBusy((m) => ({ ...m, [name]: undefined }));
    }
  };

  const testMcp = async (name: string) => {
    setMcpBusy((m) => ({ ...m, [name]: "Testing…" }));
    setNotice(null);
    setMcpTest((m) => ({ ...m, [name]: { running: true } }));
    try {
      const res = await mcpServerTest(name);
      setMcpTest((m) => ({
        ...m,
        [name]: res?.error ? { error: res.error } : { tools: res?.tools ?? [] },
      }));
      await loadMcp();
    } catch (err) {
      setMcpTest((m) => ({ ...m, [name]: { error: errorText(err) } }));
    } finally {
      setMcpBusy((m) => ({ ...m, [name]: undefined }));
    }
  };

  const loadMcpTools = async (name: string) => {
    const opening = !mcpToolsOpen[name];
    setMcpToolsOpen((m) => ({ ...m, [name]: opening }));
    if (!opening) return;
    try {
      const list = await mcpServerTools(name);
      setMcpTools((m) => ({ ...m, [name]: list ?? [] }));
    } catch (err) {
      setNotice({ kind: "error", msg: `${name} tools: ${errorText(err)}` });
      setMcpTools((m) => ({ ...m, [name]: [] }));
    }
  };

  const loadMcpDiag = async (name: string) => {
    const opening = !mcpDiagOpen[name];
    setMcpDiagOpen((m) => ({ ...m, [name]: opening }));
    if (!opening) return;
    try {
      const d = await mcpServerDiag(name);
      setMcpDiag((m) => ({ ...m, [name]: d ?? undefined }));
    } catch (err) {
      setNotice({ kind: "error", msg: `${name} diagnostics: ${errorText(err)}` });
    }
  };

  const restartMcp = async (name: string) => {
    setMcpBusy((m) => ({ ...m, [name]: "Restarting…" }));
    setNotice(null);
    try {
      await mcpServerRestart(name);
      await loadMcp();
      const d = await mcpServerDiag(name);
      setMcpDiag((m) => ({ ...m, [name]: d ?? undefined }));
      setNotice({ kind: "ok", msg: `${name}: session restarted.` });
    } catch (err) {
      setNotice({ kind: "error", msg: `${name}: ${errorText(err)}` });
    } finally {
      setMcpBusy((m) => ({ ...m, [name]: undefined }));
    }
  };

  const statusByName = useMemo(() => {
    const map = new Map<string, MCPServerStatus>();
    for (const st of mcpView?.status ?? []) map.set(st.name, st);
    return map;
  }, [mcpView]);

  const q = query.trim().toLowerCase();
  const showProviders = !q || "model providers llm provider api key endpoint".includes(q) ||
    (provider?.model ?? "").toLowerCase().includes(q) ||
    (provider?.baseUrl ?? "").toLowerCase().includes(q) ||
    customs.some((c) => c.name.toLowerCase().includes(q) || c.baseUrl.toLowerCase().includes(q));
  const serverList = (mcpView?.servers ?? []).filter((s) => {
    if (!q) return true;
    return s.name.toLowerCase().includes(q) ||
      (s.command ?? "").toLowerCase().includes(q) ||
      (s.url ?? "").toLowerCase().includes(q);
  });
  const showMcp = !q || "mcp servers tools external".includes(q) || serverList.length > 0 || (mcpView?.servers?.length ?? 0) === 0;

  const providerName = provider?.custom
    ? provider.customName || "Custom provider"
    : "Agent1337 Developer API";

  return (
    <div className="integrations-library pp-library-integrations">
      <div className="library-toolbar integrations-toolbar">
        <div className="runs-search library-search">
          <SearchIcon size={13} />
          <input
            className="input"
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search providers, endpoints, MCP servers…"
            aria-label="Search integrations"
          />
        </div>
        <button
          type="button"
          className="icon-btn"
          title="Refresh integration status"
          aria-label="Refresh integrations"
          onClick={() => {
            void loadProviders();
            void loadMcp();
          }}
        >
          <RotateCcwIcon size={13} />
        </button>
      </div>

      {notice && (
        <div
          className={`banner ${notice.kind === "ok" ? "banner--ok" : notice.kind === "warn" ? "banner--warn" : "banner--error"}`}
          role={notice.kind === "error" ? "alert" : "status"}
        >
          {notice.msg}
        </div>
      )}
      {pendingConfirm && (
        <div className="provider-confirm" role="alertdialog" aria-label="Confirm manual model activation">
          <div className="provider-confirm-title">Confirm activation without endpoint verification</div>
          <p className="provider-confirm-text">
            {pendingConfirm.name} does not support <span className="mono">/models</span> discovery.
            Activate with manual model <span className="mono">{pendingConfirm.model}</span>? The route
            will be marked <strong>Active · not verified</strong>.
          </p>
          <div className="provider-confirm-actions">
            <button
              type="button"
              className="btn btn--primary btn--sm"
              disabled={providerBusy !== null || storeMutating !== null}
              onClick={() => void confirmManualActivation()}
            >
              Activate without verification
            </button>
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              disabled={providerBusy !== null}
              onClick={() => {
                setPendingConfirm(null);
                setNotice({ kind: "warn", msg: "Manual activation cancelled — active provider unchanged." });
              }}
            >
              Cancel
            </button>
          </div>
        </div>
      )}

      <div className="integrations-scroll">
        {showProviders && (
          <section className="integrations-section" aria-label="Model providers">
            <div className="integrations-section-head">
              <div>
                <span className="ops-eyebrow mono">Model Providers</span>
                <h3 className="integrations-title">LLM endpoint configuration</h3>
                <p className="integrations-sub">
                  Provider configuration is separate from MCP. The active endpoint supplies model
                  responses; keys stay masked and are never shown in full here.
                </p>
              </div>
              {onOpenSettingsTab && (
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  onClick={() => onOpenSettingsTab("api")}
                >
                  Open AI Runtime <ChevronRightIcon size={12} />
                </button>
              )}
            </div>

            {providerLoading && !provider && (
              <p className="runs-muted" role="status">Loading model provider status…</p>
            )}
            {providerError && (
              <div className="project-inline-error project-inline-error--action" role="alert">
                <span className="project-inline-error-text">
                  <AlertTriangleIcon size={13} /> {providerError}
                </span>
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => void loadProviders()}>
                  Retry
                </button>
              </div>
            )}
            {provider && (
              <div className="integration-row integration-row--provider">
                <div className="integration-row-main">
                  <div className="integration-row-title-line">
                    <span className="integration-icon" aria-hidden="true"><PlugIcon size={15} /></span>
                    <strong>{providerName}</strong>
                    {provider.custom ? (
                      <span className="pill pill--info">custom active</span>
                    ) : (
                      <span className="pill pill--muted">built-in active</span>
                    )}
                    <span className={`pill ${provider.hasKey || provider.custom ? "pill--ok" : "pill--warn"}`}>
                      <span className="pill-dot" />
                      {provider.hasKey || provider.custom ? "Configured" : "Not configured"}
                    </span>
                    {providerTestState && (
                      <span className={`pill ${providerTestState.ok ? "pill--ok" : "pill--error"}`}>
                        <span className="pill-dot" />
                        {providerTestState.ok
                          ? `Reachable · ${providerTestState.latencyMs ?? 0} ms`
                          : "Connection error"}
                      </span>
                    )}
                  </div>
                  <dl className="integration-facts">
                    <div><dt>Endpoint</dt><dd className="mono">{provider.baseUrl || "—"}</dd></div>
                    <div><dt>Model</dt><dd className="mono">{provider.model || "—"}</dd></div>
                    <div>
                      <dt>Verification</dt>
                      <dd>
                        {provider.verification === "endpoint_verified"
                          ? "Endpoint verified"
                          : provider.verification === "active_unverified"
                            ? "Active · not verified"
                            : provider.verification === "not_checked"
                              ? "Active · not checked"
                              : providerErrorText(provider.verification, provider.verification)}
                      </dd>
                    </div>
                    <div>
                      <dt>Credential</dt>
                      <dd className="mono">
                        {provider.hasKey
                          ? provider.fromEnv
                            ? "Supplied from environment"
                            : `Stored · ${provider.keyMask ?? "masked"}`
                          : provider.custom
                            ? "No key (allowed for local endpoints)"
                            : "No key stored"}
                      </dd>
                    </div>
                    {provider.models && provider.models.length > 0 && (
                      <div>
                        <dt>Models</dt>
                        <dd className="mono">{provider.models.length} available</dd>
                      </div>
                    )}
                  </dl>
                  {providerTestState?.error && (
                    <p className="integration-error" role="alert">
                      Provider endpoint check failed: {providerErrorText(providerTestState.failureKind, providerTestState.error)}.
                    </p>
                  )}
                  {provider.models && provider.models.length > 0 && (
                    <details className="library-disclosure">
                      <summary>Configured model list</summary>
                      <div className="integration-model-list mono">
                        {provider.models.map((m) => (
                          <span key={m} className="pill pill--muted mono">{m}</span>
                        ))}
                      </div>
                    </details>
                  )}
                </div>
                <div className="integration-row-actions">
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => void testProvider()}
                    disabled={providerBusy !== null}
                    title="Tests GET /models discovery only — does not test chat inference or billing"
                  >
                    {providerBusy === "test" ? "Checking…" : "Test endpoint"}
                  </button>
                  {provider.custom && (
                    <button
                      type="button"
                      className="btn btn--ghost btn--sm"
                      onClick={() => void deactivateProvider()}
                      disabled={providerBusy !== null}
                    >
                      {providerBusy === "deactivate" ? "Switching…" : "Use built-in"}
                    </button>
                  )}
                </div>
              </div>
            )}

            {!providerLoading && customs.length > 0 && (
              <div className="integration-sublist" aria-label="Custom providers">
                <div className="integration-sublist-title">Configured custom endpoints ({customs.length})</div>
                {customs.map((c) => {
                  const active = c.id === activeCustom || (provider?.custom && provider.customName === c.name);
                  return (
                    <div key={c.id} className="integration-compact-row">
                      <div className="integration-compact-main">
                        <strong>{c.name}</strong>
                        <span className="mono text-muted">{c.baseUrl}</span>
                        <span className="mono text-muted">{c.model || "model not pinned"}</span>
                        <span className="pill pill--muted">
                          {c.apiKey ? "API key stored" : "No key"}
                        </span>
                      </div>
                      <div className="integration-row-actions">
                        {active ? (
                          <span className="pill pill--ok">Active</span>
                        ) : (
                          <button
                            type="button"
                            className="btn btn--ghost btn--sm"
                            onClick={() => void activateProvider(c.id)}
                            disabled={providerBusy !== null}
                          >
                            Activate
                          </button>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </section>
        )}

        {showMcp && (
          <section className="integrations-section" aria-label="MCP servers">
            <div className="integrations-section-head">
              <div>
                <span className="ops-eyebrow mono">MCP Servers</span>
                <h3 className="integrations-title">External tool servers</h3>
                <p className="integrations-sub">
                  MCP servers expose tools as <span className="mono">mcp_&lt;server&gt;__&lt;tool&gt;</span>.
                  Calls still pass through gateway validation, risk gates, allowlists, and audit.
                  Status is the backend's last probe result — no health is fabricated.
                </p>
              </div>
              {onOpenSettingsTab && (
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  onClick={() => onOpenSettingsTab("mcp")}
                >
                  Open Connections <ChevronRightIcon size={12} />
                </button>
              )}
            </div>

            {mcpLoading && !mcpView && (
              <p className="runs-muted" role="status">Loading MCP server status…</p>
            )}
            {mcpError && (
              <div className="project-inline-error project-inline-error--action" role="alert">
                <span className="project-inline-error-text">
                  <AlertTriangleIcon size={13} /> MCP unavailable: {mcpError}
                </span>
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => void loadMcp()}>
                  Retry
                </button>
              </div>
            )}
            {!mcpLoading && !mcpError && mcpView && mcpView.servers.length === 0 && (
              <div className="runs-empty integrations-empty">
                <span className="runs-empty-icon" aria-hidden="true"><BoxIcon size={18} /></span>
                <strong>No MCP servers configured</strong>
                <p>
                  Add supported MCP servers in Settings → Connections. Configured servers appear here with
                  live status, tools, diagnostics, and enable/disable controls.
                </p>
                {onOpenSettingsTab && (
                  <button
                    type="button"
                    className="btn btn--primary btn--sm"
                    onClick={() => onOpenSettingsTab("mcp")}
                  >
                    Add MCP server
                  </button>
                )}
              </div>
            )}

            {!mcpLoading && !mcpError && mcpView && serverList.length === 0 && mcpView.servers.length > 0 && (
              <div className="runs-empty integrations-empty">
                <strong>No MCP servers match</strong>
                <p>Adjust the search to inspect other configured servers.</p>
              </div>
            )}

            {serverList.length > 0 && (
              <ul className="integration-list">
                {serverList.map((s) => {
                  const st = statusByName.get(s.name);
                  const busy = mcpBusy[s.name];
                  const test = mcpTest[s.name];
                  const tools = mcpTools[s.name];
                  const diag = mcpDiag[s.name];
                  const envNames = Object.keys(s.env ?? {});
                  const headerNames = Object.keys(s.headers ?? {});
                  return (
                    <li key={s.name} className="integration-row">
                      <div className="integration-row-main">
                        <div className="integration-row-title-line">
                          <strong className="mono">{s.name}</strong>
                          <span className="pill pill--muted mono">{s.transport ?? "stdio"}</span>
                          <MCPStatePill enabled={s.enabled} status={st} busy={busy} />
                          {st && !st.error && (
                            <span className="pill pill--muted mono">
                              {st.tool_count} tool{st.tool_count === 1 ? "" : "s"}
                            </span>
                          )}
                        </div>
                        <div className="integration-target mono" title={mcpTarget(s)}>
                          {mcpTarget(s)}
                        </div>
                        <div className="integration-meta mono text-muted">
                          {s.preset && <span>preset {s.preset}</span>}
                          {envNames.length > 0 && <span>{envNames.length} env var{envNames.length === 1 ? "" : "s"}</span>}
                          {headerNames.length > 0 && <span>{headerNames.length} auth header{headerNames.length === 1 ? "" : "s"}</span>}
                          {s.allowed_tools && s.allowed_tools.length > 0 && (
                            <span>{s.allowed_tools.length} allowed tool{s.allowed_tools.length === 1 ? "" : "s"}</span>
                          )}
                        </div>
                        {st?.error && (
                          <p className="integration-error integration-error-summary" role="alert">
                            <span className="integration-error-title">Connection failed</span>
                            <span>{mcpErrorSummary(st.error)}</span>
                            <span className="integration-error-recovery">
                              Use Test or Restart to retry, or open Diagnostics for the full sanitized error.
                            </span>
                          </p>
                        )}
                        {test && !test.running && (
                          <p className={test.error ? "integration-error integration-error-summary" : "integration-ok"} role="status">
                            {test.error ? (
                              <>
                                <span className="integration-error-title">Test failed</span>
                                <span>{mcpErrorSummary(test.error)}</span>
                                <span className="integration-error-recovery">
                                  Use Restart to start a fresh session, or open Diagnostics for the full sanitized error.
                                </span>
                              </>
                            ) : (
                              `Test OK — ${(test.tools ?? []).length} tool${(test.tools ?? []).length === 1 ? "" : "s"} discovered${(test.tools ?? []).length ? `: ${(test.tools ?? []).join(", ")}` : ""}.`
                            )}
                          </p>
                        )}
                        {mcpToolsOpen[s.name] && (
                          <div className="mcp-tool-list" aria-label={`Tools exposed by ${s.name}`}>
                            {tools === undefined ? (
                              <span className="text-muted">Loading tools…</span>
                            ) : tools.length === 0 ? (
                              <span className="text-muted">No tools reported by this server.</span>
                            ) : (
                              tools.map((ti) => (
                                <div key={ti.fullName} className="mcp-tool-row">
                                  <span className={`pill ${ti.risk === "high" ? "pill--danger" : ti.risk === "low" ? "pill--ok" : "pill--info"} mono`}>
                                    {ti.risk}
                                  </span>
                                  <span className="mono">{ti.fullName}</span>
                                  {!ti.allowed && <span className="pill pill--warn">blocked by allowlist</span>}
                                  {onReferenceInConversation && ti.allowed && (
                                    <button
                                      type="button"
                                      className="btn btn--ghost btn--sm"
                                      onClick={() => onReferenceInConversation(`Use ${ti.fullName} to `)}
                                      title="Insert a reference in the chat composer; gateway approval still applies"
                                    >
                                      Reference in chat
                                    </button>
                                  )}
                                </div>
                              ))
                            )}
                            <p className="library-muted-note">
                              MCP tools run through the same gateway policy as registry tools; allowlist
                              and risk/approval rules still apply.
                            </p>
                          </div>
                        )}
                        {mcpDiagOpen[s.name] && (
                          <div
                            className="mcp-diag-box"
                            role="region"
                            aria-label={`Diagnostics for ${s.name}`}
                          >
                            {diag ? (
                              <>
                                <dl className="mcp-diag-facts">
                                  <div><dt>Transport</dt><dd className="mono">{diag.transport}</dd></div>
                                  <div><dt>Target</dt><dd className="mono">{diag.target}</dd></div>
                                  <div><dt>State</dt><dd>{diag.connected ? "Connected" : "Offline"}</dd></div>
                                  <div>
                                    <dt>Tools</dt>
                                    <dd className="mono">
                                      {diag.toolCount} tool{diag.toolCount === 1 ? "" : "s"}
                                    </dd>
                                  </div>
                                </dl>
                                {(diag.lastError || st?.error) && (
                                  <div className="mcp-diag-error">
                                    <span className="mcp-diag-label">Last sanitized error</span>
                                    <pre className="mono">{diag.lastError || st?.error}</pre>
                                  </div>
                                )}
                                {test?.error && test.error !== (diag.lastError || st?.error) && (
                                  <div className="mcp-diag-error">
                                    <span className="mcp-diag-label">Last test error</span>
                                    <pre className="mono">{test.error}</pre>
                                  </div>
                                )}
                                {diag.stderr && (
                                  <details className="library-disclosure">
                                    <summary>Server stderr tail</summary>
                                    <pre className="mono">{diag.stderr}</pre>
                                  </details>
                                )}
                                {!diag.lastError && !st?.error && !test?.error && !diag.stderr && (
                                  <span className="text-muted">
                                    No error or stderr reported by the backend.
                                  </span>
                                )}
                              </>
                            ) : (
                              <span className="text-muted">No diagnostics returned.</span>
                            )}
                          </div>
                        )}
                      </div>
                      <div className="integration-row-actions">
                        <label className="integration-toggle" title="Enable or disable this server via backend settings">
                          <span>{s.enabled ? "Enabled" : "Disabled"}</span>
                          <button
                            type="button"
                            role="switch"
                            className="settings-switch"
                            aria-checked={s.enabled}
                            aria-label={`Toggle MCP server ${s.name}`}
                            disabled={!!busy}
                            onClick={() => void toggleMcpEnabled(s.name, !s.enabled)}
                          >
                            <span className="settings-switch-track">
                              <span className="settings-switch-thumb" />
                            </span>
                          </button>
                        </label>
                        <button
                          type="button"
                          className="btn btn--ghost btn--sm"
                          title={`Test connection to ${s.name}`}
                          onClick={() => void testMcp(s.name)}
                          disabled={!!busy}
                        >
                          {busy === "Testing…" ? "Testing…" : "Test"}
                        </button>
                        <button
                          type="button"
                          className="btn btn--ghost btn--sm"
                          title={`${mcpToolsOpen[s.name] ? "Hide" : "Show"} tools for ${s.name}`}
                          onClick={() => void loadMcpTools(s.name)}
                        >
                          {mcpToolsOpen[s.name] ? "Hide tools" : "Tools"}
                        </button>
                        <button
                          type="button"
                          className="btn btn--ghost btn--sm"
                          title={`${mcpDiagOpen[s.name] ? "Hide" : "Show"} diagnostics for ${s.name}`}
                          onClick={() => void loadMcpDiag(s.name)}
                        >
                          {mcpDiagOpen[s.name] ? "Hide diagnostics" : "Diagnostics"}
                        </button>
                        <button
                          type="button"
                          className="btn btn--ghost btn--sm"
                          title={`Restart MCP server ${s.name}`}
                          onClick={() => void restartMcp(s.name)}
                          disabled={!!busy}
                        >
                          {busy === "Restarting…" ? "Restarting…" : "Restart"}
                        </button>
                      </div>
                    </li>
                  );
                })}
              </ul>
            )}
          </section>
        )}

        {!showProviders && !showMcp && (
          <div className="runs-empty">
            <strong>No integrations match</strong>
            <p>Only backend-supported model providers and MCP servers are shown here.</p>
          </div>
        )}

        <p className="library-action-note integrations-footnote">
          Credentials stay in backend storage/configuration and are returned only in masked form.
          Update or replace secrets in Settings; this catalog never pre-fills stored credentials.
        </p>
      </div>
    </div>
  );
}
