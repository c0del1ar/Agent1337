import { ProviderState } from "../ProviderState";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  mcpServerDiag,
  mcpServerTools,
  mcpSettings,
  type MCPServerDiag,
  type MCPServerStatus,
  type MCPServerToolInfo,
  type MCPSettingsView,
} from "../../lib/wails";

import { useProviderStore } from "../../stores/providerStore";

import { AlertTriangleIcon, BoxIcon, ChevronRightIcon, RotateCcwIcon, SearchIcon } from "../icons";

export interface IntegrationsLibraryProps {
  onOpenSettingsTab?: (tab: "runtime" | "connections") => void;
  onReferenceInConversation?: (text: string) => void;
}

function isRemoteTransport(transport?: string): boolean {
  return transport === "http" || transport === "sse";
}

function mcpTarget(server: { transport?: string; url?: string; command?: string; args?: string[] }): string {
  if (!isRemoteTransport(server.transport)) return server.command || "No command";
  try {
    return new URL(server.url || "").origin;
  } catch {
    return "No valid endpoint URL";
  }
}

// Short, user-facing classification for the default Integrations row. The
// full sanitized backend error stays behind the Diagnostics disclosure so a
// stack/transport error cannot dominate the catalog.
function mcpErrorSummary(error: string): string {
  const text = error.toLowerCase();
  if (
    text.includes("unauthorized") ||
    text.includes("forbidden") ||
    text.includes("401") ||
    text.includes("403")
  ) {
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
  const providerError = useProviderStore((s) => s.identityError || s.catalogError || "");
  const providerLoading = providerIdentityLoading || providerCatalogLoading || !providerLoaded;

  const [mcpView, setMcpView] = useState<MCPSettingsView | null>(null);
  const [mcpLoading, setMcpLoading] = useState(true);
  const [mcpError, setMcpError] = useState("");
  const [mcpTools, setMcpTools] = useState<Record<string, MCPServerToolInfo[] | undefined>>({});
  const [mcpToolsOpen, setMcpToolsOpen] = useState<Record<string, boolean>>({});
  const [mcpDiag, setMcpDiag] = useState<Record<string, MCPServerDiag | undefined>>({});
  const [mcpDiagOpen, setMcpDiagOpen] = useState<Record<string, boolean>>({});
  const [notice, setNotice] = useState("");
  const revision = useRef(0);

  const loadProviders = useCallback(async () => {
    const st = useProviderStore.getState();
    await Promise.all([st.loadIdentity(), st.loadCatalog()]);
  }, []);

  const loadMcp = useCallback(async () => {
    const current = ++revision.current;
    setMcpLoading(true);
    setNotice("");
    setMcpView(null);
    setMcpToolsOpen({});
    setMcpDiagOpen({});
    setMcpTools({});
    setMcpDiag({});
    setMcpError("");
    try {
      const view = await mcpSettings();
      if (!view) throw new Error();
      if (current === revision.current) setMcpView(view);
    } catch {
      if (current === revision.current) setMcpError("Could not load server status.");
    } finally {
      if (current === revision.current) setMcpLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadProviders();
    void loadMcp();
  }, [loadProviders, loadMcp]);

  const loadMcpTools = async (name: string) => {
    const current = revision.current;
    const opening = !mcpToolsOpen[name];
    setMcpToolsOpen((m) => ({ ...m, [name]: opening }));
    if (!opening || mcpTools[name]) return;
    setNotice("");
    try {
      const result = await mcpServerTools(name);
      if (!result) throw new Error();
      if (current === revision.current) setMcpTools((m) => ({ ...m, [name]: result }));
    } catch {
      if (current !== revision.current) return;
      setMcpToolsOpen((m) => ({ ...m, [name]: false }));
      setNotice("Could not load tools for " + name + ". Try again or open Connections.");
    }
  };

  const loadMcpDiag = async (name: string) => {
    const current = revision.current;
    const opening = !mcpDiagOpen[name];
    setMcpDiagOpen((m) => ({ ...m, [name]: opening }));
    if (!opening || mcpDiag[name]) return;
    setNotice("");
    try {
      const result = await mcpServerDiag(name);
      if (!result) throw new Error();
      if (current === revision.current) setMcpDiag((m) => ({ ...m, [name]: result }));
    } catch {
      if (current !== revision.current) return;
      setMcpDiagOpen((m) => ({ ...m, [name]: false }));
      setNotice("Could not load diagnostics for " + name + ". Try again or open Connections.");
    }
  };

  const statusByName = useMemo(() => {
    const map = new Map<string, MCPServerStatus>();
    for (const st of mcpView?.status ?? []) map.set(st.name, st);
    return map;
  }, [mcpView]);

  const q = query.trim().toLowerCase();
  const showProviders =
    !q ||
    "model providers llm provider api key endpoint".includes(q) ||
    (provider?.customName || "Agent1337 Developer API").toLowerCase().includes(q) ||
    (provider?.model ?? "").toLowerCase().includes(q) ||
    (provider?.baseUrl ?? "").toLowerCase().includes(q) ||
    customs.some((c) => c.name.toLowerCase().includes(q) || c.baseUrl.toLowerCase().includes(q));
  const serverList = (mcpView?.servers ?? []).filter((s) => {
    if (!q) return true;
    return (
      s.name.toLowerCase().includes(q) ||
      (s.command ?? "").toLowerCase().includes(q) ||
      (s.url ?? "").toLowerCase().includes(q)
    );
  });
  const showMcp =
    !q ||
    "mcp servers tools external".includes(q) ||
    serverList.length > 0 ||
    (mcpView?.servers?.length ?? 0) === 0;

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
        <p role="alert" className="integration-error">
          {notice}
        </p>
      )}
      <div className="integrations-scroll">
        {showProviders && (
          <section className="integrations-section" aria-label="Model providers">
            <div className="integrations-section-head">
              <div>
                <h3 className="integrations-title">Model providers</h3>
                <p className="integrations-sub">
                  The current route applies to new turns across conversations.
                </p>
              </div>
              {onOpenSettingsTab && (
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  onClick={() => onOpenSettingsTab("runtime")}
                >
                  Open AI Runtime <ChevronRightIcon size={12} />
                </button>
              )}
            </div>

            {providerLoading && !provider && !providerError && (
              <p className="runs-muted" role="status">
                Loading model provider status…
              </p>
            )}
            {providerError && (
              <div className="project-inline-error project-inline-error--action" role="alert">
                <span className="project-inline-error-text">
                  <AlertTriangleIcon size={13} /> Could not refresh provider status. Review AI Runtime.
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
                    <strong>{providerName}</strong>
                    <ProviderState info={provider} />
                  </div>
                  <dl className="integration-facts">
                    <div>
                      <dt>Endpoint</dt>
                      <dd className="mono">{provider.baseUrl || "—"}</dd>
                    </div>
                    <div>
                      <dt>Model</dt>
                      <dd className="mono">{provider.model || "—"}</dd>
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
                  {provider.models && provider.models.length > 0 && (
                    <details className="library-disclosure">
                      <summary>Available models</summary>
                      <div className="integration-model-list mono">
                        {provider.models.map((m) => (
                          <span key={m} className="pill pill--muted mono">
                            {m}
                          </span>
                        ))}
                      </div>
                    </details>
                  )}
                </div>
              </div>
            )}

            {!providerLoading && customs.length > 0 && (
              <div className="integration-sublist" aria-label="Custom providers">
                <div className="integration-sublist-title">
                  Configured custom endpoints ({customs.length})
                </div>
                {customs.map((c) => {
                  const active = c.id === activeCustom;
                  return (
                    <div key={c.id} className="integration-compact-row">
                      <div className="integration-compact-main">
                        <strong>{c.name}</strong>
                        <span className="mono text-muted">{c.baseUrl}</span>
                        <span className="mono text-muted">{c.model || "No model selected"}</span>
                        <span className="pill pill--muted">{c.apiKey ? "API key stored" : "No key"}</span>
                      </div>
                      <div className="integration-row-actions">
                        <ProviderState info={provider} active={active && !!provider?.custom} />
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
                <h3 className="integrations-title">MCP servers</h3>
                <p className="integrations-sub">
                  Last reported status and available tools. Manage servers in Connections.
                </p>
              </div>
              {onOpenSettingsTab && (
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  onClick={() => onOpenSettingsTab("connections")}
                >
                  Open Connections <ChevronRightIcon size={12} />
                </button>
              )}
            </div>

            {mcpLoading && !mcpView && (
              <p className="runs-muted" role="status">
                Loading MCP server status…
              </p>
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
                <span className="runs-empty-icon" aria-hidden="true">
                  <BoxIcon size={18} />
                </span>
                <strong>No MCP servers configured</strong>
                <p>Add an MCP server in Settings → Connections to discover its tools here.</p>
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
                          <span>
                            {!s.enabled
                              ? "Disabled"
                              : st?.error
                                ? "Error"
                                : st?.enabled
                                  ? "Connected"
                                  : "Not checked"}
                          </span>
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
                          {envNames.length > 0 && (
                            <span>
                              {envNames.length} env var{envNames.length === 1 ? "" : "s"}
                            </span>
                          )}
                          {headerNames.length > 0 && (
                            <span>
                              {headerNames.length} auth header{headerNames.length === 1 ? "" : "s"}
                            </span>
                          )}
                          {s.allowed_tools && s.allowed_tools.length > 0 && (
                            <span>
                              {s.allowed_tools.length} allowed tool{s.allowed_tools.length === 1 ? "" : "s"}
                            </span>
                          )}
                        </div>
                        {st?.error && (
                          <p className="integration-error integration-error-summary" role="alert">
                            <span className="integration-error-title">Connection failed</span>
                            <span>{mcpErrorSummary(st.error)}</span>
                            <span className="integration-error-recovery">
                              Open Connections to retry or inspect Diagnostics here.
                            </span>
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
                                  <span
                                    className={`pill ${ti.risk === "high" ? "pill--danger" : ti.risk === "low" ? "pill--ok" : "pill--info"} mono`}
                                  >
                                    {ti.risk}
                                  </span>
                                  <span className="mono">{ti.fullName}</span>
                                  {!ti.allowed && (
                                    <span className="pill pill--warn">blocked by allowlist</span>
                                  )}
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
                              MCP tools run through the same gateway policy as registry tools; allowlist and
                              risk/approval rules still apply.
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
                                  <div>
                                    <dt>Transport</dt>
                                    <dd className="mono">{diag.transport}</dd>
                                  </div>
                                  <div>
                                    <dt>Target</dt>
                                    <dd className="mono">{diag.target}</dd>
                                  </div>
                                  <div>
                                    <dt>State</dt>
                                    <dd>{diag.connected ? "Connected" : "Offline"}</dd>
                                  </div>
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
                                {diag.stderr && (
                                  <details className="library-disclosure">
                                    <summary>Server stderr tail</summary>
                                    <pre className="mono">{diag.stderr}</pre>
                                  </details>
                                )}
                                {!diag.lastError && !st?.error && !diag.stderr && (
                                  <span className="text-muted">
                                    No error or stderr reported by the backend.
                                  </span>
                                )}
                              </>
                            ) : (
                              <span className="text-muted">Loading diagnostics…</span>
                            )}
                          </div>
                        )}
                      </div>
                      <div className="integration-row-actions">
                        <button
                          type="button"
                          className="btn btn--ghost btn--sm"
                          aria-expanded={!!mcpToolsOpen[s.name]}
                          title={`${mcpToolsOpen[s.name] ? "Hide" : "Show"} tools for ${s.name}`}
                          onClick={() => void loadMcpTools(s.name)}
                        >
                          {mcpToolsOpen[s.name] ? "Hide tools" : "Tools"}
                        </button>
                        <button
                          type="button"
                          className="btn btn--ghost btn--sm"
                          aria-expanded={!!mcpDiagOpen[s.name]}
                          title={`${mcpDiagOpen[s.name] ? "Hide" : "Show"} diagnostics for ${s.name}`}
                          onClick={() => void loadMcpDiag(s.name)}
                        >
                          {mcpDiagOpen[s.name] ? "Hide diagnostics" : "Diagnostics"}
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
          Provider keys are masked here. Manage credentials in AI Runtime and MCP authentication in
          Connections.
        </p>
      </div>
    </div>
  );
}
