import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  authProfileVerify,
  authProfilesGet,
  authProfilesSave,
  getSettings,
  parseSetting,
  saveSettings,
  scopeGet,
  scopeSave,
  scopeSyncHackerOne,
  SETTING_BUG_HUNTING,
  SETTING_H1_TOKEN,
  type AuthProfile,
  type ScopeConfig,
  type ScopeEntry,
  type WorkspaceEntry,
} from "../lib/wails";
import { useFocusTrap } from "../lib/focusTrap";
import { notifyBugHuntingChanged } from "../lib/bugHuntingStatus";
import { AlertTriangleIcon, PlusIcon, ShieldIcon, XIcon } from "./icons";

/**
 * Panel scope program bug bounty satu proyek (issue #21): guard toggle,
 * meta program, sinkron Hacker One, dan daftar entri manual. Entri
 * synced hanya bisa dihapus (sync berikutnya mengembalikannya); guard
 * dan meta disimpan lewat tombol Save.
 */

const KINDS = ["domain", "wildcard_domain", "url", "cidr", "mobile_app", "other"];
const AUTH_KINDS = ["cookie", "bearer", "header"];
const PLATFORMS = ["", "hackerone", "bugcrowd", "intigriti", "yeswehack", "other"];

function newEntryId(): string {
  return `se_${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`;
}

export interface ScopePanelProps {
  open: boolean;
  project: WorkspaceEntry | null;
  onClose: () => void;
}

export function ScopePanel({ open, project, onClose }: ScopePanelProps) {
  const panelRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(panelRef, open);
  const [cfg, setCfg] = useState<ScopeConfig>({ guard: false, entries: [] });
  const [globalBugHunting, setGlobalBugHunting] = useState(false);
  const [token, setToken] = useState("");
  const [draftKind, setDraftKind] = useState("domain");
  /** Profil sesi (#28) + form tambah. */
  const [auths, setAuths] = useState<AuthProfile[]>([]);
  const [authAlias, setAuthAlias] = useState("");
  const [authKind, setAuthKind] = useState("cookie");
  const [authName, setAuthName] = useState("");
  const [authValue, setAuthValue] = useState("");
  /** Verify profile (#28): URL + hasil per alias. */
  const [verifyAlias, setVerifyAlias] = useState("");
  const [verifyUrl, setVerifyUrl] = useState("");
  const [verifyResult, setVerifyResult] = useState("");
  const [verifying, setVerifying] = useState(false);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [error, setError] = useState("");
  const [saveMsg, setSaveMsg] = useState("");
  const baselineRef = useRef("");
  const dirtyRef = useRef(false);

  const serializeCfg = (c: ScopeConfig) =>
    JSON.stringify({ ...c, entries: c.entries ?? [] });

  const requestClose = () => {
    if (dirtyRef.current) {
      const ok = window.confirm(
        "Discard unsaved scope changes? Changes to mode, metadata, or entries will be lost.",
      );
      if (!ok) return;
    }
    onClose();
  };

  useEffect(() => {
    if (!open || !project) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        if (dirtyRef.current) {
          const ok = window.confirm(
            "Discard unsaved scope changes? Changes to mode, metadata, or entries will be lost.",
          );
          if (!ok) return;
        }
        onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, project, onClose]);

  useEffect(() => {
    if (!open || !project) return;
    setLoading(true);
    setError("");
    setSaveMsg("");
    Promise.all([scopeGet(project.id), getSettings(), authProfilesGet(project.id)])
      .then(([loaded, settings, profiles]) => {
        const normalized = { ...loaded, entries: loaded.entries ?? [] };
        setCfg(normalized);
        baselineRef.current = serializeCfg(normalized);
        setGlobalBugHunting(parseSetting(settings[SETTING_BUG_HUNTING]) === "true");
        setToken(settings[SETTING_H1_TOKEN]?.replace(/^"|"$/g, "") ?? "");
        setAuths(profiles);
      })
      .catch((err) => setError(String(err)))
      .finally(() => setLoading(false));
  }, [open, project]);

  const entries = cfg.entries ?? [];
  const bugHuntingValue = cfg.bugHunting ?? "inherit";
  const effectiveBugHunting =
    bugHuntingValue === "on" ||
    (bugHuntingValue === "inherit" && (cfg.guard || globalBugHunting));
  const dirty = baselineRef.current !== "" && baselineRef.current !== serializeCfg(cfg);
  dirtyRef.current = dirty;
  if (!open || !project) return null;

  const setEntries = (next: ScopeEntry[]) => setCfg({ ...cfg, entries: next });

  const save = async () => {
    setSaving(true);
    setError("");
    setSaveMsg("");
    try {
      const next = await scopeSave(project.id, {
        ...cfg,
        entries: (cfg.entries ?? []).filter((e) => e.value.trim() !== ""),
      });
      const normalized = { ...next, entries: next.entries ?? [] };
      setCfg(normalized);
      baselineRef.current = serializeCfg(normalized);
      notifyBugHuntingChanged();
      // Token disimpan lewat settings generik bila user mengisi nilainya.
      // SettingsGet menutup nilai rahasia ("") — kosong berarti "tidak
      // diubah", bukan "hapus token tersimpan".
      const current = (await getSettings())[SETTING_H1_TOKEN]?.replace(/^"|"$/g, "") ?? "";
      if (token !== "" && token !== current) {
        await saveSettings({ [SETTING_H1_TOKEN]: token });
      }
      setSaveMsg("Scope saved.");
    } catch (err) {
      setError(`Could not save scope. Check workspace storage and retry (${String(err).replace(/^Error:\s*/, "")}).`);
    } finally {
      setSaving(false);
    }
  };

  const saveAuths = async (next: AuthProfile[]) => {
    setError("");
    try {
      await authProfilesSave(project.id, next);
      setAuths(await authProfilesGet(project.id));
    } catch (err) {
      setError(String(err));
    }
  };

  const runVerify = async (alias: string) => {
    setVerifying(true);
    setVerifyResult("");
    setError("");
    try {
      const r = await authProfileVerify(project.id, alias, verifyUrl);
      setVerifyResult(
        `HTTP ${r.status} · session echoed back: ${r.echoed ? "YES (value stays masked)" : "no"}`,
      );
    } catch (err) {
      setVerifyResult(String(err));
    } finally {
      setVerifying(false);
    }
  };

  const addAuth = () => {
    const alias = authAlias.trim();
    if (!alias || !authValue.trim()) return;
    void saveAuths([...auths, { alias, kind: authKind, name: authName.trim(), value: authValue }]);
    setAuthAlias("");
    setAuthName("");
    setAuthValue("");
  };

  const sync = async () => {
    setSyncing(true);
    setError("");
    try {
      if (token !== "") {
        await saveSettings({ [SETTING_H1_TOKEN]: token });
      }
      const next = await scopeSyncHackerOne(project.id, cfg.handle ?? "");
      setCfg({ ...next, entries: next.entries ?? [] });
      notifyBugHuntingChanged();
    } catch (err) {
      setError(`Could not sync HackerOne scope. Check the token/handle and retry (${String(err).replace(/^Error:\s*/, "")}).`);
    } finally {
      setSyncing(false);
    }
  };

  const synced = entries.filter((e) => e.source === "synced").length;
  const excluded = entries.filter((e) => e.excluded).length;

  return createPortal(
    <div className="approval-modal-overlay" onClick={requestClose}>
      <div
        ref={panelRef}
        className="scope-panel-modal"
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
        aria-label="Authorized Scope"
        tabIndex={-1}
      >
        <div className="report-compare-head">
          <div className="report-compare-title">
            <span className="report-compare-icon" aria-hidden="true">
              <ShieldIcon size={14} />
            </span>
            <div>
              <div className="report-compare-title-main" role="heading" aria-level={2}>Authorized Scope</div>
              <div className="report-compare-title-sub mono">{project.name}</div>
            </div>
          </div>
          <button type="button" className="icon-btn" onClick={requestClose} aria-label="Close scope panel" title="Close (Esc)">
            <XIcon size={14} />
          </button>
        </div>

        <div className="scope-panel-body">
          <p className="scope-intro-line">
            Authorized Scope is the <strong>target list the agent reads when Bug Hunting Platform
            mode is ON</strong> for this project; in mode ON the scope guard is enforced
            automatically whenever entries are loaded.
          </p>

          {loading && <p className="report-compare-muted">Loading scope…</p>}
          {!loading && error && (
            <div className="report-compare-error" role="alert">
              <AlertTriangleIcon size={14} />
              <span>{error}</span>
            </div>
          )}

          {!loading && (
            <>
              <div className="scope-guard-row">
                <span>
                  <strong>Bug Hunting Platform mode</strong> — override the global default for
                  this project. <em>On</em>: scope-first prompting, automatic scope enforcement
                  when scope is loaded, and restricted exploit tools require loaded scope.
                  <em>Off</em>: neutral toolkit.
                </span>
                <select
                  className="input"
                  aria-label="Bug Hunting Platform mode"
                  value={bugHuntingValue}
                  onChange={(e) =>
                    setCfg({
                      ...cfg,
                      bugHunting: e.target.value as ScopeConfig["bugHunting"],
                    })
                  }
                >
                  <option value="inherit">Inherit global ({globalBugHunting ? "On" : "Off"})</option>
                  <option value="on">On</option>
                  <option value="off">Off</option>
                </select>
              </div>
              <p className="scope-auth-hint" aria-live="polite">
                {dirty ? "After save" : "Effective"} for this project:{" "}
                <strong>{effectiveBugHunting ? "ON — Bug Hunting Platform" : "OFF — neutral toolkit"}</strong>
                {bugHuntingValue === "inherit" && cfg.guard && !globalBugHunting
                  ? " (older projects with scope guard enabled default to On)"
                  : ""}
              </p>
              <details className="scope-help">
                <summary>How Authorized Scope works</summary>
                <ul>
                  <li>
                    <strong>Scope entries</strong> — authorized targets. In mode ON the scope guard
                    rejects out-of-scope targets at the gateway; in mode OFF this list is not enforced.
                  </li>
                  <li>
                    <strong>Platform + handle</strong> — identity and auto-sync source only (sync
                    supports HackerOne); manual entries work for any platform without an API token.
                  </li>
                  <li>
                    <strong>Auth profiles</strong> — scanner sessions replayed via{" "}
                    <code>auth_profile</code>, and cookies for the agent browser via{" "}
                    <code>browser_open</code>. Platform logins live in Settings → Bug Hunting Platform.
                  </li>
                </ul>
              </details>

              <div className="scope-meta-grid">
                <label>
                  <span>Platform</span>
                  <select
                    className="input"
                    title="Identity + sync source only. The agent reads the scope list from this panel regardless; auto-sync supports HackerOne."
                    value={cfg.platform ?? ""}
                    onChange={(e) => setCfg({ ...cfg, platform: e.target.value })}
                  >
                    {PLATFORMS.map((p) => (
                      <option key={p} value={p}>
                        {p === "" ? "—" : p}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  <span>Handle</span>
                  <input
                    className="input mono"
                    value={cfg.handle ?? ""}
                    placeholder="e.g. acme"
                    onChange={(e) => setCfg({ ...cfg, handle: e.target.value })}
                  />
                </label>
                <label>
                  <span>Program name</span>
                  <input
                    className="input"
                    value={cfg.name ?? ""}
                    onChange={(e) => setCfg({ ...cfg, name: e.target.value })}
                  />
                </label>
                <label>
                  <span>Policy URL</span>
                  <input
                    className="input mono"
                    value={cfg.policyUrl ?? ""}
                    onChange={(e) => setCfg({ ...cfg, policyUrl: e.target.value })}
                  />
                </label>
              </div>

              <label className="scope-guard-row">
                <input
                  type="checkbox"
                  checked={cfg.watch ?? false}
                  onChange={(e) => setCfg({ ...cfg, watch: e.target.checked })}
                />
                <span>
                  <strong>Watch scope changes</strong> — re-sync this program every 6 hours
                  and record what changed (saved below; also audited). Requires the HackerOne
                  token below.
                </span>
              </label>

              {cfg.lastDelta && (cfg.lastDelta.added?.length || cfg.lastDelta.removed?.length || cfg.lastDelta.changed?.length) ? (
                <div className="scope-delta" aria-label="Scope changes since last sync">
                  <div className="project-reports-head">
                    <span>
                      Scope changes
                      {cfg.lastDelta.at
                        ? ` — ${new Date(cfg.lastDelta.at * 1000).toLocaleString()}`
                        : ""}
                    </span>
                  </div>
                  {(cfg.lastDelta.added ?? []).map((e) => (
                    <p key={`a${e.value}`} className="scope-delta-line scope-delta-add">
                      + {e.kind} {e.value}
                      {e.bounty ? " (bounty)" : ""}
                    </p>
                  ))}
                  {(cfg.lastDelta.removed ?? []).map((e) => (
                    <p key={`r${e.value}`} className="scope-delta-line scope-delta-del">
                      − {e.kind} {e.value}
                    </p>
                  ))}
                  {(cfg.lastDelta.changed ?? []).map((c, i) => (
                    <p key={`c${i}`} className="scope-delta-line">
                      ≠ {c.kind} {c.value}: {c.field} {c.from} → {c.to}
                    </p>
                  ))}
                </div>
              ) : null}

              {(cfg.platform ?? "") === "hackerone" ? (
              <>
              <div className="settings-sublabel">HackerOne sync (optional)</div>
              <p className="scope-auth-hint">
                The token is <strong>only</strong> for auto-syncing this program's entries and
                searching disclosed HackerOne reports. The agent reads the scope entries above
                without any token.
              </p>
              <div className="scope-sync-row">
                <input
                  className="input mono"
                  type="password"
                  placeholder="HackerOne API token (optional)"
                  aria-label="HackerOne API token"
                  value={token}
                  onChange={(e) => setToken(e.target.value)}
                />
                <button
                  type="button"
                  className="btn btn--ghost"
                  disabled={syncing || !(cfg.handle ?? "").trim()}
                  title={
                    (cfg.handle ?? "").trim()
                      ? "Pull structured scopes from the HackerOne API (official API only)"
                      : "Set the program handle first"
                  }
                  onClick={() => void sync()}
                >
                  {syncing ? "Syncing…" : `Sync from HackerOne${synced ? ` (${synced} synced)` : ""}`}
                </button>
                {cfg.syncedAt ? (
                  <span className="scope-synced-at mono">
                    last sync {new Date(cfg.syncedAt * 1000).toLocaleString()}
                  </span>
                ) : null}
              </div>
              </>
              ) : (
                <p className="scope-auth-hint">
                  Auto-sync from a platform API currently supports <strong>HackerOne only</strong>.
                  For {cfg.platform ? `${cfg.platform}` : "this program"} — add scope entries
                  manually below, or ask the agent to read the program/engagement page with its
                  browser session (<code>browser_open</code> + snapshot). Your posted reports on
                  the platform are also visible to the agent through that browser session — no API
                  token needed.
                </p>
              )}

              <div className="scope-auth-section" aria-label="Auth profiles">
                <div className="project-reports-head">
                  <span>Auth profiles</span>
                </div>
                <p className="scope-auth-hint">
                  Session credentials for this project, usable two ways:
                  <br />
                  <strong>Scanner tools</strong> (http_probe, web_crawl, web_fuzz, …) replay
                  this header on every request via <code>auth_profile</code>.
                  <br />
                  <strong>Agent browser</strong> — cookie profiles become the browser session:
                  the agent calls <code>browser_open</code> with <code>auth_profile</code> and
                  the cookies are applied to the target host automatically. Bearer/header
                  profiles are scanner-only (a browser cannot replay raw headers).
                  <br />
                  <strong>Platform logins</strong> (Bugcrowd / HackerOne) are separate — log in
                  once via Settings → Bug Hunting Platform; auth profiles never touch the platform.
                  Values never reach the model, logs, or reports, and every replay requires your
                  approval.
                </p>
                {auths.map((p) => (
                  <div key={p.alias}>
                    <div className="findings-row">
                    <div className="findings-row-main">
                      <span className="findings-row-name mono">{p.alias}</span>
                      <span className="mono findings-row-asset">
                        {p.kind === "header" ? `${p.name}: …` : p.kind === "bearer" ? "Authorization: Bearer …" : "Cookie: …"}
                      </span>
                    </div>
                    <span className="findings-row-actions">
                      <button
                        type="button"
                        className="btn btn--ghost"
                        title="Test this profile with one GET (reports status + whether the session was echoed — never the value)"
                        onClick={() => {
                          setVerifyAlias(verifyAlias === p.alias ? "" : p.alias);
                          setVerifyResult("");
                        }}
                      >
                        Verify
                      </button>
                      <button
                        type="button"
                        className="icon-btn"
                        aria-label={`Remove ${p.alias}`}
                        onClick={() => void saveAuths(auths.filter((x) => x.alias !== p.alias))}
                      >
                        <XIcon size={12} />
                      </button>
                    </span>
                  </div>
                  {verifyAlias === p.alias && (
                    <div className="auth-verify-row">
                      <input
                        className="input mono"
                        placeholder="Verification URL (a page that changes when logged in)"
                        aria-label={`Verify URL for ${p.alias}`}
                        value={verifyUrl}
                        onChange={(e) => setVerifyUrl(e.target.value)}
                      />
                      <button
                        type="button"
                        className="btn btn--ghost"
                        disabled={!verifyUrl.trim().startsWith("http") || verifying}
                        onClick={() => void runVerify(p.alias)}
                      >
                        {verifying ? "…" : "Go"}
                      </button>
                      {verifyResult && <span className="auth-verify-result">{verifyResult}</span>}
                    </div>
                  )}
                  </div>
                ))}
                <div className="scope-add-row">
                  <input
                    className="input mono"
                    placeholder="alias (e.g. admin-session)"
                    aria-label="Auth profile alias"
                    value={authAlias}
                    onChange={(e) => setAuthAlias(e.target.value)}
                  />
                  <select
                    className="input mono"
                    value={authKind}
                    aria-label="Auth profile kind"
                    onChange={(e) => setAuthKind(e.target.value)}
                  >
                    {AUTH_KINDS.map((k) => (
                      <option key={k}>{k}</option>
                    ))}
                  </select>
                  {authKind === "header" && (
                    <input
                      className="input mono"
                      placeholder="Header name"
                      aria-label="Auth header name"
                      value={authName}
                      onChange={(e) => setAuthName(e.target.value)}
                    />
                  )}
                  <input
                    className="input mono"
                    type="password"
                    placeholder="Value (session cookie / token)"
                    aria-label="Auth profile value"
                    value={authValue}
                    onChange={(e) => setAuthValue(e.target.value)}
                  />
                  <button
                    type="button"
                    className="btn btn--ghost"
                    aria-label="Add auth profile"
                    disabled={!authAlias.trim() || !authValue.trim()}
                    onClick={addAuth}
                  >
                    <PlusIcon size={12} />
                    <span>Add</span>
                  </button>
                </div>
              </div>

              <div className="scope-entries-editor" aria-label="Scope entries">
                <div className="section-label">
                  Scope entries — {entries.length - excluded} in scope · {excluded} excluded
                </div>
                {entries.map((e, i) => (
                  <div className="dyn-field-row scope-entry-row" key={e.id}>
                    <select
                      className="input dyn-field-input scope-entry-kind"
                      aria-label={`Entry kind ${i + 1}`}
                      value={e.kind}
                      onChange={(ev) =>
                        setEntries(entries.map((x) => (x.id === e.id ? { ...x, kind: ev.target.value } : x)))
                      }
                    >
                      {KINDS.map((k) => (
                        <option key={k} value={k}>
                          {k}
                        </option>
                      ))}
                    </select>
                    <input
                      className="input dyn-field-input dyn-field-value mono"
                      aria-label={`Entry value ${i + 1}`}
                      value={e.value}
                      placeholder="*.example.com / 203.0.113.0/24"
                      onChange={(ev) =>
                        setEntries(entries.map((x) => (x.id === e.id ? { ...x, value: ev.target.value } : x)))
                      }
                    />
                    <label className="scope-entry-excluded" title="Excluded entries always win over inclusions">
                      <input
                        type="checkbox"
                        checked={e.excluded}
                        aria-label={`Exclude entry ${i + 1}`}
                        onChange={(ev) =>
                          setEntries(entries.map((x) => (x.id === e.id ? { ...x, excluded: ev.target.checked } : x)))
                        }
                      />
                      <span>excl</span>
                    </label>
                    {e.source === "synced" && <span className="pill mono">synced</span>}
                    <button
                      type="button"
                      className="icon-btn dyn-field-remove"
                      aria-label={`Remove entry ${e.value || i + 1}`}
                      title="Remove entry"
                      onClick={() => setEntries(entries.filter((x) => x.id !== e.id))}
                    >
                      <XIcon size={12} />
                    </button>
                  </div>
                ))}
                {entries.some((e) => !e.value.trim()) && (
                  <p className="scope-entries-empty">Rows with an empty value are dropped on save.</p>
                )}
                <button
                  type="button"
                  className="btn btn--ghost btn--sm dyn-field-add"
                  onClick={() =>
                    setEntries([
                      ...entries,
                      { id: newEntryId(), kind: draftKind, value: "", source: "manual" },
                    ])
                  }
                >
                  <PlusIcon size={12} />
                  <span>Add entry</span>
                </button>
              </div>

            </>
          )}
        </div>

        <div className="scope-panel-foot">
          <span className="mono">
            {entries.length - excluded} in scope · {excluded} excluded
          </span>
          <button
            type="button"
            className="btn btn--primary"
            disabled={saving || loading}
            onClick={() => void save()}
          >
            {saving ? "Saving…" : "Save scope"}
          </button>
          {saveMsg && (
            <span className="text-ok" role="status">
              {saveMsg}
            </span>
          )}
        </div>
      </div>
    </div>,
    document.body,
  );
}
