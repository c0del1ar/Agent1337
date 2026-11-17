import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  authProfileVerify,
  authProfilesGet,
  authProfilesSave,
  getSettings,
  saveSettings,
  scopeGet,
  scopeSave,
  scopeSyncHackerOne,
  SETTING_H1_TOKEN,
  type AuthProfile,
  type ScopeConfig,
  type ScopeEntry,
  type WorkspaceEntry,
} from "../lib/wails";
import { useFocusTrap } from "../lib/focusTrap";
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
  const [token, setToken] = useState("");
  const [draftKind, setDraftKind] = useState("domain");
  const [draftValue, setDraftValue] = useState("");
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

  useEffect(() => {
    if (!open || !project) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, project, onClose]);

  useEffect(() => {
    if (!open || !project) return;
    setLoading(true);
    setError("");
    Promise.all([scopeGet(project.id), getSettings(), authProfilesGet(project.id)])
      .then(([loaded, settings, profiles]) => {
        setCfg({ ...loaded, entries: loaded.entries ?? [] });
        setToken(settings[SETTING_H1_TOKEN]?.replace(/^"|"$/g, "") ?? "");
        setAuths(profiles);
      })
      .catch((err) => setError(String(err)))
      .finally(() => setLoading(false));
  }, [open, project]);

  if (!open || !project) return null;

  const entries = cfg.entries ?? [];

  const setEntries = (next: ScopeEntry[]) => setCfg({ ...cfg, entries: next });

  const addEntry = () => {
    const value = draftValue.trim();
    if (!value) return;
    setEntries([...entries, { id: newEntryId(), kind: draftKind, value, source: "manual" }]);
    setDraftValue("");
  };

  const save = async () => {
    setSaving(true);
    setError("");
    try {
      const next = await scopeSave(project.id, cfg);
      setCfg({ ...next, entries: next.entries ?? [] });
      // Token disimpan lewat settings generik bila user mengubahnya.
      const current = (await getSettings())[SETTING_H1_TOKEN]?.replace(/^"|"$/g, "") ?? "";
      if (token !== current) {
        await saveSettings({ [SETTING_H1_TOKEN]: token });
      }
    } catch (err) {
      setError(String(err));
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
    } catch (err) {
      setError(String(err));
    } finally {
      setSyncing(false);
    }
  };

  const synced = entries.filter((e) => e.source === "synced").length;
  const excluded = entries.filter((e) => e.excluded).length;

  return createPortal(
    <div className="approval-modal-overlay" onClick={onClose}>
      <div
        ref={panelRef}
        className="scope-panel-modal"
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
        aria-label="Program scope"
        tabIndex={-1}
      >
        <div className="report-compare-head">
          <div className="report-compare-title">
            <span className="report-compare-icon" aria-hidden="true">
              <ShieldIcon size={14} />
            </span>
            <div>
              <div className="report-compare-title-main">Program scope</div>
              <div className="report-compare-title-sub mono">{project.name}</div>
            </div>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close scope panel" title="Close (Esc)">
            <XIcon size={14} />
          </button>
        </div>

        <div className="scope-panel-body">
          {loading && <p className="report-compare-muted">Loading scope…</p>}
          {!loading && error && (
            <div className="report-compare-error">
              <AlertTriangleIcon size={14} />
              <span>{error}</span>
            </div>
          )}

          {!loading && (
            <>
              <label className="scope-guard-row">
                <input
                  type="checkbox"
                  checked={cfg.guard}
                  onChange={(e) => setCfg({ ...cfg, guard: e.target.checked })}
                />
                <span>
                  <strong>Scope guard</strong> — reject tool calls whose targets fall outside
                  this scope, in every autonomy mode (like the tool deny list). With no
                  entries, everything is out of scope.
                </span>
              </label>

              <div className="scope-meta-grid">
                <label>
                  <span>Platform</span>
                  <select
                    className="input"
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

              <div className="scope-sync-row">
                <input
                  className="input mono"
                  type="password"
                  placeholder="HackerOne API token"
                  value={token}
                  aria-label="HackerOne API token"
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
                  once via Settings → Platform sessions; auth profiles never touch the platform.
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

              <table className="scope-entries-table">
                <thead>
                  <tr>
                    <th>Kind</th>
                    <th>Value</th>
                    <th title="Excluded entries always win over inclusions">Excl.</th>
                    <th>Source</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {entries.length === 0 && (
                    <tr>
                      <td colSpan={5} className="scope-entries-empty">
                        No scope entries yet — sync from HackerOne or add manual entries.
                      </td>
                    </tr>
                  )}
                  {entries.map((e) => (
                    <tr key={e.id} className={e.excluded ? "scope-row-excluded" : undefined}>
                      <td className="mono">{e.kind}</td>
                      <td className="mono" title={e.instruction || e.value}>
                        {e.value}
                      </td>
                      <td>
                        <input
                          type="checkbox"
                          checked={e.excluded}
                          aria-label={`Exclude ${e.value}`}
                          onChange={(ev) =>
                            setEntries(
                              entries.map((x) =>
                                x.id === e.id ? { ...x, excluded: ev.target.checked } : x,
                              ),
                            )
                          }
                        />
                      </td>
                      <td>{e.source === "synced" ? "synced" : "manual"}</td>
                      <td>
                        <button
                          type="button"
                          className="icon-btn"
                          aria-label={`Remove ${e.value}`}
                          title="Remove entry"
                          onClick={() => setEntries(entries.filter((x) => x.id !== e.id))}
                        >
                          <XIcon size={12} />
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>

              <div className="scope-add-row">
                <select
                  className="input mono"
                  value={draftKind}
                  aria-label="Entry kind"
                  onChange={(e) => setDraftKind(e.target.value)}
                >
                  {KINDS.map((k) => (
                    <option key={k} value={k}>
                      {k}
                    </option>
                  ))}
                </select>
                <input
                  className="input mono"
                  placeholder="*.example.com / 203.0.113.0/24 / https://…"
                  value={draftValue}
                  aria-label="Entry value"
                  onChange={(e) => setDraftValue(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") addEntry();
                  }}
                />
                <button type="button" className="btn btn--ghost" onClick={addEntry} disabled={!draftValue.trim()}>
                  <PlusIcon size={12} />
                  <span>Add</span>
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
        </div>
      </div>
    </div>,
    document.body,
  );
}
