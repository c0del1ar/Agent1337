/**
 * MCPPanel — bagian Settings untuk server MCP (PLAN/12 slice 3 + 6).
 * Satu layar menampilkan config yang bisa diedit DAN status hasil probe
 * terakhir: user harus melihat "server ini gagal connect" di detik yang
 * sama saat dia melihat command-nya.
 *
 * Slice 6: per server, resources yang bisa dilampirkan ke chat lewat
 * pipeline attachment biasa, dan prompt templates yang bisa dirender
 * menjadi teks di composer. Daftar berasal dari cache sesi yang hidup —
 * server yang mati tidak di-spawn hanya untuk menampilkan daftar.
 *
 * Test selalu mem-probe config yang SUDAH TERSIMPAN (backend menyimpan
 * sesi tidak lebih lama dari handshake) — panel menegaskan itu di UI
 * supaya user tidak menekan Test mengira menguji draf yang belum disave.
 */

import { useEffect, useState } from "react";
import {
  mcpImportParse,
  mcpServerDiag,
  mcpServerRestart,
  mcpServerTools,
  mcpOAuthConnect,
  mcpOAuthDisconnect,
  mcpOAuthStatus,
  mcpPresets,
  mcpPromptGet,
  mcpPrompts,
  mcpResourceRead,
  mcpResources,
  mcpServerTest,
  mcpSettings,
  mcpSettingsSave,
  type MCPImportResult,
  type MCPOAuthStatusEvent,
  type MCPServerDiag,
  type MCPServerToolInfo,
  type MCPPreset,
  type MCPPrompt,
  type MCPServer,
  type MCPResource,
  type MCPSettingsView,
} from "../lib/wails";
import { useChatStore } from "../stores/chatStore";

interface Notice {
  kind: "ok" | "warn" | "error";
  msg: string;
}

/** envDraft mengubah Record env menjadi baris KEY=VALUE untuk textarea. */
function envDraft(env: Record<string, string> | undefined): string {
  return Object.entries(env ?? {})
    .map(([k, v]) => `${k}=${v}`)
    .join("\n");
}

/** parseEnv mengubah baris KEY=VALUE kembali menjadi Record. Baris tanpa '=' dibuang. */
function parseEnv(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const eq = trimmed.indexOf("=");
    if (eq <= 0) continue;
    out[trimmed.slice(0, eq).trim()] = trimmed.slice(eq + 1);
  }
  return out;
}

const emptyServer = (): MCPServer => ({
  name: "",
  transport: "stdio",
  command: "",
  args: [],
  enabled: true,
});

export function MCPPanel({ onDismiss }: { onDismiss?: () => void }) {
  const [view, setView] = useState<MCPSettingsView | null>(null);
  const [draft, setDraft] = useState<MCPServer[]>([]);
  const [presets, setPresets] = useState<MCPPreset[]>([]);
  const [oauthStatus, setOauthStatus] = useState<Record<string, MCPOAuthStatusEvent | undefined>>({});
  const [toolsOpen, setToolsOpen] = useState<Record<string, boolean>>({});
  const [toolInfos, setToolInfos] = useState<Record<string, MCPServerToolInfo[] | undefined>>({});
  const [diagOpen, setDiagOpen] = useState<Record<string, boolean>>({});
  const [diag, setDiag] = useState<Record<string, MCPServerDiag | undefined>>({});
  const [manageBusy, setManageBusy] = useState<string | null>(null);
  const [oauthBusy, setOauthBusy] = useState<string | null>(null);
  const [importOpen, setImportOpen] = useState(false);
  const [importText, setImportText] = useState("");
  const [importResult, setImportResult] = useState<MCPImportResult | null>(null);
  // Binding katalog tidak ada = binary app lebih tua dari UI-nya.
  // Harus terlihat: section preset yang hilang diam-diam terlihat
  // seperti "fitur tidak ada", bukan "app perlu di-restart".
  const [presetErr, setPresetErr] = useState(false);
  const [resources, setResources] = useState<MCPResource[]>([]);
  const [prompts, setPrompts] = useState<MCPPrompt[]>([]);
  const [notice, setNotice] = useState<Notice | null>(null);
  const [busy, setBusy] = useState(false);
  const [testing, setTesting] = useState<string | null>(null);
  const [testOut, setTestOut] = useState<Record<string, string>>({});
  const [loaded, setLoaded] = useState(false);
  /** Nilai argumen per prompt, kunci "<server>/<name>". */
  const [promptArgs, setPromptArgs] = useState<Record<string, Record<string, string>>>({});
  /** Prompt yang sedang dirender / resource yang sedang dibaca. */
  const [working, setWorking] = useState<string | null>(null);

  const addAttachment = useChatStore((s) => s.addAttachment);
  const setComposerText = useChatStore((s) => s.setComposerText);

  const loadExtras = () => {
    mcpResources().then(setResources);
    mcpPrompts().then(setPrompts);
  };

  const loadOauthStatuses = (servers: MCPServer[]) => {
    servers
      .filter((sv) => sv.transport === "http" || sv.transport === "sse")
      .forEach((sv) => {
        mcpOAuthStatus(sv.name).then((st) => {
          if (st) setOauthStatus((prev) => ({ ...prev, [sv.name]: st }));
        });
      });
  };

  useEffect(() => {
    let cancelled = false;
    mcpSettings()
      .then((v) => {
        if (cancelled) return;
        if (v) {
          setView(v);
          setDraft((v.servers ?? []).map((s) => ({ ...s })));
          loadOauthStatuses(v.servers);
        }
        setLoaded(true);
      })
      .catch(() => {
        // Binding gagal/reject: panel harus tetap mencapai loaded agar
        // menampilkan fallback, bukan macet render null selamanya
        // (Settings MCP tampak "tidak ada apa-apa").
        if (!cancelled) setLoaded(true);
      });
    mcpPresets()
      .then((p) => {
        if (!cancelled) setPresets(p);
      })
      .catch(() => {
        if (!cancelled) setPresetErr(true);
      });
    loadExtras();
    return () => {
      cancelled = true;
    };
  }, []);

  if (!loaded) return null;
  if (!view) {
    return (
      <p className="text-muted settings-note">
        MCP settings live in the desktop app (backend binding unavailable
        here).
      </p>
    );
  }

  const statusFor = (name: string) => view.status.find((s) => s.name === name);

  const patch = (i: number, p: Partial<MCPServer>) => {
    setDraft((d) => d.map((s, j) => (j === i ? { ...s, ...p } : s)));
  };

  const save = async () => {
    setBusy(true);
    setNotice(null);
    try {
      const next = await mcpSettingsSave(draft);
      if (next) {
        setView(next);
        setDraft(next.servers.map((s) => ({ ...s })));
        setTestOut({});
        loadExtras();
        const failed = next.status.filter((s) => s.enabled && s.error);
        setNotice({
          kind: failed.length ? "warn" : "ok",
          msg: failed.length
            ? `Saved. ${failed.length} server${failed.length > 1 ? "s" : ""} failed to connect: ${failed.map((s) => s.name).join(", ")}.`
            : `Saved — ${next.servers.length} server${next.servers.length === 1 ? "" : "s"}.`,
        });
      }
    } catch (err) {
      setNotice({
        kind: "error",
        msg: String(err).replace(/^Error:\s*/, ""),
      });
    } finally {
      setBusy(false);
    }
  };

  const test = async (name: string) => {
    setTesting(name);
    setTestOut((t) => ({ ...t, [name]: "" }));
    try {
      const res = await mcpServerTest(name);
      setTestOut((t) => ({
        ...t,
        [name]:
          res && !res.error
            ? `OK — ${res.tools.length} tool${res.tools.length === 1 ? "" : "s"}: ${res.tools.join(", ")}`
            : (res?.error ?? "unknown error"),
      }));
    } catch (err) {
      setTestOut((t) => ({ ...t, [name]: String(err).replace(/^Error:\s*/, "") }));
    } finally {
      setTesting(null);
    }
  };

  /**
   * Pasang preset: template disimpan disabled dulu (server aktif tapi
   * mati tetap menawarkan tool ke model — tool itu akan gagal di
   * tengah giliran), lalu diaktifkan hanya kalau probe pertama lolos.
   * Jalannya lewat mcpSettingsSave seperti edit manual supaya draf
   * yang belum disimpan tidak tertimpa dan audit mencatat lewat
   * jalur yang sama.
   */
  const installPreset = async (p: MCPPreset) => {
    setBusy(true);
    setNotice(null);
    try {
      const tmpl: MCPServer = {
        ...p.server,
        args: [...(p.server.args ?? [])],
        enabled: false,
        preset: p.id,
      };
      const saved = await mcpSettingsSave([...draft, tmpl]);
      if (!saved) return;
      setView(saved);
      setDraft(saved.servers.map((s) => ({ ...s })));
      setTestOut({});
      loadExtras();
      const st = saved.status.find((s) => s.name === tmpl.name);
      if (st?.error) {
        setNotice({
          kind: "warn",
          msg: `${p.title} installed but unreachable: ${st.error} Install the prerequisite, then press Test — the agent gets nothing from it until it connects.`,
        });
        return;
      }
      const enabled = await mcpSettingsSave(
        saved.servers.map((s) =>
          s.name === tmpl.name ? { ...s, enabled: true } : s,
        ),
      );
      if (enabled) {
        setView(enabled);
        setDraft(enabled.servers.map((s) => ({ ...s })));
      }
      setNotice({
        kind: "ok",
        msg: `${p.title} installed and enabled — its tools are offered to the agent as mcp_${tmpl.name}__<tool>.`,
      });
    } catch (err) {
      setNotice({
        kind: "error",
        msg: String(err).replace(/^Error:\s*/, ""),
      });
    } finally {
      setBusy(false);
    }
  };

  const oauthConnect = async (name: string) => {
    setOauthBusy(name);
    setNotice(null);
    try {
      await mcpOAuthConnect(name);
      const res = await mcpSettings();
      if (res) {
        setView(res);
        setDraft(res.servers.map((sv) => ({ ...sv })));
        loadOauthStatuses(res.servers);
      }
      setNotice({
        kind: "ok",
        msg: `${name}: OAuth connected — token stored and tools re-probed.`,
      });
    } catch (err) {
      setNotice({
        kind: "error",
        msg: `${name}: ${String(err).replace(/^Error:\s*/, "")}`,
      });
    } finally {
      setOauthBusy(null);
      const st = await mcpOAuthStatus(name);
      if (st) setOauthStatus((prev) => ({ ...prev, [name]: st }));
    }
  };

  const oauthDisconnect = async (name: string) => {
    setOauthBusy(name);
    setNotice(null);
    try {
      await mcpOAuthDisconnect(name);
      const st = await mcpOAuthStatus(name);
      if (st) setOauthStatus((prev) => ({ ...prev, [name]: st }));
      setNotice({ kind: "ok", msg: `${name}: OAuth token removed.` });
    } catch (err) {
      setNotice({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setOauthBusy(null);
    }
  };

  const toggleTools = async (name: string) => {
    const opening = !toolsOpen[name];
    setToolsOpen((prev) => ({ ...prev, [name]: opening }));
    if (opening && !toolInfos[name]) {
      const list = await mcpServerTools(name);
      if (list) setToolInfos((prev) => ({ ...prev, [name]: list }));
    }
  };

  /**
   * Edit risiko satu tool langsung ke draf: "auto" menghapus override
   * (kembali ke derivasi annotasi/heuristik), level lain menulis
   * override eksplisit. Simpan yang menerapkan.
   */
  const setToolRisk = (serverName: string, fullName: string, level: "auto" | "low" | "medium" | "high") => {
    setDraft((d) =>
      d.map((sv) => {
        if (sv.name !== serverName) return sv;
        const risk = { ...(sv.risk ?? {}) };
        if (level === "auto") delete risk[fullName];
        else risk[fullName] = level;
        return { ...sv, risk };
      }),
    );
    setToolInfos((prev) => ({
      ...prev,
      [serverName]: (prev[serverName] ?? []).map((ti) =>
        ti.fullName === fullName
          ? { ...ti, risk: level === "auto" && ti.origin !== "override" ? ti.risk : level === "auto" ? "medium" : level, origin: level === "auto" ? (ti.origin === "override" ? "" : ti.origin) : "override" }
          : ti,
      ),
    }));
  };

  const toggleAllowed = (serverName: string, toolName: string, allowed: boolean) => {
    setDraft((d) =>
      d.map((sv) => {
        if (sv.name !== serverName) return sv;
        // Allowlist kosong = semua boleh; mematikan satu tool membangun
        // allowlist dari daftar tool yang diketahui minus tool itu.
        let allowedTools = [...(sv.allowed_tools ?? [])];
        if (allowedTools.length === 0) {
          const known = (toolInfos[serverName] ?? []).map((ti) => ti.name);
          allowedTools = known.length > 0 ? known : [toolName];
        }
        if (allowed && !allowedTools.includes(toolName)) allowedTools.push(toolName);
        if (!allowed) allowedTools = allowedTools.filter((n) => n !== toolName);
        return { ...sv, allowed_tools: allowedTools };
      }),
    );
    setToolInfos((prev) => ({
      ...prev,
      [serverName]: (prev[serverName] ?? []).map((ti) =>
        ti.name === toolName ? { ...ti, allowed } : ti,
      ),
    }));
  };

  const toggleDiag = async (name: string) => {
    const opening = !diagOpen[name];
    setDiagOpen((prev) => ({ ...prev, [name]: opening }));
    if (opening) {
      const d = await mcpServerDiag(name);
      if (d) setDiag((prev) => ({ ...prev, [name]: d }));
    }
  };

  const restartServer = async (name: string) => {
    setManageBusy(name);
    setNotice(null);
    try {
      await mcpServerRestart(name);
      const d = await mcpServerDiag(name);
      if (d) setDiag((prev) => ({ ...prev, [name]: d }));
      setNotice({ kind: "ok", msg: `${name}: session restarted.` });
    } catch (err) {
      setNotice({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setManageBusy(null);
    }
  };

  const runImportParse = async () => {
    setBusy(true);
    setNotice(null);
    try {
      const res = await mcpImportParse(importText);
      if (res) {
        setImportResult(res);
        if (res.candidates.length === 0) {
          setNotice({
            kind: "warn",
            msg: res.skipped?.length
              ? `No importable servers — ${res.skipped.join("; ")}`
              : "No servers found in that JSON.",
          });
        }
      }
    } catch (err) {
      setNotice({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setBusy(false);
    }
  };

  const addImported = () => {
    if (!importResult) return;
    const existing = new Set(draft.map((d) => d.name));
    const fresh = importResult.candidates.filter((c) => !existing.has(c.name));
    const dupes = importResult.candidates.length - fresh.length;
    setDraft((d) => [...d, ...fresh.map((c) => ({ ...c }))]);
    setImportOpen(false);
    setImportText("");
    setImportResult(null);
    setNotice({
      kind: "ok",
      msg:
        `Added ${fresh.length} server${fresh.length === 1 ? "" : "s"} (disabled — test, then enable).` +
        (dupes ? ` ${dupes} duplicate name${dupes === 1 ? "" : "s"} skipped.` : ""),
    });
  };

  const attachResource = async (r: MCPResource) => {
    const key = r.server + r.uri;
    setWorking(key);
    setNotice(null);
    try {
      const info = await mcpResourceRead(r.server, r.uri);
      if (info) {
        addAttachment(info);
        setNotice({ kind: "ok", msg: `Attached "${info.filename}" — it will be sent with your next message.` });
      }
    } catch (err) {
      setNotice({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setWorking(null);
    }
  };

  const insertPrompt = async (p: MCPPrompt) => {
    const key = p.server + "/" + p.name;
    setWorking(key);
    setNotice(null);
    try {
      const args = promptArgs[key] ?? {};
      const text = await mcpPromptGet(p.server, p.name, args);
      setComposerText(text);
      setNotice({ kind: "ok", msg: `Prompt "${p.name}" inserted into the composer.` });
      onDismiss?.();
    } catch (err) {
      setNotice({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setWorking(null);
    }
  };

  const extrasFor = (serverName: string) => ({
    resources: resources.filter((r) => r.server === serverName),
    prompts: prompts.filter((p) => p.server === serverName),
  });

  return (
    <div>
      <p className="text-muted settings-note" style={{ marginTop: 4 }}>
        MCP servers expose extra tools to the agent as{" "}
        <span className="mono">mcp_&lt;server&gt;__&lt;tool&gt;</span>.
        <span className="mono"> stdio</span> servers run as local
        subprocesses; <span className="mono">http</span>/<span className="mono">sse</span>{" "}
        servers are remote endpoints (streamable-HTTP, or legacy SSE —
        e.g. Burp's official extension). Env values can carry tokens —
        they are sent to the stdio server process only, never to the AI
        provider and never into the audit log.
        <strong> Test probes the saved config</strong> — save first if you
        just edited a server.
      </p>

      {presetErr && presets.length === 0 && (
        <p className="text-warn settings-note">
          Preset catalog unavailable — the running app build predates it.
          Restart the app (wails dev / wails build) to load the bundled
          presets (Burp Suite, Semgrep, Playwright).
        </p>
      )}

      {presets.length > 0 && (
        <div style={{ display: "flex", flexDirection: "column", gap: 6, marginBottom: 12 }}>
          <span className="settings-sublabel">Presets</span>
          {presets.map((p) => {
            const installed = draft.some((s) => s.name === p.server.name);
            return (
              <div
                key={p.id}
                style={{
                  border: "1px solid var(--border-subtle)",
                  borderRadius: 6,
                  padding: "8px 10px",
                  display: "flex",
                  flexDirection: "column",
                  gap: 4,
                }}
              >
                <div className="settings-actions" style={{ alignItems: "center", gap: 8 }}>
                  <span className="mono" style={{ fontSize: "var(--text-xs)" }}>
                    {p.category}
                  </span>
                  <strong style={{ flex: 1 }}>{p.title}</strong>
                  {installed ? (
                    <span className="text-ok" style={{ fontSize: "var(--text-xs)" }}>
                      installed
                    </span>
                  ) : (
                    <button
                      className="btn btn--ghost"
                      onClick={() => installPreset(p)}
                      disabled={busy || testing !== null}
                    >
                      Install
                    </button>
                  )}
                </div>
                <span className="text-muted" style={{ fontSize: "var(--text-xs)" }}>
                  {p.description}
                </span>
                <span className="text-muted" style={{ fontSize: "var(--text-xs)" }}>
                  Requires: {p.requires}
                  {p.docs && (
                    <>
                      {" "}
                      — <a href={p.docs} target="_blank" rel="noreferrer">docs</a>
                    </>
                  )}
                </span>
              </div>
            );
          })}
        </div>
      )}

      {draft.length === 0 && (
        <p className="text-muted settings-note">No MCP servers configured.</p>
      )}

      {draft.map((s, i) => {
        const st = statusFor(s.name);
        // http dan sse sama-sama klien URL murni; stdio jalur subprocess.
        const isRemote = s.transport === "http" || s.transport === "sse";
        const extras = extrasFor(s.name);
        return (
          <div
            key={i}
            style={{
              border: "1px solid var(--border-subtle)",
              borderRadius: 6,
              padding: "8px 10px",
              marginBottom: 8,
              display: "flex",
              flexDirection: "column",
              gap: 6,
            }}
          >
            <div className="field-row">
              <label className="field">
                <span>Name</span>
                <input
                  className="input mono"
                  value={s.name}
                  onChange={(e) => patch(i, { name: e.target.value })}
                  placeholder="acme"
                />
              </label>
              <label className="field">
                <span>Transport</span>
                <select
                  className="input mono"
                  value={s.transport ?? "stdio"}
                  onChange={(e) => {
                    const t = e.target.value;
                    patch(i, {
                      transport: t === "http" || t === "sse" ? t : "stdio",
                      // Bersihkan field transport lain supaya config yang
                      // disimpan tidak membawa sisa dari transport lama —
                      // headers adalah kredensial khusus server remote.
                      ...(t === "stdio" ? { url: "", headers: undefined } : { command: "", args: [] }),
                    });
                  }}
                >
                  <option value="stdio">stdio (local subprocess)</option>
                  <option value="http">http (remote streamable)</option>
                  <option value="sse">sse (legacy, e.g. Burp)</option>
                </select>
              </label>
            </div>
            {isRemote ? (
              <>
                <label className="field">
                  <span>Endpoint URL (http/https, e.g. https://host/mcp)</span>
                  <input
                    className="input mono"
                    value={s.url ?? ""}
                    onChange={(e) => patch(i, { url: e.target.value })}
                    placeholder="https://example.com/mcp"
                  />
                </label>
                <label className="field">
                  <span>Auth headers (KEY=value per line, e.g. Authorization=Bearer …)</span>
                  <textarea
                    className="input mono"
                    rows={2}
                    value={envDraft(s.headers)}
                    onChange={(e) => patch(i, { headers: parseEnv(e.target.value) })}
                    spellCheck={false}
                  />
                  <span className="text-muted" style={{ fontSize: "var(--text-xs)" }}>
                    Sent on every request to this server only — credentials are
                    never sent to the AI provider and never into the audit log.
                  </span>
                </label>
                <div className="settings-actions" style={{ alignItems: "center", gap: 8 }}>
                  {oauthStatus[s.name]?.connected ? (
                    <>
                      <span className="text-ok" style={{ fontSize: "var(--text-xs)" }}>
                        OAuth connected
                        {oauthStatus[s.name]?.expiresAt
                          ? ` · expires ${new Date((oauthStatus[s.name]?.expiresAt ?? 0) * 1000).toLocaleTimeString()}`
                          : ""}
                      </span>
                      <button
                        className="btn btn--ghost"
                        onClick={() => oauthConnect(s.name)}
                        disabled={oauthBusy !== null}
                      >
                        {oauthBusy === s.name ? "Waiting for browser…" : "Reconnect"}
                      </button>
                      <button
                        className="btn btn--ghost"
                        onClick={() => oauthDisconnect(s.name)}
                        disabled={oauthBusy !== null}
                      >
                        Disconnect
                      </button>
                    </>
                  ) : (
                    <>
                      <button
                        className="btn btn--ghost"
                        onClick={() => oauthConnect(s.name)}
                        disabled={oauthBusy !== null}
                      >
                        {oauthBusy === s.name ? "Waiting for browser…" : "Connect (OAuth)"}
                      </button>
                      <span className="text-muted" style={{ fontSize: "var(--text-xs)" }}>
                        Opens your browser; token is stored locally and refreshed automatically.
                      </span>
                    </>
                  )}
                </div>
              </>
            ) : (
              <>
                <label className="field">
                  <span>Command</span>
                  <input
                    className="input mono"
                    value={s.command}
                    onChange={(e) => patch(i, { command: e.target.value })}
                    placeholder="npx -y @modelcontextprotocol/server-everything"
                  />
                </label>
                <div className="field-row">
                  <label className="field">
                    <span>Arguments (one per line)</span>
                    <textarea
                      className="input mono"
                      rows={2}
                      value={(s.args ?? []).join("\n")}
                      onChange={(e) =>
                        patch(i, {
                          args: e.target.value.split("\n").filter((x) => x.trim()),
                        })
                      }
                      spellCheck={false}
                    />
                  </label>
                  <label className="field">
                    <span>Env (KEY=value per line)</span>
                    <textarea
                      className="input mono"
                      rows={2}
                      value={envDraft(s.env)}
                      onChange={(e) => patch(i, { env: parseEnv(e.target.value) })}
                      spellCheck={false}
                    />
                  </label>
                </div>
              </>
            )}
            <div className="settings-actions" style={{ alignItems: "center" }}>
              <label style={{ display: "flex", alignItems: "center", gap: 6, fontSize: "var(--text-xs)" }}>
                <input
                  type="checkbox"
                  checked={s.enabled}
                  onChange={(e) => patch(i, { enabled: e.target.checked })}
                />
                Enabled
              </label>
              <button
                className="btn btn--ghost"
                onClick={() => test(s.name)}
                disabled={testing !== null || !s.name}
              >
                {testing === s.name ? "Testing…" : "Test"}
              </button>
              <button
                className="btn btn--ghost"
                onClick={() => setDraft((d) => d.filter((_, j) => j !== i))}
              >
                Remove
              </button>
              {st && (st.tool_count > 0 || st.error) && (
                <span className={st.error ? "text-error" : "text-ok"} style={{ fontSize: "var(--text-xs)" }}>
                  {st.error
                    ? `connect failed: ${st.error}`
                    : `${st.tool_count} tool${st.tool_count === 1 ? "" : "s"} available`}
                </span>
              )}
            </div>
            {testOut[s.name] && (
              <span className={testOut[s.name].startsWith("OK") ? "text-ok" : "text-error"} style={{ fontSize: "var(--text-xs)" }}>
                {testOut[s.name]}
              </span>
            )}

            <div className="settings-actions" style={{ alignItems: "center", gap: 8 }}>
              <button className="btn btn--ghost" onClick={() => toggleTools(s.name)}>
                {toolsOpen[s.name] ? "Hide tools" : "Tools"}
              </button>
              <button className="btn btn--ghost" onClick={() => toggleDiag(s.name)}>
                {diagOpen[s.name] ? "Hide diagnostics" : "Diagnostics"}
              </button>
              <button
                className="btn btn--ghost"
                onClick={() => restartServer(s.name)}
                disabled={manageBusy === s.name}
              >
                {manageBusy === s.name ? "Restarting…" : "Restart"}
              </button>
            </div>

            {toolsOpen[s.name] && (
              <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
                {toolInfos[s.name]?.length ? (
                  toolInfos[s.name]!.map((ti) => (
                    <div key={ti.fullName} className="settings-actions" style={{ alignItems: "center", gap: 8 }}>
                      <span
                        className={`tag tag--${ti.risk === "high" ? "error" : ti.risk === "low" ? "ok" : "info"}`}
                        style={{ fontSize: 10, minWidth: 52, textAlign: "center" }}
                      >
                        {ti.risk}
                      </span>
                      <span className="mono" style={{ fontSize: "var(--text-xs)", flex: 1 }}>
                        {ti.name}
                        {ti.origin && (
                          <span className="text-muted"> · {ti.origin}</span>
                        )}
                      </span>
                      <label style={{ display: "flex", alignItems: "center", gap: 4, fontSize: "var(--text-xs)" }}>
                        <input
                          type="checkbox"
                          checked={ti.allowed}
                          onChange={(e) => toggleAllowed(s.name, ti.name, e.target.checked)}
                        />
                        allowed
                      </label>
                      <select
                        className="input mono"
                        style={{ fontSize: "var(--text-xs)", width: 110 }}
                        value={ti.origin === "override" ? ti.risk : "auto"}
                        onChange={(e) =>
                          setToolRisk(
                            s.name,
                            ti.fullName,
                            e.target.value as "auto" | "low" | "medium" | "high",
                          )
                        }
                      >
                        <option value="auto">auto (derived)</option>
                        <option value="low">low</option>
                        <option value="medium">medium</option>
                        <option value="high">high</option>
                      </select>
                    </div>
                  ))
                ) : (
                  <span className="text-muted" style={{ fontSize: "var(--text-xs)" }}>
                    No tool list yet — press Test to connect first.
                  </span>
                )}
                <span className="text-muted" style={{ fontSize: "var(--text-xs)" }}>
                  Risk &amp; allowed changes apply on Save. "auto" defers to the
                  tool's annotations and name.
                </span>
              </div>
            )}

            {diagOpen[s.name] && (
              <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
                {(() => {
                  const d = diag[s.name];
                  if (!d) return <span className="text-muted" style={{ fontSize: "var(--text-xs)" }}>Loading…</span>;
                  return (
                    <>
                      <span className="mono" style={{ fontSize: "var(--text-xs)" }}>
                        {d.transport} · {d.target} · {d.connected ? "connected" : "offline"} · {d.toolCount} tool{d.toolCount === 1 ? "" : "s"}
                      </span>
                      {d.lastError && (
                        <span className="text-error" style={{ fontSize: "var(--text-xs)" }}>
                          last error: {d.lastError}
                        </span>
                      )}
                      {d.stderr && (
                        <pre className="mono" style={{ fontSize: 10, background: "var(--bg-inset)", padding: 6, borderRadius: 4, maxHeight: 120, overflowY: "auto", whiteSpace: "pre-wrap", wordBreak: "break-all", margin: 0 }}>
                          {d.stderr}
                        </pre>
                      )}
                    </>
                  );
                })()}
              </div>
            )}

            {extras.resources.length > 0 && (
              <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
                <span className="settings-sublabel">
                  Resources ({extras.resources.length})
                </span>
                {extras.resources.map((r) => (
                  <div key={r.uri} className="settings-actions" style={{ alignItems: "center", gap: 8 }}>
                    <span className="mono" style={{ fontSize: "var(--text-xs)", flex: 1 }} title={r.uri}>
                      {r.title || r.name} · {r.mime_type || "unknown"}
                    </span>
                    <button
                      className="btn btn--ghost"
                      style={{ fontSize: "var(--text-xs)" }}
                      onClick={() => attachResource(r)}
                      disabled={working !== null}
                    >
                      {working === r.server + r.uri ? "Reading…" : "Attach"}
                    </button>
                  </div>
                ))}
              </div>
            )}

            {extras.prompts.length > 0 && (
              <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
                <span className="settings-sublabel">
                  Prompts ({extras.prompts.length})
                </span>
                {extras.prompts.map((p) => {
                  const key = p.server + "/" + p.name;
                  return (
                    <div key={key} style={{ display: "flex", flexDirection: "column", gap: 4 }}>
                      <div className="settings-actions" style={{ alignItems: "center", gap: 8 }}>
                        <span className="mono" style={{ fontSize: "var(--text-xs)", flex: 1 }} title={p.description || ""}>
                          {p.title || p.name}
                          {p.description ? ` — ${p.description}` : ""}
                        </span>
                        <button
                          className="btn btn--ghost"
                          style={{ fontSize: "var(--text-xs)" }}
                          onClick={() => insertPrompt(p)}
                          disabled={working !== null}
                        >
                          {working === key ? "Rendering…" : "Insert"}
                        </button>
                      </div>
                      {(p.arguments ?? []).filter((a) => a.required).map((a) => (
                        <input
                          key={a.name}
                          className="input mono"
                          style={{ fontSize: "var(--text-xs)" }}
                          placeholder={`${a.name}${a.description ? " — " + a.description : ""}`}
                          value={promptArgs[key]?.[a.name] ?? ""}
                          onChange={(e) =>
                            setPromptArgs((prev) => ({
                              ...prev,
                              [key]: { ...(prev[key] ?? {}), [a.name]: e.target.value },
                            }))
                          }
                        />
                      ))}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        );
      })}

      {importOpen && (
        <div
          style={{
            border: "1px solid var(--border-subtle)",
            borderRadius: 6,
            padding: "8px 10px",
            marginBottom: 8,
            display: "flex",
            flexDirection: "column",
            gap: 6,
          }}
        >
          <span className="settings-sublabel">Import MCP config JSON</span>
          <textarea
            className="input mono"
            rows={6}
            value={importText}
            onChange={(e) => setImportText(e.target.value)}
            placeholder={'{"mcpServers": {"context7": {"command": "npx", "args": ["-y", "@context7/mcp"]}}}\n\nWorks with Claude Desktop config, project .mcp.json, or an Agent1337 export ({"servers": [...]})'}
            spellCheck={false}
          />
          {importResult && (
            <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
              {importResult.candidates.map((c) => (
                <span className="mono" key={c.name} style={{ fontSize: "var(--text-xs)" }}>
                  {c.name} · {c.transport ?? "stdio"} · {c.command || c.url || "?"}
                </span>
              ))}
              {(importResult.skipped ?? []).map((sk) => (
                <span className="text-warn" key={sk} style={{ fontSize: "var(--text-xs)" }}>
                  skipped: {sk}
                </span>
              ))}
              {importResult.candidates.length > 0 && (
                <button className="btn btn--primary" onClick={addImported} disabled={busy}>
                  Add {importResult.candidates.length} server
                  {importResult.candidates.length === 1 ? "" : "s"} to draft
                </button>
              )}
            </div>
          )}
          <div className="settings-actions">
            <button className="btn btn--primary" onClick={runImportParse} disabled={busy || !importText.trim()}>
              {busy ? "Parsing…" : "Parse"}
            </button>
            <button
              className="btn btn--ghost"
              onClick={() => {
                setImportOpen(false);
                setImportResult(null);
              }}
            >
              Cancel
            </button>
          </div>
        </div>
      )}

      <div className="settings-actions">
        <button
          className="btn btn--ghost"
          onClick={() => setDraft((d) => [...d, emptyServer()])}
        >
          + Add server
        </button>
        <button
          className="btn btn--ghost"
          onClick={() => {
            setImportOpen((v) => !v);
            setImportResult(null);
          }}
        >
          Import JSON
        </button>
        <button className="btn btn--primary" onClick={save} disabled={busy}>
          {busy ? "Saving…" : "Save servers"}
        </button>
      </div>
      {notice && (
        <p className={notice.kind === "ok" ? "text-ok" : notice.kind === "warn" ? "text-warn" : "text-error"}>
          {notice.msg}
        </p>
      )}
    </div>
  );
}
