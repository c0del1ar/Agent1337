import { useEffect, useState } from "react";
import { ShieldIcon } from "../icons";
import { taskSetDetection, type TaskDTO } from "../../lib/wails";

export function DetectionTab({ task, onSaved }: { task: TaskDTO; onSaved: () => void }) {
  const [status, setStatus] = useState(task.detection ?? "");
  const [note, setNote] = useState(task.detectionNote ?? "");
  const [rule, setRule] = useState(task.detectionRule ?? "");
  const [saved, setSaved] = useState<string | null>(null);

  useEffect(() => {
    setStatus(task.detection ?? "");
    setNote(task.detectionNote ?? "");
    setRule(task.detectionRule ?? "");
  }, [task.id, task.detection, task.detectionNote, task.detectionRule]);

  const save = async () => {
    setSaved(null);
    try {
      await taskSetDetection(task.id, status, note, rule);
      setSaved("Saved.");
      onSaved();
    } catch (err) {
      setSaved(String(err));
    }
  };

  return (
    <div className="drawer-section">
      <div className="detection-hero">
        <span className={`detection-orb detection-orb--${status || "unrated"}`} aria-hidden="true">
          <ShieldIcon size={18} />
        </span>
        <div className="detection-hero-copy">
          <span className="drawer-kicker mono">Purple team · ATT&amp;CK coverage</span>
          <div className="detection-title">Did defenders notice this?</div>
          <p className="text-muted settings-note">
            Record whether the blue team detected this activity. Your answer feeds the ATT&amp;CK
            coverage matrix in the exported report.
          </p>
        </div>
        <span className={`pill detection-state detection-state--${status || "unrated"}`}>
          <span className="pill-dot" />
          {status === "detected"
            ? "detected"
            : status === "not_detected"
              ? "missed"
              : status === "unknown"
                ? "not sure"
                : "not rated"}
        </span>
      </div>

      <div className="drawer-panel detection-form">
        <div className="drawer-panel-head">
          <span className="section-label">Your assessment</span>
          <span className="drawer-rule" />
        </div>
        <label className="field">
          <span>Was it detected?</span>
          <select className="input" value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="">Not rated yet</option>
            <option value="detected">Yes — detected</option>
            <option value="not_detected">No — missed</option>
            <option value="unknown">Not sure</option>
          </select>
        </label>
        <label className="field">
          <span>Alert or rule name (optional)</span>
          <input
            className="input mono"
            placeholder="e.g. SIEM-RULE-4711, EDR alert xyz"
            value={rule}
            onChange={(e) => setRule(e.target.value)}
          />
        </label>
        <label className="field">
          <span>Notes (optional)</span>
          <textarea
            className="input"
            rows={3}
            placeholder="e.g. caught by a Sigma rule; alert closed as a false positive"
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
        </label>
        <div className="settings-actions">
          <button className="btn btn--primary" onClick={save}>
            Save assessment
          </button>
          {saved && <span className={saved === "Saved." ? "text-ok" : "text-error"}>{saved}</span>}
        </div>
      </div>
    </div>
  );
}
