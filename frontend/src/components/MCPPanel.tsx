import { mcpErrorSummary } from "../lib/mcpErrors";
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
import { DynamicKVField, DynamicListField } from "./DynamicFieldList";
import { useChatStore } from "../stores/chatStore";

interface Notice {
  kind: "ok" | "warn" | "error";
  msg: string;
}

const emptyServer = (): MCPServer => ({
  name: "",
  transport: "stdio",
  command: "",
  args: [],
  enabled: true,
});

export function MCPPanel({
  onDismiss,
  onDirty,
}: {
  onDismiss?: () => void;
  onDirty?: (dirty: boolean) => void;
}) {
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
  const [attempt, setAttempt] = useState(0);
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
    setLoaded(false);
    setPresetErr(false);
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
  }, [attempt]);

  const changed = !!view && JSON.stringify(view.servers) !== JSON.stringify(draft);
  useEffect(() => {
    onDirty?.(changed || !!importText);
  }, [onDirty, changed, importText]);

  if (!loaded) return <p role="status">Loading MCP servers…</p>;
  if (!view)
    return (
      <p role="alert">
        Could not load MCP servers. Check the desktop connection.{" "}
        <button className="btn btn--ghost" onClick={() => setAttempt((n) => n + 1)}>
          Retry
        </button>
      </p>
    );

  const statusFor = (name: string) => view.status.find((s) => s.name === name);

  const patch = (i: number, p: Partial<MCPServer>) => {
    setDraft((d) => d.map((s, j) => (j === i ? { ...s, ...p } : s)));
  };

  const applySaved = (next: MCPSettingsView) => {
    setView(next);
    setDraft(next.servers.map((s) => ({ ...s })));
    setTestOut({});
    setDiag({});
    setDiagOpen({});
    setToolInfos({});
    setToolsOpen({});
    loadOauthStatuses(next.servers);
    loadExtras();
  };

  const save = async () => {
    setBusy(true);
    setNotice(null);
    try {
      const next = await mcpSettingsSave(draft);
      if (!next) throw new Error();

      applySaved(next);
      const failed = next.status.filter((s) => s.enabled && s.error);
      setNotice({
        kind: failed.length ? "warn" : "ok",
        msg: failed.length
          ? `Saved. ${failed.length} server${failed.length > 1 ? "s" : ""} failed to connect: ${failed.map((s) => s.name).join(", ")}.`
          : `Saved — ${next.servers.length} server${next.servers.length === 1 ? "" : "s"}.`,
      });
    } catch {
      setNotice({ kind: "error", msg: "Could not save MCP servers. Check the configuration and retry." });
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
            ? `OK — ${(res.tools ?? []).length} tool${(res.tools ?? []).length === 1 ? "" : "s"}: ${(res.tools ?? []).join(", ")}`
            : mcpErrorSummary(res?.error),
      }));
    } catch (err) {
      setTestOut((t) => ({
        ...t,
        [name]: mcpErrorSummary(err, "Test failed. Check the saved configuration and retry."),
      }));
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
      if (!saved) throw new Error();
      applySaved(saved);
      const st = saved.status.find((s) => s.name === tmpl.name);
      // Refresh skips disabled servers. Only an explicit test of the saved
      // configuration can authorize the second save.
      const probe = st?.error ? st : await mcpServerTest(tmpl.name);
      if (!probe || probe.error) {
        setNotice({
          kind: "warn",
          msg: `${p.title} installed but unreachable: ${mcpErrorSummary(probe?.error)} Check prerequisites and test the server before enabling it.`,
        });
        return;
      }
      const enabled = await mcpSettingsSave(
        saved.servers.map((s) => (s.name === tmpl.name ? { ...s, enabled: true } : s)),
      );
      if (!enabled) throw new Error();
      applySaved(enabled);
      if (enabled.status.some((st) => st.name === tmpl.name && st.error)) {
        setNotice({ kind: "warn", msg: `${p.title} installed but unreachable. Check Diagnostics.` });
        return;
      }
      setNotice({
        kind: "ok",
        msg: `${p.title} installed and enabled. Review available tools and permissions under Tools.`,
      });
    } catch (err) {
      setNotice({
        kind: "error",
        msg: mcpErrorSummary(err, "Could not finish installing the preset. Review saved servers and retry."),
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
        if (!changed) setDraft(res.servers.map((sv) => ({ ...sv })));
        loadOauthStatuses(res.servers);
      }
      setNotice({
        kind: "ok",
        msg: `${name}: OAuth connected — token stored and tools re-probed.`,
      });
    } catch (err) {
      setNotice({
        kind: "error",
        msg: `${name}: ${mcpErrorSummary(err, "OAuth sign-in failed. Check your browser and retry.")}`,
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
      setNotice({
        kind: "error",
        msg: mcpErrorSummary(err, "Could not disconnect OAuth. Refresh and retry."),
      });
    } finally {
      setOauthBusy(null);
    }
  };

  const toggleTools = async (name: string) => {
    const opening = !toolsOpen[name];
    setToolsOpen((prev) => ({ ...prev, [name]: opening }));
    if (opening && !toolInfos[name]) {
      const list = await mcpServerTools(name).catch(() => null);
      if (!list) {
        setToolsOpen((prev) => ({ ...prev, [name]: false }));
        setNotice({ kind: "error", msg: "Tools unavailable. Check the saved server and retry." });
      }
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
          ? {
              ...ti,
              risk:
                level === "auto" && ti.origin !== "override" ? ti.risk : level === "auto" ? "medium" : level,
              origin: level === "auto" ? (ti.origin === "override" ? "" : ti.origin) : "override",
            }
          : ti,
      ),
    }));
  };

  const toggleAllowed = (serverName: string, toolName: string, allowed: boolean) => {
    if (!allowed && (toolInfos[serverName] ?? []).filter((tool) => tool.allowed).length <= 1) {
      setNotice({
        kind: "warn",
        msg: "An empty allowlist permits all tools. Disable this server to block every tool.",
      });
      return;
    }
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
      [serverName]: (prev[serverName] ?? []).map((ti) => (ti.name === toolName ? { ...ti, allowed } : ti)),
    }));
  };

  const toggleDiag = async (name: string) => {
    const opening = !diagOpen[name];
    setDiagOpen((prev) => ({ ...prev, [name]: opening }));
    if (opening) {
      const d = await mcpServerDiag(name).catch(() => null);
      if (!d) {
        setDiagOpen((prev) => ({ ...prev, [name]: false }));
        setNotice({ kind: "error", msg: "Diagnostics unavailable. Check the saved server and retry." });
      }
      if (d) setDiag((prev) => ({ ...prev, [name]: d }));
    }
  };

  const restartServer = async (name: string) => {
    setManageBusy(name);
    setNotice(null);
    try {
      await mcpServerRestart(name);
      // Restart can resolve even if its subsequent probe failed. Discard the old
      // session's facts and check diagnostics before reporting a connection.
      setTestOut((prev) => ({ ...prev, [name]: "" }));
      setToolsOpen((prev) => ({ ...prev, [name]: false }));
      setToolInfos((prev) => ({ ...prev, [name]: undefined }));
      loadExtras();
      const d = await mcpServerDiag(name);
      setDiag((prev) => ({ ...prev, [name]: d ?? undefined }));
      setView((prev) => {
        if (!prev) return prev;
        const status = prev.status.filter((item) => item.name !== name);
        const server = prev.servers.find((item) => item.name === name);
        if (d && server)
          status.push({ name, enabled: server.enabled, tool_count: d.toolCount, error: d.lastError });
        return { ...prev, status };
      });
      if (!d) {
        setDiagOpen((prev) => ({ ...prev, [name]: false }));
        setNotice({ kind: "warn", msg: "Restart requested. Check Diagnostics to confirm the session." });
        return;
      }
      if (!d.connected || d.lastError) {
        setNotice({
          kind: "error",
          msg: `${name} is offline after restart. ${mcpErrorSummary(d.lastError, "Check the saved configuration and retry.")}`,
        });
        return;
      }
      setNotice({ kind: "ok", msg: `${name}: session restarted.` });
    } catch (err) {
      setNotice({
        kind: "error",
        msg: mcpErrorSummary(err, "Restart failed. Review Diagnostics and retry."),
      });
    } finally {
      setManageBusy(null);
    }
  };

  const runImportParse = async () => {
    setBusy(true);
    setNotice(null);
    try {
      const res = await mcpImportParse(importText);
      if (!res) throw new Error();
      setImportResult(res);
      if (res.candidates.length === 0) {
        setNotice({
          kind: "warn",
          msg: res.skipped?.length
            ? `No importable servers — ${res.skipped.length} invalid entries. Check server names and transport settings.`
            : "No servers found in that JSON.",
        });
      }
    } catch (err) {
      setNotice({
        kind: "error",
        msg: mcpErrorSummary(err, "Could not import servers. Check the JSON format and retry."),
      });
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
        `Added ${fresh.length} server${fresh.length === 1 ? "" : "s"} (disabled — save, test, then enable).` +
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
        setNotice({
          kind: "ok",
          msg: `Attached "${info.filename}" — it will be sent with your next message.`,
        });
      }
    } catch (err) {
      setNotice({
        kind: "error",
        msg: mcpErrorSummary(err, "Could not attach the resource. Check server access and retry."),
      });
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
      setNotice({
        kind: "error",
        msg: mcpErrorSummary(err, "Could not insert the prompt. Check its arguments and retry."),
      });
    } finally {
      setWorking(null);
    }
  };

  const extrasFor = (serverName: string) => ({
    resources: resources.filter((r) => r.server === serverName),
    prompts: prompts.filter((p) => p.server === serverName),
  });

  return (
    <fieldset className="mcp-workspace" disabled={busy || !!oauthBusy || !!manageBusy || !!testing}>
      <h2>MCP servers</h2>
      <p className="settings-note">
        Local servers run as subprocesses. Remote servers use HTTP or SSE. Save edits before testing,
        connecting or inspecting a server.
      </p>
      {changed && (
        <p role="status" className="text-warn">
          Unsaved server changes
        </p>
      )}
      {draft.length === 0 && <p className="text-muted settings-note">No MCP servers configured.</p>}

      {draft.map((s, i) => {
        const saved = view.servers.find((server) => server.name === s.name);
        const canInspect = !!saved && JSON.stringify(saved) === JSON.stringify(s);
        const st = canInspect ? statusFor(s.name) : undefined;
        // http dan sse sama-sama klien URL murni; stdio jalur subprocess.
        const isRemote = s.transport === "http" || s.transport === "sse";
        const extras = extrasFor(s.name);
        return (
          <div key={i} className="mcp-server">
            <details className="mcp-editor" open={!view.servers[i]}>
              <summary>
                <strong>{s.name || "New server"}</strong> · {s.transport || "stdio"} ·{" "}
                {s.enabled ? "Enabled" : "Disabled"}
              </summary>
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
                    <span>Auth headers (replayed on every request to this server)</span>
                    <DynamicKVField
                      value={s.headers ?? {}}
                      onChange={(h) => patch(i, { headers: h })}
                      keyPlaceholder="Header (e.g. Authorization)"
                      valuePlaceholder="Bearer …"
                      secret
                      mono
                      addLabel="Add header"
                      ariaLabel="Auth headers"
                    />
                    <span className="text-muted">
                      Credentials are never sent to the AI provider and never into the audit log.
                    </span>
                  </label>
                  <div className="settings-actions">
                    {oauthStatus[s.name]?.connected ? (
                      <>
                        <span className="text-ok">
                          OAuth connected
                          {oauthStatus[s.name]?.expiresAt
                            ? ` · expires ${new Date((oauthStatus[s.name]?.expiresAt ?? 0) * 1000).toLocaleTimeString()}`
                            : ""}
                        </span>
                        <button
                          className="btn btn--ghost"
                          onClick={() => oauthConnect(s.name)}
                          disabled={!canInspect || oauthBusy !== null}
                        >
                          {oauthBusy === s.name ? "Waiting for browser…" : "Reconnect"}
                        </button>
                        <button
                          className="btn btn--ghost"
                          onClick={() => oauthDisconnect(s.name)}
                          disabled={!canInspect || oauthBusy !== null}
                        >
                          Disconnect
                        </button>
                      </>
                    ) : (
                      <>
                        <button
                          className="btn btn--ghost"
                          onClick={() => oauthConnect(s.name)}
                          disabled={!canInspect || oauthBusy !== null}
                        >
                          {oauthBusy === s.name ? "Waiting for browser…" : "Connect (OAuth)"}
                        </button>
                        <span className="text-muted">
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
                    <div className="field">
                      <span>Arguments (one per row)</span>
                      <DynamicListField
                        value={s.args ?? []}
                        onChange={(a) => patch(i, { args: a })}
                        placeholder="e.g. -y"
                        mono
                        addLabel="Add argument"
                        ariaLabel="Server arguments"
                      />
                    </div>
                    <div className="field">
                      <span>Environment variables</span>
                      <DynamicKVField
                        value={s.env ?? {}}
                        onChange={(env) => patch(i, { env })}
                        keyPlaceholder="KEY"
                        valuePlaceholder="value"
                        secret
                        mono
                        addLabel="Add variable"
                        ariaLabel="Environment variables"
                      />
                    </div>
                  </div>
                </>
              )}
            </details>
            <div className="settings-actions">
              <label className="mcp-check">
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
                disabled={testing !== null || !canInspect}
              >
                {testing === s.name ? "Testing…" : "Test"}
              </button>
              <button className="btn btn--ghost" onClick={() => setDraft((d) => d.filter((_, j) => j !== i))}>
                Remove
              </button>
              {st && (st.tool_count > 0 || st.error) && (
                <span className={st.error ? "text-error" : "text-ok"}>
                  {st.error
                    ? `${mcpErrorSummary(st.error)}`
                    : `${st.tool_count} tool${st.tool_count === 1 ? "" : "s"} available`}
                </span>
              )}
            </div>
            {canInspect && testOut[s.name] && (
              <span className={testOut[s.name].startsWith("OK") ? "text-ok" : "text-error"}>
                {testOut[s.name]}
              </span>
            )}

            <div className="settings-actions">
              <button
                className="btn btn--ghost"
                disabled={!canInspect && !toolInfos[s.name] && !toolsOpen[s.name]}
                aria-expanded={!!toolsOpen[s.name]}
                onClick={() => toggleTools(s.name)}
              >
                {toolsOpen[s.name] ? "Hide tools" : "Tools"}
              </button>
              <button
                className="btn btn--ghost"
                disabled={!canInspect}
                aria-expanded={canInspect && !!diagOpen[s.name]}
                onClick={() => toggleDiag(s.name)}
              >
                {canInspect && diagOpen[s.name] ? "Hide diagnostics" : "Diagnostics"}
              </button>
              <button
                className="btn btn--ghost"
                onClick={() => restartServer(s.name)}
                disabled={!canInspect || !s.enabled || manageBusy !== null}
              >
                {manageBusy === s.name ? "Restarting…" : "Restart"}
              </button>
            </div>

            {toolsOpen[s.name] && (
              <div className="mcp-stack">
                {toolInfos[s.name]?.length ? (
                  toolInfos[s.name]!.map((ti) => (
                    <div key={ti.fullName} className="settings-actions">
                      <span
                        className={`tag tag--${ti.risk === "high" ? "error" : ti.risk === "low" ? "ok" : "info"}`}
                        style={{ fontSize: "var(--text-meta)", minWidth: 52, textAlign: "center" }}
                      >
                        {ti.risk}
                      </span>
                      <span className="mono" style={{ fontSize: "var(--text-xs)", flex: 1 }}>
                        {ti.name}
                        {ti.origin && <span className="text-muted"> · {ti.origin}</span>}
                      </span>
                      <label className="mcp-check">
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
                  <span className="text-muted">No tool list yet — press Test to connect first.</span>
                )}
                <span className="text-muted">
                  Risk &amp; allowed changes apply on Save. "auto" defers to the tool's annotations and name.
                </span>
              </div>
            )}

            {canInspect && diagOpen[s.name] && (
              <div className="mcp-stack">
                {(() => {
                  const d = diag[s.name];
                  if (!d) return <span className="text-muted">Loading…</span>;
                  return (
                    <>
                      <span className="mono">
                        {d.transport} · {d.target} · {d.connected ? "connected" : "offline"} · {d.toolCount}{" "}
                        tool{d.toolCount === 1 ? "" : "s"}
                      </span>
                      {d.lastError && <span className="text-error">last error: {d.lastError}</span>}
                      {d.stderr && <pre className="mono mcp-stderr">{d.stderr}</pre>}
                    </>
                  );
                })()}
              </div>
            )}

            {extras.resources.length > 0 && (
              <div className="mcp-stack">
                <span className="settings-sublabel">Resources ({extras.resources.length})</span>
                {extras.resources.map((r) => (
                  <div key={r.uri} className="settings-actions">
                    <span className="mono" style={{ fontSize: "var(--text-xs)", flex: 1 }} title={r.uri}>
                      {r.title || r.name} · {r.mime_type || "unknown"}
                    </span>
                    <button
                      className="btn btn--ghost"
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
              <div className="mcp-stack">
                <span className="settings-sublabel">Prompts ({extras.prompts.length})</span>
                {extras.prompts.map((p) => {
                  const key = p.server + "/" + p.name;
                  return (
                    <div key={key} className="mcp-stack">
                      <div className="settings-actions">
                        <span
                          className="mono"
                          style={{ fontSize: "var(--text-xs)", flex: 1 }}
                          title={p.description || ""}
                        >
                          {p.title || p.name}
                          {p.description ? ` — ${p.description}` : ""}
                        </span>
                        <button
                          className="btn btn--ghost"
                          onClick={() => insertPrompt(p)}
                          disabled={working !== null}
                        >
                          {working === key ? "Rendering…" : "Insert"}
                        </button>
                      </div>
                      {(p.arguments ?? [])
                        .filter((a) => a.required)
                        .map((a) => (
                          <input
                            key={a.name}
                            className="input mono"
                            aria-label={a.name}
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
        <div className="settings-section mcp-import">
          <h2>Import MCP config JSON</h2>
          <textarea
            className="input mono"
            rows={6}
            aria-label="Import MCP config JSON"
            value={importText}
            onChange={(e) => {
              setImportText(e.target.value);
              setImportResult(null);
            }}
            placeholder={
              '{"mcpServers": {"context7": {"command": "npx", "args": ["-y", "@context7/mcp"]}}}\n\nWorks with Claude Desktop config, project .mcp.json, or an Agent1337 export ({"servers": [...]})'
            }
            spellCheck={false}
          />
          {importResult && (
            <div className="mcp-stack">
              {importResult.candidates.map((c) => (
                <span className="mono" key={c.name}>
                  {c.name} · {c.transport ?? "stdio"}
                </span>
              ))}
              {!!importResult.skipped?.length && importResult.candidates.length > 0 && (
                <span className="text-warn">
                  Skipped {importResult.skipped.length} invalid entries. Check server names and transport
                  settings.
                </span>
              )}
              {importResult.candidates.length > 0 && (
                <button className="btn btn--primary" onClick={addImported} disabled={busy}>
                  Add {importResult.candidates.length} server
                  {importResult.candidates.length === 1 ? "" : "s"} to draft
                </button>
              )}
            </div>
          )}
          <div className="settings-actions">
            <button
              className="btn btn--primary"
              onClick={runImportParse}
              disabled={busy || !importText.trim()}
            >
              {busy ? "Parsing…" : "Parse"}
            </button>
            <button
              className="btn btn--ghost"
              onClick={() => {
                setImportText("");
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
        <button className="btn btn--ghost" onClick={() => setDraft((d) => [...d, emptyServer()])}>
          + Add server
        </button>
        <button
          className="btn btn--ghost"
          onClick={() => {
            if (importOpen) setImportText("");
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
        <p
          role={notice.kind === "error" ? "alert" : "status"}
          className={notice.kind === "ok" ? "text-ok" : notice.kind === "warn" ? "text-warn" : "text-error"}
        >
          {notice.msg}
        </p>
      )}
      {presetErr && presets.length === 0 && (
        <p className="text-warn settings-note">
          Preset catalog unavailable. Restart the app to reload presets.
        </p>
      )}

      {presets.length > 0 && (
        <section className="settings-section mcp-presets">
          <h2>Presets</h2>
          <p className="settings-note">
            Install saves your current draft too. The server starts disabled until the initial check succeeds.
          </p>
          {presets.map((p) => {
            const installed = draft.some((s) => s.name === p.server.name);
            return (
              <div key={p.id} className="mcp-preset">
                <div className="settings-actions">
                  <span className="mono">{p.category}</span>
                  <strong style={{ flex: 1 }}>{p.title}</strong>
                  {installed ? (
                    <span className="text-ok">installed</span>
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
                <span className="text-muted">{p.description}</span>
                <span className="text-muted">
                  Requires: {p.requires}
                  {p.docs && (
                    <>
                      {" "}
                      —{" "}
                      <a href={p.docs} target="_blank" rel="noreferrer">
                        docs
                      </a>
                    </>
                  )}
                </span>
              </div>
            );
          })}
        </section>
      )}
    </fieldset>
  );
}
