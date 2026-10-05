import { useEffect, useState } from "react";
import {
  auditExport,
  providerActivate,
  providerBalance,
  providerGet,
  providerTest,
  toolDenyGet,
  toolDenySet,
  type ProviderAccount,
  type ProviderInfo,
} from "../lib/wails";
import type { Theme } from "../lib/wails";
import type { FontScale } from "../features/settings/useSettings";
import { MCPPanel } from "./MCPPanel";
import { PlaybooksPanel } from "./PlaybooksPanel";

export interface SettingsModalProps {
  open: boolean;
  theme: Theme;
  fontScale: FontScale;
  nativeBypass: boolean;
  onClose: () => void;
  onToggleTheme: () => void;
  onSetFontScale: (scale: FontScale) => void;
  onToggleNativeBypass: () => void;
}

function formatCredits(n: number): string {
  if (Number.isInteger(n)) return n.toLocaleString();
  return n.toLocaleString(undefined, { maximumFractionDigits: 2 });
}

export function SettingsModal({
  open,
  theme,
  fontScale,
  nativeBypass,
  onClose,
  onToggleTheme,
  onSetFontScale,
  onToggleNativeBypass,
}: SettingsModalProps) {
  const [info, setInfo] = useState<ProviderInfo | null>(null);
  const [account, setAccount] = useState<ProviderAccount | null>(null);
  const [balanceMsg, setBalanceMsg] = useState<string | null>(null);
  const [apiKey, setApiKey] = useState("");
  const [activating, setActivating] = useState(false);
  const [saved, setSaved] = useState<{ kind: "ok" | "warn" | "error"; msg: string } | null>(null);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<string | null>(null);
  const [exportMsg, setExportMsg] = useState<string | null>(null);
  const [denyText, setDenyText] = useState("");
  const [denyMsg, setDenyMsg] = useState<{ kind: "ok" | "error"; msg: string } | null>(null);
  const [savingDeny, setSavingDeny] = useState(false);

  useEffect(() => {
    if (!open) return;
    providerGet().then((p) => {
      if (p) setInfo(p);
    });
    refreshBalance();
    setDenyMsg(null);
    toolDenyGet().then((patterns) => setDenyText(patterns.join("\n")));
  }, [open]);

  const refreshBalance = () => {
    setBalanceMsg(null);
    providerBalance()
      .then((a) => {
        if (a) setAccount(a);
      })
      .catch((err) => {
        setAccount(null);
        setBalanceMsg(String(err).replace(/^Error:\s*/, ""));
      });
  };

  if (!open) return null;

  const activate = async () => {
    setActivating(true);
    setSaved(null);
    try {
      const next = await providerActivate(apiKey.trim());
      setInfo(next);
      setApiKey("");
      setSaved({ kind: "ok", msg: `Activated — model: ${next.model || "?"}` });
      refreshBalance();
    } catch (err) {
      setSaved({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setActivating(false);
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

  const saveDenyList = async () => {
    setSavingDeny(true);
    setDenyMsg(null);
    try {
      const patterns = denyText
        .split(/[\n,]/)
        .map((p) => p.trim())
        .filter((p) => p && !p.startsWith("#"));
      const saved = await toolDenySet(patterns);
      setDenyText(saved.join("\n"));
      setDenyMsg({
        kind: "ok",
        msg: saved.length
          ? `Saved — ${saved.length} pattern${saved.length > 1 ? "s" : ""} active.`
          : "Saved — deny list is empty.",
      });
    } catch (err) {
      setDenyMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setSavingDeny(false);
    }
  };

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
          account.usage.creditsUsed !== undefined ? `${formatCredits(account.usage.creditsUsed)} credits` : null,
          account.usage.tokensIn ? `${account.usage.tokensIn} tok in` : null,
          account.usage.tokensOut ? `${account.usage.tokensOut} tok out` : null,
        ]
          .filter(Boolean)
          .join(" · ")}`
      : null;

  return (
    <div className="drawer-overlay" onClick={onClose}>
      <div className="settings-modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="Settings">
        <div className="drawer-head">
          <span className="drawer-name">Settings</span>
          <button className="icon-btn" onClick={onClose} aria-label="Close settings">×</button>
        </div>
        <div className="drawer-body">
          <div className="drawer-section">
            <div className="section-label">Developer API</div>
            <p className="text-muted settings-note" style={{ marginTop: 0 }}>
              Endpoint and model are managed by the API — you only need your
              key. Endpoint: <span className="mono">{info?.baseUrl || "…"}</span>
              {info?.model ? (
                <>
                  {" "}· Model: <span className="mono">{info.model}</span>
                </>
              ) : null}
            </p>
            <div className="field-row">
              <label className="field">
                <span>
                  API Key{" "}
                  {info?.hasKey && (
                    <span className="text-muted mono">
                      ({info.keyMask}
                      {info.fromEnv ? " · env" : ""})
                    </span>
                  )}
                </span>
                <input
                  className="input mono"
                  type="password"
                  placeholder={info?.hasKey ? "unchanged — paste to re-activate" : "paste your developer API key"}
                  value={apiKey}
                  onChange={(e) => setApiKey(e.target.value)}
                />
              </label>
              <div className="settings-actions" style={{ alignItems: "flex-end", marginTop: 18 }}>
                <button
                  className="btn btn--primary"
                  onClick={activate}
                  disabled={activating || !apiKey.trim()}
                >
                  {activating ? "Activating…" : "Activate"}
                </button>
                <button className="btn btn--ghost" onClick={test} disabled={testing}>
                  {testing ? "Testing…" : "Test connection"}
                </button>
              </div>
            </div>
            {saved && (
              <p className={saved.kind === "ok" ? "text-ok" : saved.kind === "warn" ? "text-warn" : "text-error"}>
                {saved.msg}
              </p>
            )}
            {testResult && (
              <p className={testResult.startsWith("OK") ? "text-ok" : "text-error"}>
                {testResult}
              </p>
            )}
            <div className="settings-sublabel" style={{ marginTop: 12 }}>
              Credits
            </div>
            <p className="settings-note">
              {balanceLine ? (
                <>
                  Balance: <strong>{balanceLine}</strong>
                  {usageLine ? <> — {usageLine}</> : null}{" "}
                  <button className="btn btn--ghost" onClick={refreshBalance} style={{ marginLeft: 8 }}>
                    Refresh
                  </button>
                </>
              ) : (
                <>
                  {balanceMsg ??
                    (info?.hasKey
                      ? "Loading balance…"
                      : "Not activated yet — paste your developer API key above.")}
                </>
              )}
            </p>
            <p className="text-muted settings-note">
              The key is stored locally in the app settings (plaintext, S11)
              and sent as a Bearer token to the gateway only. It is never
              logged, never placed in the audit trail, and never shown in
              full. Metering happens server-side. For no local storage, set
              env AGENT1337_API_KEY (overrides settings).
            </p>

            <div className="section-label" style={{ marginTop: 16 }}>
              Shell
            </div>
            <div className="settings-actions">
              <button
                className="btn btn--ghost"
                onClick={onToggleNativeBypass}
                aria-pressed={nativeBypass}
              >
                Native-first: {nativeBypass ? "Off (shell_run bebas)" : "On"}
              </button>
            </div>
            <p className="text-muted settings-note">
              Native-first menolak perintah <span className="mono">shell_run</span>{" "}
              yang sudah punya tool native (mis. <span className="mono">nmap</span>{" "}
              → <span className="mono">port_scan</span>) dan mengarahkan agent ke
              tool itu, karena hasilnya masuk ke report dan matriks ATT&amp;CK.
              Pipeline dan perintah majemuk tetap boleh lewat. Mematikan ini
              hanya keputusan Anda — agent tidak bisa mengubahnya, dan setiap
              pemakaiannya tercatat di audit log.
            </p>

            <div className="section-label" style={{ marginTop: 16 }}>
              MCP servers
            </div>
            <MCPPanel onDismiss={onClose} />

            <div className="section-label" style={{ marginTop: 16 }}>
              Playbooks
            </div>
            <PlaybooksPanel />

            <div className="section-label" style={{ marginTop: 16 }}>
              Tool deny list
            </div>
            <p className="text-muted settings-note" style={{ marginTop: 4 }}>
              One regex per line — tools whose name matches are never offered
              to the agent and are rejected even if the model calls them
              anyway (audited as <span className="mono">policy.deny</span>).
              This applies in every mode, including Full Access. MCP tools
              are named <span className="mono">mcp_&lt;server&gt;__&lt;tool&gt;</span>,
              e.g. <span className="mono">mcp_untrusted__.*</span>. An empty
              list denies nothing.
            </p>
            <textarea
              className="input mono"
              rows={3}
              value={denyText}
              onChange={(e) => setDenyText(e.target.value)}
              placeholder={"http_.*\nmcp_untrusted__.*"}
              aria-label="Tool deny list patterns"
              spellCheck={false}
            />
            <div className="settings-actions" style={{ marginTop: 8 }}>
              <button className="btn btn--ghost" onClick={saveDenyList} disabled={savingDeny}>
                {savingDeny ? "Saving…" : "Save deny list"}
              </button>
              {denyMsg && (
                <span className={denyMsg.kind === "ok" ? "text-ok" : "text-error"}>{denyMsg.msg}</span>
              )}
            </div>

            <div className="section-label" style={{ marginTop: 16 }}>
              Appearance &amp; Layout
            </div>
            <div className="settings-actions">
              <button className="btn btn--ghost" onClick={onToggleTheme}>
                Theme: {theme === "dark" ? "Dark" : "Light"}
              </button>
            </div>
            <div style={{ marginTop: 12 }}>
              <div className="settings-sublabel">UI Font Size Scale</div>
              <div className="font-scale-group" role="radiogroup" aria-label="UI Font Size Scale">
                {(["compact", "normal", "comfortable", "large"] as const).map((s) => (
                  <button
                    key={s}
                    className={`btn ${fontScale === s ? "btn--primary" : "btn--ghost"}`}
                    onClick={() => onSetFontScale(s)}
                    aria-checked={fontScale === s}
                    role="radio"
                  >
                    {s === "compact"
                      ? "Compact (90%)"
                      : s === "normal"
                      ? "Standard (100%)"
                      : s === "comfortable"
                      ? "Comfortable (110%)"
                      : "Large (120%)"}
                  </button>
                ))}
              </div>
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
