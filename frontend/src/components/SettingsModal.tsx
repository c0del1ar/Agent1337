import { useEffect, useState } from "react";
import { auditExport, providerGet, providerSave, providerTest, type ProviderInfo } from "../lib/wails";
import type { Theme } from "../lib/wails";

export interface SettingsModalProps {
  open: boolean;
  theme: Theme;
  onClose: () => void;
  onToggleTheme: () => void;
}

export function SettingsModal({ open, theme, onClose, onToggleTheme }: SettingsModalProps) {
  const [info, setInfo] = useState<ProviderInfo | null>(null);
  const [baseUrl, setBaseUrl] = useState("");
  const [model, setModel] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState<{ kind: "ok" | "warn" | "error"; msg: string } | null>(null);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<string | null>(null);
  const [exportMsg, setExportMsg] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    providerGet().then((p) => {
      if (!p) return;
      setInfo(p);
      setBaseUrl(p.baseUrl);
      setModel(p.model);
    });
  }, [open]);

  if (!open) return null;

  const save = async () => {
    setSaving(true);
    setSaved(null);
    try {
      const next = await providerSave(baseUrl.trim(), model.trim(), apiKey.trim());
      setInfo(next);
      setApiKey("");
      if (next.keySessionOnly) {
        setSaved({
          kind: "warn",
          msg:
            "Keychain OS tidak berfungsi — key dipakai untuk sesi ini saja " +
            "(di memori, tidak tersimpan; hilang saat aplikasi ditutup).",
        });
      } else {
        setSaved({ kind: "ok", msg: "Saved." });
      }
    } catch (err) {
      setSaved({ kind: "error", msg: String(err) });
    } finally {
      setSaving(false);
    }
  };

  const test = async () => {
    setTesting(true);
    setTestResult(null);
    try {
      const res = await providerTest();
      setTestResult(
        res.ok
          ? `OK — ${res.latencyMs} ms`
          : `Failed: ${res.error ?? "unknown"}`,
      );
    } finally {
      setTesting(false);
    }
  };

  return (
    <div className="drawer-overlay" onClick={onClose}>
      <div className="settings-modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="Settings">
        <div className="drawer-head">
          <span className="drawer-name">Settings</span>
          <button className="icon-btn" onClick={onClose} aria-label="Close settings">×</button>
        </div>
        <div className="drawer-body">
          <div className="drawer-section">
            <div className="section-label">Provider (OpenAI-compatible)</div>
            <label className="field">
              <span>Base URL</span>
              <input
                className="input mono"
                placeholder="https://api.openai.com/v1"
                value={baseUrl}
                onChange={(e) => setBaseUrl(e.target.value)}
              />
            </label>
            <div className="field-row">
              <label className="field">
                <span>Model</span>
                <input
                  className="input mono"
                  placeholder="gpt-4o-mini / llama3 …"
                  value={model}
                  onChange={(e) => setModel(e.target.value)}
                />
              </label>
              <label className="field">
                <span>
                  API Key{" "}
                  {info?.hasKey && (
                    <span className="text-muted mono">
                      ({info.keyMask}
                      {info.keySessionOnly ? " · sesi ini" : ""})
                    </span>
                  )}
                </span>
                <input
                  className="input mono"
                  type="password"
                  placeholder={info?.hasKey ? "unchanged" : "sk-…"}
                  value={apiKey}
                  onChange={(e) => setApiKey(e.target.value)}
                />
              </label>
            </div>
            <div className="settings-actions">
              <button className="btn btn--primary" onClick={save} disabled={saving}>
                {saving ? "Saving…" : "Save"}
              </button>
              <button className="btn btn--ghost" onClick={test} disabled={testing}>
                {testing ? "Testing…" : "Test connection"}
              </button>
              {saved && (
                <span className={saved.kind === "ok" ? "text-ok" : saved.kind === "warn" ? "text-warn" : "text-error"}>
                  {saved.msg}
                </span>
              )}
            </div>
            {testResult && (
              <p className={testResult.startsWith("OK") ? "text-ok" : "text-error"}>
                {testResult}
              </p>
            )}
            <p className="text-muted settings-note">
              {info && !info.keychainAvailable
                ? "⚠ Keychain OS tidak tersedia — API key tidak bisa disimpan. Alternatif: set env AGENT1337_API_KEY lalu restart aplikasi."
                : "API key disimpan di keychain OS (tidak pernah ke log/frontend). Saat penyimpanan pertama, OS bisa meminta password untuk membuat/membuka wallet — cukup sekali per sesi."}
            </p>

            <div className="section-label" style={{ marginTop: 16 }}>
              Appearance
            </div>
            <div className="settings-actions">
              <button className="btn btn--ghost" onClick={onToggleTheme}>
                Theme: {theme === "dark" ? "Dark" : "Light"}
              </button>
            </div>

            <div className="section-label" style={{ marginTop: 16 }}>
              Privacy
            </div>
            <p className="text-muted settings-note">
              Tools run locally. Sent to the AI provider: chat text, tool
              manifests, and task summaries (counters + ≤20 sanitized
              samples). Never sent: attachment contents, raw logs, absolute
              paths, API keys. Audit log lives in <span className="mono">workspace/audit/</span>.
            </p>
            <div className="settings-actions" style={{ marginTop: 8 }}>
              <button
                className="btn btn--ghost"
                onClick={async () => {
                  setExportMsg(null);
                  try {
                    const path = await auditExport();
                    if (path) setExportMsg(`Exported to ${path}`);
                  } catch (err) {
                    setExportMsg(String(err));
                  }
                }}
              >
                Export audit log
              </button>
              {exportMsg && <span className="text-muted settings-note">{exportMsg}</span>}
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
