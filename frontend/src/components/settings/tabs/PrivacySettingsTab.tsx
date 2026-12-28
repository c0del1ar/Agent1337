import { useState } from "react";
import { auditExport } from "../../../lib/wails";
import type { SettingsMessage } from "../types";

export function PrivacySettingsTab() {
  const [result, setResult] = useState<SettingsMessage>();
  const [busy, setBusy] = useState(false);
  async function exportLog() {
    setBusy(true);
    setResult(undefined);
    try {
      const path = await auditExport();
      if (path) setResult({ kind: "ok", msg: "Exported to " + path });
    } catch {
      setResult({
        kind: "error",
        msg: "Could not export the audit log. Choose a writable location and retry.",
      });
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="settings-section">
      <h2>Audit trail and data</h2>
      <p className="settings-note">
        Audit records are stored in the workspace audit folder. Export a JSONL copy for review. Check it for
        sensitive project details before sharing.
      </p>
      <div className="settings-actions">
        <button className="btn btn--ghost" onClick={exportLog} disabled={busy}>
          {busy ? "Exporting…" : "Export audit log (JSONL)"}
        </button>
        {result && (
          <span
            className={result.kind === "ok" ? "text-ok" : "text-error"}
            role={result.kind === "ok" ? "status" : "alert"}
          >
            {result.msg}
          </span>
        )}
      </div>
      <details className="settings-help">
        <summary>What stays on this device?</summary>
        <p>
          Settings and saved conversations live in the local workspace. Provider keys are encrypted
          separately. Protect the workspace, backups and any local fallback key file.
        </p>
        <p>
          Chat sends conversation context to the selected provider. Remote tools and connected services can
          receive the data needed for their requests.
        </p>
      </details>
    </section>
  );
}
