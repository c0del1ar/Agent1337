/**
 * PlaybooksPanel — bagian Settings untuk playbook (PLAN/08 post-MVP):
 * rantai tool tersimpan yang dijalankan ulang lewat gateway yang sama
 * seperti panggilan model (validasi, mode, gate, audit).
 *
 * Editor memakai JSON textarea per langkah: param tool berbentuk objek
 * bebas (targets, ports, depth, ...) dan user playbook adalah user
 * teknis. Slot {{N}} di nilai string diganti "task:<id>" langkah ke-N
 * saat run — chaining antar-langkah lewat mekanisme gateway yang sudah
 * ada. Tool agent/MCP tidak tersedia di playbook v1.
 */

import { useEffect, useState } from "react";
import {
  playbookDelete,
  playbookList,
  playbookRun,
  playbookSave,
  toolList,
  type Playbook,
  type PlaybookStep,
  type ToolInfo,
} from "../lib/wails";
import { useChatStore } from "../stores/chatStore";
import { PlaybookGraph } from "./PlaybookGraph";

interface Notice {
  kind: "ok" | "error";
  msg: string;
}

const emptyStep = (): PlaybookStep => ({ tool: "", params: {} });

export function PlaybooksPanel() {
  const activeConvId = useChatStore((s) => s.activeConvId);
  const activeProjectId = useChatStore((s) => {
    if (!s.activeConvId) return "";
    return s.conversations.find((c) => c.id === s.activeConvId)?.workspaceId ?? "";
  });
  const [playbooks, setPlaybooks] = useState<Playbook[]>([]);
  const [tools, setTools] = useState<ToolInfo[]>([]);
  const [editing, setEditing] = useState<Playbook | null>(null);
  /** Graph (drag-drop) vs Steps (form) editor view. */
  const [graphView, setGraphView] = useState(true);
  /** Param JSON mentah per langkah (index) saat editing. */
  const [stepParams, setStepParams] = useState<string[]>([]);
  const [notice, setNotice] = useState<Notice | null>(null);
  const [busy, setBusy] = useState(false);
  const [runningId, setRunningId] = useState<string | null>(null);

  useEffect(() => {
    playbookList().then(setPlaybooks);
    toolList().then(setTools);
  }, []);

  const reload = () => {
    playbookList().then(setPlaybooks);
  };

  const runInCurrentChat = async (pb: Playbook) => {
    if (!activeConvId) {
      setNotice({
        kind: "error",
        msg: "No active conversation. Please open or create a chat from the workspace first.",
      });
      return;
    }
    if (!activeProjectId) {
      setNotice({
        kind: "error",
        msg: "Playbooks run inside a project. Open a project chat to launch this playbook.",
      });
      return;
    }
    setRunningId(pb.id);
    setNotice(null);
    try {
      await playbookRun(pb.id, activeProjectId, activeConvId);
      setNotice({ kind: "ok", msg: `Launched playbook "${pb.name}" in active chat!` });
    } catch (err) {
      setNotice({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setRunningId(null);
    }
  };

  const startNew = () => {
    const first = tools[0];
    setEditing({
      id: "",
      name: "",
      description: "",
      steps: [{ tool: first?.name ?? "", params: {} }],
      createdAt: 0,
    });
    setStepParams(["{}"]);
    setNotice(null);
  };

  const startEdit = (pb: Playbook) => {
    setEditing({ ...pb, steps: pb.steps.map((s) => ({ ...s })) });
    setStepParams(pb.steps.map((s) => JSON.stringify(s.params ?? {}, null, 2)));
    setNotice(null);
  };

  const patchStep = (i: number, p: Partial<PlaybookStep>) => {
    setEditing((e) =>
      e ? { ...e, steps: e.steps.map((s, j) => (j === i ? { ...s, ...p } : s)) } : e,
    );
  };

  const save = async () => {
    if (!editing) return;
    setBusy(true);
    setNotice(null);
    try {
      const steps: PlaybookStep[] = editing.steps.map((s, i) => {
        let params: Record<string, unknown> = {};
        const raw = (stepParams[i] ?? "").trim();
        if (raw) {
          const parsed = JSON.parse(raw); // error → catch di bawah
          if (typeof parsed !== "object" || Array.isArray(parsed) || parsed === null) {
            throw new Error(`Step ${i + 1}: params must be a JSON object`);
          }
          params = parsed as Record<string, unknown>;
        }
        return { ...s, params };
      });
      const saved = await playbookSave({ ...editing, steps });
      setEditing(null);
      reload();
      setNotice({ kind: "ok", msg: `Saved "${saved.name}" (${saved.steps.length} steps).` });
    } catch (err) {
      setNotice({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setBusy(false);
    }
  };

  const del = async (pb: Playbook) => {
    if (!confirm(`Delete playbook "${pb.name}"?`)) return;
    try {
      await playbookDelete(pb.id);
      reload();
    } catch (err) {
      setNotice({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    }
  };

  return (
    <div>
      <p className="text-muted settings-note" style={{ marginTop: 4, lineHeight: 1.5 }}>
        Playbooks are saved tool chains you can re-run in any project or directly in active chats.
        Steps execute through the same security gateway as agent tool calls — validation, modes, approval gates and audit all apply.
        Use <span className="mono">{"{{N}}"}</span> in a string parameter to chain from step N&apos;s results (e.g. <span className="mono">{"task:{{1}}"}</span> as targets).
      </p>

      {notice && (
        <div
          className={`banner ${notice.kind === "ok" ? "banner--ok" : "banner--error"}`}
          style={{ margin: "var(--space-2) 0" }}
        >
          {notice.msg}
        </div>
      )}

      {!editing && (
        <div className="settings-actions" style={{ marginBottom: 12, marginTop: 8 }}>
          <button className="btn btn--ghost" onClick={startNew} disabled={tools.length === 0}>
            + New playbook
          </button>
        </div>
      )}

      {!editing && (
        <div className="pb-cards-list">
          {playbooks.map((pb) => (
            <div key={pb.id} className="pb-card">
              <div className="pb-card-top">
                <div className="pb-card-title-group">
                  <span className="pb-card-title">{pb.name}</span>
                  <span className="pb-card-badge mono">{pb.steps.length} step{pb.steps.length === 1 ? "" : "s"}</span>
                </div>
                <div className="pb-card-actions">
                  <button
                    type="button"
                    className="btn btn--primary zcode-btn-sm"
                    onClick={() => runInCurrentChat(pb)}
                    disabled={runningId === pb.id || !activeConvId || !activeProjectId}
                    title={
                      !activeConvId
                        ? "Select or start a chat first"
                        : !activeProjectId
                          ? "Open a project chat — Playbook Runs require a project"
                          : "Run playbook in current project chat"
                    }
                  >
                    {runningId === pb.id ? "Launching…" : "Run in chat"}
                  </button>
                  <button
                    type="button"
                    className="btn btn--ghost zcode-btn-sm"
                    onClick={() => startEdit(pb)}
                  >
                    Edit
                  </button>
                  <button
                    type="button"
                    className="btn btn--ghost zcode-btn-sm"
                    onClick={() => void del(pb)}
                  >
                    Delete
                  </button>
                </div>
              </div>

              {pb.description && <div className="pb-card-desc">{pb.description}</div>}

              <div className="pb-flow-row" aria-label="Tool execution sequence">
                {pb.steps.map((s, idx) => (
                  <span key={idx} className="pb-flow-step">
                    <span className="pb-tool-chip mono">{s.tool || "unspecified"}</span>
                    {idx < pb.steps.length - 1 && <span className="pb-flow-arrow" aria-hidden="true">➔</span>}
                  </span>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}

      {!editing && playbooks.length === 0 && (
        <p className="text-muted settings-note">No playbooks configured yet. Click &quot;+ New playbook&quot; above to create one.</p>
      )}

      {editing && (
        <div
          style={{
            border: "1px solid var(--border-subtle)",
            borderRadius: 6,
            padding: "8px 10px",
            display: "flex",
            flexDirection: "column",
            gap: 6,
          }}
        >
          <div className="field-row">
            <label className="field">
              <span>Name</span>
              <input
                className="input mono"
                value={editing.name}
                onChange={(e) => setEditing({ ...editing, name: e.target.value })}
                placeholder="Web recon"
              />
            </label>
            <label className="field">
              <span>Description</span>
              <input
                className="input mono"
                value={editing.description ?? ""}
                onChange={(e) => setEditing({ ...editing, description: e.target.value })}
                placeholder="What this chain is for"
              />
            </label>
          </div>

          <div className="pb-view-toggle" role="tablist" aria-label="Editor view">
            <button
              type="button"
              className={"btn btn--ghost btn--sm" + (graphView ? " is-selected" : "")}
              aria-selected={graphView}
              onClick={() => setGraphView(true)}
            >
              Graph
            </button>
            <button
              type="button"
              className={"btn btn--ghost btn--sm" + (!graphView ? " is-selected" : "")}
              aria-selected={!graphView}
              onClick={() => setGraphView(false)}
            >
              Steps
            </button>
          </div>

          {graphView && (
            <PlaybookGraph
              steps={editing.steps}
              tools={tools}
              stepParams={stepParams}
              onChange={(steps) => setEditing((e) => (e ? { ...e, steps } : e))}
              onParamsChange={(i, json) =>
                setStepParams((p) => p.map((v, j) => (j === i ? json : v)))
              }
              onAddStep={() => {
                setEditing((e) => (e ? { ...e, steps: [...e.steps, emptyStep()] } : e));
                setStepParams((p) => [...p, "{}"]);
              }}
              onRemoveStep={(i) => {
                setEditing((e) =>
                  e ? { ...e, steps: e.steps.filter((_, j) => j !== i) } : e,
                );
                setStepParams((p) => p.filter((_, j) => j !== i));
              }}
            />
          )}

          {!graphView && (
          <div className="pb-steps-form">
          {editing.steps.map((s, i) => (
            <div key={i} style={{ display: "flex", flexDirection: "column", gap: 4 }}>
              <div className="field-row" style={{ alignItems: "flex-end" }}>
                <label className="field">
                  <span>Step {i + 1} — tool</span>
                  <select
                    className="input mono"
                    value={s.tool}
                    onChange={(e) => patchStep(i, { tool: e.target.value })}
                  >
                    {tools.map((t) => (
                      <option key={t.name} value={t.name}>
                        {t.name} ({t.kind})
                      </option>
                    ))}
                  </select>
                </label>
                <button
                  className="btn btn--ghost"
                  style={{ fontSize: "var(--text-xs)" }}
                  onClick={() => {
                    setEditing((e) =>
                      e ? { ...e, steps: e.steps.filter((_, j) => j !== i) } : e,
                    );
                    setStepParams((p) => p.filter((_, j) => j !== i));
                  }}
                  disabled={editing.steps.length <= 1}
                >
                  Remove
                </button>
              </div>
              <label className="field">
                <span>
                  Parameters (JSON object;{" "}
                  <span className="mono">{"{{N}}"}</span> = task of step N)
                </span>
                <textarea
                  className="input mono"
                  rows={3}
                  value={stepParams[i] ?? "{}"}
                  onChange={(e) => setStepParams((p) => p.map((v, j) => (j === i ? e.target.value : v)))}
                  spellCheck={false}
                  placeholder={'{\n  "targets": "10.0.0.0/24"\n}'}
                />
              </label>
            </div>
          ))}

          </div>
          )}
          <div className="settings-actions">
            <button
              className="btn btn--ghost"
              onClick={() => {
                setEditing((e) => (e ? { ...e, steps: [...e.steps, emptyStep()] } : e));
                setStepParams((p) => [...p, "{}"]);
              }}
            >
              + Add step
            </button>
            <button className="btn btn--primary" onClick={() => void save()} disabled={busy}>
              {busy ? "Saving…" : "Save playbook"}
            </button>
            <button className="btn btn--ghost" onClick={() => setEditing(null)}>
              Cancel
            </button>
          </div>
        </div>
      )}

      {notice && (
        <p className={notice.kind === "ok" ? "text-ok" : "text-error"}>{notice.msg}</p>
      )}
    </div>
  );
}
