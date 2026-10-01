/**
 * DevPanel — "direct mode" dev (PLAN/08 Phase 1): tombol menjalankan
 * discover_hosts tanpa chat, lewat jalur gateway→taskmgr produksi yang
 * sama. Hanya ada di build dev (import.meta.env.DEV); dihilangkan pada
 * build rilis.
 */

import { useState } from "react";
import { devRunTool, type GatewayResult } from "../../lib/wails";

interface Props {
  onSubmitted: (taskId?: string) => void;
}

export function DevPanel({ onSubmitted }: Props) {
  const [open, setOpen] = useState(false);
  const [targets, setTargets] = useState("127.0.0.1");
  const [method, setMethod] = useState("tcp");
  const [probePort, setProbePort] = useState("44345");
  const [timeoutMs, setTimeoutMs] = useState("500");
  const [concurrency, setConcurrency] = useState("64");
  const [result, setResult] = useState<GatewayResult | null>(null);
  const [busy, setBusy] = useState(false);

  if (!import.meta.env.DEV) return null;

  const run = async () => {
    setBusy(true);
    setResult(null);
    try {
      const res = await devRunTool("discover_hosts", {
        targets,
        method,
        probe_port: Number(probePort),
        timeout_ms: Number(timeoutMs),
        concurrency: Number(concurrency),
      });
      setResult(res);
      if (res.status === "ok") onSubmitted(res.taskId);
    } catch (err) {
      setResult({ status: "error", error: String(err) });
    } finally {
      setBusy(false);
    }
  };

  if (!open) {
    return (
      <div className="dev-panel">
        <button className="btn btn--ghost btn--wide" onClick={() => setOpen(true)}>
          ⚙ Dev: Run discover_hosts
        </button>
      </div>
    );
  }

  return (
    <div className="dev-panel">
      <div className="dev-panel-head">
        <span className="section-label">Dev — discover_hosts</span>
        <button className="icon-btn" onClick={() => setOpen(false)} aria-label="Close dev panel">
          ×
        </button>
      </div>
      <label className="field">
        <span>Targets (CIDR / IP, koma untuk banyak)</span>
        <textarea
          className="input mono"
          rows={2}
          value={targets}
          onChange={(e) => setTargets(e.target.value)}
        />
      </label>
      <div className="field-row">
        <label className="field">
          <span>Method</span>
          <select className="input" value={method} onChange={(e) => setMethod(e.target.value)}>
            <option value="icmp">icmp</option>
            <option value="tcp">tcp</option>
            <option value="udp">udp</option>
          </select>
        </label>
        <label className="field">
          <span>Probe port</span>
          <input
            className="input mono"
            type="number"
            value={probePort}
            onChange={(e) => setProbePort(e.target.value)}
          />
        </label>
      </div>
      <div className="field-row">
        <label className="field">
          <span>Timeout (ms)</span>
          <input
            className="input mono"
            type="number"
            value={timeoutMs}
            onChange={(e) => setTimeoutMs(e.target.value)}
          />
        </label>
        <label className="field">
          <span>Concurrency</span>
          <input
            className="input mono"
            type="number"
            value={concurrency}
            onChange={(e) => setConcurrency(e.target.value)}
          />
        </label>
      </div>
      <button className="btn btn--primary btn--wide" onClick={run} disabled={busy}>
        {busy ? "Submitting…" : "Run via gateway"}
      </button>
      {result && (
        <p className={`dev-result ${result.status === "ok" ? "text-ok" : "text-error"}`}>
          {result.status === "ok"
            ? `Task submitted: ${result.taskId}`
            : `Rejected: ${result.error}`}
        </p>
      )}
    </div>
  );
}
