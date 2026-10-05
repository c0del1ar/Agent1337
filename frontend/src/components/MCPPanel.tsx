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
  mcpPromptGet,
  mcpPrompts,
  mcpResourceRead,
  mcpResources,
  mcpServerTest,
  mcpSettings,
  mcpSettingsSave,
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

  useEffect(() => {
    let cancelled = false;
    mcpSettings().then((v) => {
      if (cancelled) return;
      if (v) {
        setView(v);
        setDraft(v.servers.map((s) => ({ ...s })));
      }
      setLoaded(true);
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
        subprocesses; <span className="mono">http</span> servers are remote
        streamable-HTTP endpoints. Env values can carry tokens — they are
        sent to the stdio server process only, never to the AI provider and
        never into the audit log.
        <strong> Test probes the saved config</strong> — save first if you
        just edited a server.
      </p>

      {draft.length === 0 && (
        <p className="text-muted settings-note">No MCP servers configured.</p>
      )}

      {draft.map((s, i) => {
        const st = statusFor(s.name);
        const isHTTP = s.transport === "http";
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
                  onChange={(e) =>
                    patch(i, {
                      transport: e.target.value === "http" ? "http" : "stdio",
                      // Bersihkan field transport lain supaya config yang
                      // disimpan tidak membawa sisa dari transport lama.
                      ...(e.target.value === "http"
                        ? { command: "", args: [] }
                        : { url: "" }),
                    })
                  }
                >
                  <option value="stdio">stdio (local subprocess)</option>
                  <option value="http">http (remote streamable)</option>
                </select>
              </label>
            </div>
            {isHTTP ? (
              <label className="field">
                <span>Endpoint URL (http/https, e.g. https://host/mcp)</span>
                <input
                  className="input mono"
                  value={s.url ?? ""}
                  onChange={(e) => patch(i, { url: e.target.value })}
                  placeholder="https://example.com/mcp"
                />
              </label>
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

      <div className="settings-actions">
        <button
          className="btn btn--ghost"
          onClick={() => setDraft((d) => [...d, emptyServer()])}
        >
          + Add server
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
