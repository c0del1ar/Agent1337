/**
 * PlatformSessionsPanel — sesi login platform bug bounty (ADR 0004) +
 * pemilihan browser multi-keluarga (ADR 0005).
 *
 * Login adalah aksi USER: tombol Login membuka jendela browser headed
 * dengan profil persisten app (per keluarga browser); user mengetik
 * kredensialnya sendiri di sana (aplikasi tidak pernah melihatnya),
 * lalu menekan Done. Cookie tinggal di profil dan otomatis terpakai oleh
 * tool browser_* milik agent — tanpa pernah masuk konteks model maupun
 * audit.
 *
 * Browser agent dideteksi dari mesin (chromium-family = CDP,
 * firefox-family = BiDi); auto mengikuti default OS, atau pin salah satu
 * di daftar.
 */

import { useCallback, useEffect, useState } from "react";
import {
  browserLoginDone,
  browserLoginStart,
  browserLogout,
  browserStatus,
  getSettings,
  parseSetting,
  saveSettings,
  type BrowserPlatformStatus,
  type BrowserStatusAll,
} from "../lib/wails";

const HEADLESS_KEY = "browser.headless";
const BINARY_KEY = "browser.binary";

/** family badge — CDP (chromium) / BiDi (firefox). */
function familyBadge(f: string) {
  return (
    <span
      className="text-muted mono"
      title={f === "firefox" ? "WebDriver BiDi" : "Chrome DevTools Protocol (CDP)"}
    >
      {f === "firefox" ? "BiDi" : "CDP"}
    </span>
  );
}

/** status pill — logged_in hijau, logged_out merah, unknown abu. */
function sessionState(st: BrowserPlatformStatus["status"]) {
  const label = st === "logged_in" ? "Logged in" : st === "logged_out" ? "Not logged in" : "Unknown";
  const cls = st === "logged_in" ? "text-ok" : "text-muted";
  return <span className={cls}>{label}</span>;
}

export function PlatformSessionsPanel() {
  const [status, setStatus] = useState<BrowserStatusAll | null>(null);
  const [headless, setHeadless] = useState(false);
  const [binarySetting, setBinarySetting] = useState("auto");
  const [busy, setBusy] = useState<string>("");
  const [error, setError] = useState<string>("");
  // platform yang jendela login-nya sedang terbuka (menunggu Done).
  const [pendingLogin, setPendingLogin] = useState<string>("");

  const refresh = useCallback(async () => {
    try {
      const s = await browserStatus();
      setStatus(s);
      if (s.detected.length === 0) {
        setError(
          "No supported browser found — install Chrome/Chromium/Brave/Edge (CDP) or Firefox/LibreWolf/Waterfox/Zen/Floorp (BiDi). The app never downloads a browser.",
        );
      } else {
        setError("");
      }
      // Sinkron toggle + picker dengan setting tersimpan (JSON-encoded).
      const settings = await getSettings();
      setHeadless(parseSetting(settings[HEADLESS_KEY]) === "true");
      const bin = parseSetting(settings[BINARY_KEY]) ?? "auto";
      setBinarySetting(bin === "" ? "auto" : bin);
    } catch {
      setError("Could not update browser sessions. Check browser availability and retry.");
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const pickBrowser = async (value: string) => {
    setBusy("browser");
    setError("");
    try {
      // "auto" atau path absolut binary terdeteksi.
      await saveSettings({ [BINARY_KEY]: value === "auto" ? "auto" : value });
      setBinarySetting(value);
      setPendingLogin("");
      await refresh();
    } catch {
      setError("Could not save the browser preference. Check workspace storage and retry.");
    } finally {
      setBusy("");
    }
  };

  const doLogin = async (id: string) => {
    setBusy(id);
    setError("");
    try {
      await browserLoginStart(id);
      setPendingLogin(id);
    } catch {
      setError("Could not update browser sessions. Check browser availability and retry.");
    } finally {
      setBusy("");
    }
  };

  const doDone = async (id: string) => {
    setBusy(id);
    try {
      await browserLoginDone(id);
      setPendingLogin("");
      await refresh();
    } catch {
      setError("Could not update browser sessions. Check browser availability and retry.");
    } finally {
      setBusy("");
    }
  };

  const doLogout = async (id: string) => {
    setBusy(id);
    try {
      await browserLogout(id);
      await refresh();
    } catch {
      setError("Could not update browser sessions. Check browser availability and retry.");
    } finally {
      setBusy("");
    }
  };

  const toggleHeadless = async (on: boolean) => {
    setBusy("browser");
    setError("");
    try {
      // SettingsMap bernilai string (backend menyimpan JSON); encode
      // boolean jadi "true"/"false" string yang ParseBool pahami.
      await saveSettings({ [HEADLESS_KEY]: on ? "true" : "false" });
      setHeadless(on);
      setPendingLogin("");
      await refresh();
    } catch {
      setError("Could not save the browser preference. Check workspace storage and retry.");
    } finally {
      setBusy("");
    }
  };

  return (
    <div className="settings-rows">
      {error && (
        <p role="status" className="settings-note text-error">
          {error}{" "}
          <button className="btn btn--ghost" onClick={refresh}>
            Retry
          </button>
        </p>
      )}
      {!status && !error && <p role="status">Loading sessions…</p>}
      {status && (
        <p className="settings-note text-muted">
          Login profile by browser family <span className="mono">{status.profileRoot}/&lt;family&gt;</span>
        </p>
      )}

      {/* Picker browser agent (ADR 0005) */}
      {status && status.detected.length > 0 && (
        <div className="settings-row">
          <div className="settings-row-text">
            <div className="settings-row-title">Agent browser</div>
            <div className="settings-row-desc">
              Auto follows your system default. Choose a browser to use its own saved logins.
            </div>
          </div>
          <div className="settings-row-control">
            <div className="settings-rows browser-choices">
              <button
                type="button"
                className={`btn btn--sm ${binarySetting === "auto" ? "btn--primary" : "btn--ghost"}`}
                aria-pressed={binarySetting === "auto"}
                disabled={!!busy}
                onClick={() => void pickBrowser("auto")}
              >
                Auto (OS default){status.active && binarySetting === "auto" ? " ✓" : ""}
              </button>
              {status.detected.map((b) => (
                <button
                  key={b.path}
                  type="button"
                  className={`btn btn--sm ${binarySetting === b.path ? "btn--primary" : "btn--ghost"}`}
                  title={b.path}
                  aria-pressed={binarySetting === b.path}
                  disabled={!!busy}
                  onClick={() => void pickBrowser(b.path)}
                >
                  {b.name} {familyBadge(b.family)}
                  {b.active ? " ✓" : ""}
                </button>
              ))}
            </div>
          </div>
        </div>
      )}

      {status?.platforms.map((p) => (
        <div className="settings-row" key={p.platform.id}>
          <div className="settings-row-text">
            <div className="settings-row-title">
              {p.platform.name} {sessionState(p.status)}
              {pendingLogin === p.platform.id && <span className="text-muted mono">login window open</span>}
            </div>
            <div className="settings-row-desc">
              <span className="mono">{p.platform.baseUrl}</span>
              {p.status === "unknown" && p.detail ? " — Refresh or sign in to check this session." : ""}
            </div>
          </div>
          <div className="settings-row-control">
            {pendingLogin === p.platform.id ? (
              <button
                type="button"
                className="btn btn--primary btn--sm"
                disabled={!!busy}
                onClick={() => void doDone(p.platform.id)}
              >
                Done — I&apos;m logged in
              </button>
            ) : (
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                disabled={!!busy}
                title={`Open a login window for ${p.platform.name}; your credentials never reach the app`}
                onClick={() => void doLogin(p.platform.id)}
              >
                {p.status === "logged_in" ? "Re-login" : "Login"}
              </button>
            )}
            {p.status === "logged_in" && (
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                disabled={!!busy}
                title="Delete this platform's cookies from the app profile"
                onClick={() => void doLogout(p.platform.id)}
              >
                Logout
              </button>
            )}
          </div>
        </div>
      ))}

      {status && (
        <div className="settings-row">
          <div className="settings-row-text">
            <div className="settings-row-title">Headless agent browser</div>
            <div className="settings-row-desc">
              Run the agent browser without a visible window. Browser clicks and typing require approval
              except in Full Access mode.
            </div>
          </div>
          <div className="settings-row-control">
            <div className="settings-switch-group">
              <span className={`settings-switch-state ${headless ? "is-on" : "is-off"}`}>
                {headless ? "On" : "Off"}
              </span>
              <button
                type="button"
                role="switch"
                aria-checked={headless}
                className="settings-switch"
                disabled={!!busy}
                aria-label="Toggle headless agent browser"
                onClick={() => void toggleHeadless(!headless)}
              >
                <span className="settings-switch-track">
                  <span className="settings-switch-thumb" />
                </span>
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
