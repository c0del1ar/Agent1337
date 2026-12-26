import { useEffect, useRef, useState } from "react";
import { FolderIcon } from "../icons";
import {
  artifactHex,
  artifactPreview,
  taskArtifacts,
  taskExportReport,
  workspaceOpen,
  type ArtifactInfo,
  type HexDump,
} from "../../lib/wails";

// HexPreview — viewer ringan artifact biner (M-A): metadata (size, sha256)
// + dump hex/ascii 512 byte pertama. Read-only.
function HexPreview({ dump, onOpen }: { dump: HexDump | null; onOpen: () => void }) {
  if (!dump) {
    return (
      <button className="btn btn--ghost hex-open" onClick={onOpen}>
        Hex view
      </button>
    );
  }
  return (
    <div className="hex-viewer mono">
      <div className="hex-meta">
        <span className="hex-filename">{dump.filename}</span>
        <span>{dump.size.toLocaleString()} bytes</span>
        <span title={dump.sha256}>sha256 {dump.sha256.slice(0, 16)}…</span>
      </div>
      <div className="hex-rows">
        {dump.rows.map((r) => (
          <div key={r.offset} className="hex-row">
            <span className="hex-off">{r.offset.toString(16).padStart(8, "0")}</span>
            <span className="hex-bytes">{r.hex}</span>
            <span className="hex-ascii">{r.ascii}</span>
          </div>
        ))}
        {dump.rows.length === 0 && <p className="text-muted">Empty file.</p>}
      </div>
      <div className="hex-foot">
        <span className="hex-foot-meta mono">offset · bytes · ascii</span>
        <button className="btn btn--ghost" onClick={onOpen}>
          Close
        </button>
      </div>
    </div>
  );
}

export function FilesTab({
  taskId,
  onOpenWorkbench,
}: {
  taskId: string;
  onOpenWorkbench?: (artifactId?: string) => void;
}) {
  const [files, setFiles] = useState<ArtifactInfo[]>([]);
  const [exportMsg, setExportMsg] = useState<string | null>(null);
  const [preview, setPreview] = useState<{ name: string; dataUrl: string } | null>(null);
  const [hex, setHex] = useState<HexDump | null>(null);
  const previewReq = useRef(0);
  const hexReq = useRef(0);

  const openPng = async (f: ArtifactInfo) => {
    if (preview?.name === f.name) {
      previewReq.current++;
      setPreview(null);
      return;
    }
    const req = ++previewReq.current;
    try {
      const dataUrl = await artifactPreview(f.path);
      if (req !== previewReq.current) return;
      setPreview({ name: f.name, dataUrl });
    } catch {
      if (req === previewReq.current) setPreview(null);
    }
  };

  // Hex viewer (M-A): buka/tutup dump untuk artifact biner.
  const openHex = async (f: ArtifactInfo) => {
    if (hex?.path === f.path) {
      hexReq.current++;
      setHex(null);
      return;
    }
    const req = ++hexReq.current;
    try {
      const dump = await artifactHex(f.path, 0, 512);
      if (req !== hexReq.current) return;
      setHex(dump);
    } catch {
      if (req === hexReq.current) setHex(null);
    }
  };

  useEffect(() => {
    let cancelled = false;
    taskArtifacts(taskId)
      .then((f) => {
        if (!cancelled) setFiles(f);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [taskId]);

  const fmtSize = (n: number) => {
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
    return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  };

  const exportReport = async () => {
    try {
      const path = await taskExportReport(taskId);
      if (path) setExportMsg(`Report exported: ${path}`);
    } catch (err) {
      setExportMsg(String(err));
    }
  };

  return (
    <div className="drawer-section drawer-section--files">
      <div className="drawer-panel">
        <div className="drawer-panel-head">
          <span className="section-label">Saved files</span>
          <span className="drawer-rule" />
          <span className="drawer-block-meta mono">
            {files.length} file{files.length === 1 ? "" : "s"}
          </span>
        </div>
        <div className="results-toolbar">
          <span className="drawer-kicker mono">
            <FolderIcon size={12} />
            from this run
          </span>
          <div className="spacer" />
          <button
            className="btn btn--ghost"
            onClick={exportReport}
            title="Create a standalone HTML report you can share"
          >
            Export HTML report
          </button>
          {exportMsg && <span className="text-muted settings-note">{exportMsg}</span>}
        </div>
        <div className="artifact-list">
          {files.map((f) => (
            <div key={f.id} className="file-row-wrap">
              <div className="file-row">
                <span className={`artifact-glyph artifact-glyph--${f.kind}`} aria-hidden="true">
                  <FolderIcon size={14} />
                </span>
                <div
                  className={"file-meta" + (f.name.endsWith(".png") ? " file-clickable" : "")}
                  onClick={() => f.name.endsWith(".png") && void openPng(f)}
                  title={f.name.endsWith(".png") ? "Click to preview this image" : undefined}
                >
                  <span className="file-name mono">{f.name}</span>
                  <span className="file-sub text-muted">
                    <span className="artifact-kind mono">{f.kind}</span>
                    {fmtSize(f.sizeBytes)}
                    {f.entries && f.kind !== "image"
                      ? ` · ${f.entries.toLocaleString()} entries`
                      : f.kind === "image" && f.entries
                        ? ` · ${f.entries.toLocaleString()} files`
                        : ""}
                  </span>
                </div>
                <div className="artifact-actions">
                  {f.name.endsWith(".png") && (
                    <button
                      className="btn btn--ghost"
                      onClick={() => void openPng(f)}
                      title={preview?.name === f.name ? "Close preview" : "Preview image"}
                    >
                      {preview?.name === f.name ? "Hide" : "Preview"}
                    </button>
                  )}
                  {onOpenWorkbench && (
                    <button
                      className="btn btn--ghost"
                      onClick={() => onOpenWorkbench(f.id)}
                      title="Open this artifact with project provenance in Workbench"
                      aria-label={`Open artifact ${f.name} in Workbench`}
                    >
                      Workbench
                    </button>
                  )}
                  <button
                    className="btn btn--ghost"
                    onClick={() => workspaceOpen(f.path).catch(() => undefined)}
                    title="Open the folder containing this file"
                  >
                    Show in folder
                  </button>
                </div>
              </div>
              {preview?.name === f.name && (
                <div className="artifact-preview-frame">
                  <div className="artifact-preview-head mono">
                    <span>{f.name}</span>
                    <span>{fmtSize(f.sizeBytes)}</span>
                  </div>
                  <img className="png-preview" src={preview.dataUrl} alt={`Preview ${f.name}`} />
                </div>
              )}
              {f.kind === "binary" && (
                <HexPreview
                  dump={hex && hex.path === f.path ? hex : null}
                  onOpen={() => void openHex(f)}
                />
              )}
            </div>
          ))}
        </div>
        {files.length === 0 && (
          <div className="drawer-empty-state">
            <span className="drawer-empty-icon" aria-hidden="true">
              <FolderIcon size={18} />
            </span>
            <p className="text-muted">
              <strong>No saved files yet.</strong>
              <br />
              Reports, screenshots, and exports appear here when the task finishes writing them.
            </p>
          </div>
        )}
      </div>
    </div>
  );
}
