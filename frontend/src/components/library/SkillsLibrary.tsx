import { useCallback, useEffect, useRef, useState } from "react";
import { skillsList, skillsOpenFolder, skillsToggle, type SkillInfo } from "../../lib/wails";

export function SkillsLibrary() {
  const [items, setItems] = useState<SkillInfo[]>();
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const revision = useRef(0);

  const load = useCallback(async () => {
    const request = ++revision.current;
    setLoading(true);
    setError("");
    try {
      const list = await skillsList();
      if (request === revision.current) setItems(list);
    } catch {
      if (request === revision.current)
        setError("Could not load skills. Check workspace access and refresh.");
    } finally {
      if (request === revision.current) setLoading(false);
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  async function toggle(skill: SkillInfo) {
    setBusy(true);
    setError("");
    try {
      setItems(await skillsToggle(skill.name, !skill.enabled));
    } catch {
      setError("Could not update this skill. Check workspace permissions and retry.");
    } finally {
      setBusy(false);
    }
  }

  async function reveal(path = "") {
    setError("");
    try {
      await skillsOpenFolder(path);
    } catch {
      setError("Could not open the folder. Check that it exists and try again.");
    }
  }

  return (
    <section className="library-skills" aria-label="Skills catalog">
      <div className="integrations-section-head">
        <div>
          <h3 className="integrations-title">Workspace and project skills</h3>
          <p className="integrations-sub">
            Enabled skills are available to the agent on demand. Usage reflects recent audit records.
          </p>
        </div>
        <div className="integration-row-actions">
          <button className="btn btn--ghost btn--sm" disabled={busy || loading} onClick={load}>
            Refresh skills
          </button>
          <button className="btn btn--ghost btn--sm" onClick={() => reveal()}>
            Open .skills folder
          </button>
        </div>
      </div>
      {loading && <p role="status">Loading skills…</p>}
      {error && (
        <p role="alert" className="text-error">
          {error}
        </p>
      )}
      {!loading && items?.length === 0 && (
        <p>
          No skills found. Add <code>.skills/&lt;name&gt;/SKILL.md</code> in your workspace or project and
          refresh.
        </p>
      )}
      <ul className="integration-list">
        {items?.map((skill) => (
          <li key={skill.name} className="integration-row">
            <div className="integration-row-main">
              <div className="integration-row-title-line">
                <strong>{skill.name}</strong>
                <span>{skill.source}</span>
                <span>
                  Loaded {skill.loadCount} {skill.loadCount === 1 ? "time" : "times"}
                </span>
              </div>
              <p className="integrations-sub">{skill.description || "No description."}</p>
            </div>
            <div className="integration-row-actions">
              <button
                className="btn btn--ghost btn--sm"
                aria-label={`Reveal ${skill.name} folder`}
                onClick={() => reveal(skill.path)}
              >
                Reveal
              </button>
              <span>{skill.enabled ? "Enabled" : "Disabled"}</span>
              <button
                type="button"
                role="switch"
                className="settings-switch"
                aria-checked={skill.enabled}
                aria-label={`Toggle skill ${skill.name}`}
                disabled={busy || loading}
                onClick={() => toggle(skill)}
              >
                <span className="settings-switch-track">
                  <span className="settings-switch-thumb" />
                </span>
              </button>
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}
