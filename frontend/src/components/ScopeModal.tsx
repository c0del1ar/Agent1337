import { useEffect, useState } from "react";
import { scopeGet, scopeSave, scopeTest, type ScopeEntry } from "../lib/wails";
import { XIcon } from "./icons";

export interface ScopeModalProps {
  open: boolean;
  reason?: string | null;
  onClose: () => void;
  onSaved: (entries: ScopeEntry[]) => void;
}

interface Row {
  cidr: string;
  id?: number;
  error?: string;
}

// Validasi CIDR sederhana di UI (backend tetap memvalidasi ulang).
function cidrError(value: string): string | undefined {
  const m = value.trim().match(/^(.+)\/(\d{1,3})$/);
  if (!m) return "Format harus CIDR, mis. 10.10.0.0/24";
  const prefix = Number(m[2]);
  const isV6 = m[1].includes(":");
  if (isV6 && (prefix < 0 || prefix > 128)) return "Prefix IPv6 0–128";
  if (!isV6 && (prefix < 0 || prefix > 32)) return "Prefix IPv4 0–32";
  const octets = m[1].split(".");
  if (!isV6) {
    if (octets.length !== 4 || octets.some((o) => !/^\d{1,3}$/.test(o) || Number(o) > 255)) {
      return "Alamat IPv4 tidak valid";
    }
  }
  return undefined;
}

function cidrSize(cidr: string): number {
  const prefix = Number(cidr.split("/")[1] ?? "32");
  return cidr.includes(":") ? 128 - prefix : 32 - prefix;
}

export function ScopeModal({ open, reason, onClose, onSaved }: ScopeModalProps) {
  const [rows, setRows] = useState<Row[]>([]);
  const [ack, setAck] = useState(false);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState<{ kind: "ok" | "error"; msg: string } | null>(null);
  const [testTarget, setTestTarget] = useState("");
  const [testResult, setTestResult] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    scopeGet()
      .then((entries) => setRows(entries.map((e) => ({ cidr: e.cidr, id: e.id }))))
      .catch(() => undefined);
    setStatus(null);
    setTestResult(null);
  }, [open]);

  if (!open) return null;

  const update = (idx: number, value: string) => {
    setRows((prev) =>
      prev.map((r, i) => (i === idx ? { ...r, cidr: value, error: cidrError(value) } : r)),
    );
  };

  const addRow = () => setRows((prev) => [...prev, { cidr: "" }]);

  const removeRow = (idx: number) => setRows((prev) => prev.filter((_, i) => i !== idx));

  const hasErrors = rows.some((r) => r.cidr.trim() === "" || cidrError(r.cidr));
  const wide = rows.some((r) => r.cidr.trim() && cidrSize(r.cidr) >= 16 && cidrSize(r.cidr) < 32);

  const save = async () => {
    setBusy(true);
    setStatus(null);
    try {
      const cidrs = rows.map((r) => r.cidr.trim()).filter(Boolean);
      const entries = await scopeSave(cidrs);
      onSaved(entries);
      setStatus({ kind: "ok", msg: `Scope saved (${entries.length} entries).` });
    } catch (err) {
      setStatus({ kind: "error", msg: String(err) });
    } finally {
      setBusy(false);
    }
  };

  const test = async () => {
    setTestResult(null);
    try {
      const res = await scopeTest(testTarget.trim());
      if (res.error) setTestResult(`Error: ${res.error}`);
      else if (res.inScope) setTestResult(`✓ ${testTarget} is inside ${res.match}`);
      else setTestResult(`✗ ${testTarget} is OUTSIDE the current scope`);
    } catch (err) {
      setTestResult(String(err));
    }
  };

  return (
    <div className="drawer-overlay" onClick={onClose}>
      <div className="settings-modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="Scan scope">
        <div className="drawer-head">
          <span className="drawer-name">Scan scope</span>
          <button className="icon-btn" onClick={onClose} aria-label="Close scope manager">
            <XIcon />
          </button>
        </div>
        <div className="drawer-body">
          <div className="drawer-section">
            {reason && <div className="banner banner--warn">{reason}</div>}
            <div className="section-label">Targets allowed to be scanned</div>
            {rows.length === 0 && (
              <p className="text-muted">
                Nothing allowed yet — deny-by-default: no scan can run until you add
                CIDR ranges you own.
              </p>
            )}
            {rows.map((r, i) => (
              <div key={i} className="scope-row">
                <input
                  className="input mono"
                  placeholder="10.10.0.0/24"
                  value={r.cidr}
                  onChange={(e) => update(i, e.target.value)}
                />
                <button
                  className="icon-btn"
                  onClick={() => removeRow(i)}
                  aria-label="Remove"
                >
                  <XIcon size={14} />
                </button>
                {r.cidr.trim() !== "" && cidrError(r.cidr) && (
                  <span className="text-error scope-row-err">{cidrError(r.cidr)}</span>
                )}
              </div>
            ))}
            <button className="btn btn--ghost" onClick={addRow}>
              + Add CIDR / IP
            </button>

            {wide && (
              <p className="text-warn settings-note">
                ⚠ Some ranges are very wide (/16 or larger). Double-check before
                saving.
              </p>
            )}

            <label className="check" style={{ marginTop: 8 }}>
              <input
                type="checkbox"
                checked={ack}
                onChange={(e) => setAck(e.target.checked)}
              />
              I confirm these ranges belong to my organization / I am authorized to
              test them
            </label>

            <div className="settings-actions" style={{ marginTop: 8 }}>
              <button
                className="btn btn--primary"
                onClick={save}
                disabled={busy || !ack || hasErrors}
              >
                {busy ? "Saving…" : "Save scope"}
              </button>
              {status && (
                <span className={status.kind === "ok" ? "text-ok" : "text-error"}>
                  {status.msg}
                </span>
              )}
            </div>

            <div className="section-label" style={{ marginTop: 16 }}>
              Test a target
            </div>
            <div className="field-row">
              <input
                className="input mono"
                placeholder="10.10.0.5"
                value={testTarget}
                onChange={(e) => setTestTarget(e.target.value)}
              />
              <button className="btn btn--ghost" onClick={test} disabled={!testTarget.trim()}>
                Test
              </button>
            </div>
            {testResult && (
              <p className={testResult.startsWith("✓") ? "text-ok" : "text-error"}>{testResult}</p>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
