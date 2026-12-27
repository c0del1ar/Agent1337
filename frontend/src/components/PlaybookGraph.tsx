import { useMemo, useRef, useState } from "react";
import { XIcon } from "./icons";
import type { PlaybookStep } from "../lib/wails";
import type { ToolInfo } from "../lib/wails";

/**
 * PlaybookGraph — editor visual untuk playbook (issue: "drag and drop
 * dengan kabel"). Eksekusi playbook TETAP berurutan, jadi graph ini
 * jujur pada modelnya: node tersusun sebagai rantai kiri→kanan (wrap
 * per baris), kabel solid = alur eksekusi, kabel putus-putus = referensi
 * data {{N}} di params (N 1-based, sama dengan runner di backend).
 *
 * Interaksi newbie-friendly:
 *   - drag tool dari palette ke kanvas (atau klik) = tambah step di akhir;
 *   - drag node ke depan/belakang node lain = reorder;
 *   - klik node = panel params di kanan;
 *   - ✕ pada node = hapus.
 *
 * Semua perubahan mengalir lewat onChange(steps) — panel induk yang
 * memiliki state (pola single-source-of-truth yang sama dengan Steps view).
 */

// Geometri layout — analitik (tanpa pengukuran DOM) supaya kabel dan
// hit-test drop selalu konsisten.
export const NODE_W = 176;
export const NODE_H = 64;
const COL_GAP = 72;
const ROW_GAP = 56;
const PER_ROW = 4;
const PALETTE_W = 170;
const SIDE_W = 280;

export interface Cable {
  from: number; // index 0-based
  to: number;
  kind: "flow" | "data";
}

/** {{N}} (1-based) → kabel data dari step N-1 ke step i. */
export function computeCables(steps: PlaybookStep[]): Cable[] {
  const out: Cable[] = [];
  for (let i = 0; i + 1 < steps.length; i++) {
    out.push({ from: i, to: i + 1, kind: "flow" });
  }
  steps.forEach((s, i) => {
    const text = JSON.stringify(s.params ?? {});
    for (const m of text.matchAll(/\{\{(\d+)\}\}/g)) {
      const n = Number(m[1]);
      const from = n - 1; // 1-based → 0-based
      if (from >= 0 && from < i && i - from > 1) {
        // Referensi ke tetangga langsung sudah digambar kabel flow —
        // jangan digambar dua kali.
        out.push({ from, to: i, kind: "data" });
      }
    }
  });
  return out;
}

export function nodeRect(i: number): { x: number; y: number } {
  const col = i % PER_ROW;
  const row = Math.floor(i / PER_ROW);
  return { x: col * (NODE_W + COL_GAP), y: row * (NODE_H + ROW_GAP) };
}

function canvasSize(count: number): { w: number; h: number } {
  const rows = Math.max(1, Math.ceil(count / PER_ROW));
  const cols = Math.min(count, PER_ROW);
  return {
    w: cols * NODE_W + (cols - 1) * COL_GAP + 24,
    h: rows * NODE_H + (rows - 1) * ROW_GAP + 24,
  };
}

function bezier(a: { x: number; y: number }, b: { x: number; y: number }): string {
  const dx = Math.max(32, Math.abs(b.x - a.x) / 2);
  return `M ${a.x} ${a.y} C ${a.x + dx} ${a.y}, ${b.x - dx} ${b.y}, ${b.x} ${b.y}`;
}

/** Path kabel antar dua node (analitik dari layout). */
export function cablePath(c: Cable): string {
  const a = nodeRect(c.from);
  const b = nodeRect(c.to);
  if (c.kind === "flow") {
    // Sambungan kanan→kali kiri; bila wrap baris, turun dulu dari bawah.
    if (b.x > a.x) {
      return bezier(
        { x: a.x + NODE_W, y: a.y + NODE_H / 2 },
        { x: b.x, y: b.y + NODE_H / 2 },
      );
    }
    return bezier(
      { x: a.x + NODE_W / 2, y: a.y + NODE_H },
      { x: b.x + NODE_W / 2, y: b.y },
    );
  }
  // Kabel data: dari bawah node sumber ke atas node target (bukan
  // tetangga flow, jadi jalurnya beda dan tidak menimpa).
  return bezier(
    { x: a.x + NODE_W / 2, y: a.y + NODE_H },
    { x: b.x + NODE_W / 2, y: b.y },
  );
}

export interface PlaybookGraphProps {
  steps: PlaybookStep[];
  tools: ToolInfo[];
  stepParams: string[];
  onChange: (steps: PlaybookStep[]) => void;
  onParamsChange: (index: number, json: string) => void;
  onAddStep: () => void;
  onRemoveStep: (index: number) => void;
}

export function PlaybookGraph({
  steps,
  tools,
  stepParams,
  onChange,
  onParamsChange,
  onAddStep,
  onRemoveStep,
}: PlaybookGraphProps) {
  const [selected, setSelected] = useState<number | null>(null);
  const [dragIndex, setDragIndex] = useState<number | null>(null);
  const [dropHint, setDropHint] = useState<number | null>(null);
  const canvasRef = useRef<HTMLDivElement | null>(null);

  const cables = useMemo(() => computeCables(steps), [steps]);
  const size = canvasSize(steps.length);
  const selectedTool = selected !== null ? tools.find((t) => t.name === steps[selected]?.tool) : null;

  // Drop target: node yang pusatnya terdekat ke pointer (selain yang
  // digeser). Separuh kiri = sisip sebelum, kanan = sesudah.
  const dropIndexFor = (clientX: number, clientY: number, moved: number): number | null => {
    const base = canvasRef.current?.getBoundingClientRect();
    if (!base) return null;
    let best = -1;
    let bestD = Infinity;
    for (let i = 0; i < steps.length; i++) {
      if (i === moved) continue;
      const r = nodeRect(i);
      const cx = base.left + r.x + NODE_W / 2;
      const cy = base.top + r.y + NODE_H / 2;
      const d = (cx - clientX) ** 2 + (cy - clientY) ** 2;
      if (d < bestD) {
        bestD = d;
        best = i;
      }
    }
    if (best < 0 || bestD > 240 * 240) return null;
    const r = nodeRect(best);
    const cx = base.left + r.x + NODE_W / 2;
    return clientX < cx ? best : best + 1;
  };

  const reorder = (from: number, insertAt: number) => {
    if (insertAt === from || insertAt === from + 1) return;
    const next = steps.slice();
    const [moved] = next.splice(from, 1);
    const at = insertAt > from ? insertAt - 1 : insertAt;
    next.splice(at, 0, moved);
    onChange(next);
    if (selected === from) setSelected(at);
    else if (selected !== null) {
      // Index lain bergeser mengikuti splice.
      if (from < selected && selected <= at) setSelected(selected - 1);
      else if (at <= selected && selected < from) setSelected(selected + 1);
    }
  };

  return (
    <div className="pb-graph" data-testid="playbook-graph">
      <aside className="pb-graph-palette" aria-label="Tool palette">
        <div className="model-menu-title">Tools</div>
        <p className="pb-graph-hint">Drag to the canvas, or click to append.</p>
        <div className="pb-graph-palette-list">
          {tools.map((t) => (
            <button
              key={t.name}
              type="button"
              className="pb-palette-item mono"
              draggable
              title={t.description}
              onDragStart={(e) => {
                e.dataTransfer.setData("text/pb-tool", t.name);
                e.dataTransfer.effectAllowed = "copy";
              }}
              onClick={() => {
                onChange([...steps, { tool: t.name, params: {} }]);
                onParamsChange(steps.length, "{}");
              }}
            >
              {t.name}
            </button>
          ))}
        </div>
      </aside>

      <div
        ref={canvasRef}
        className="pb-graph-canvas"
        style={{ minWidth: size.w + SIDE_W, minHeight: Math.max(size.h, 180) }}
        onDragOver={(e) => {
          if (e.dataTransfer.types.includes("text/pb-tool")) e.preventDefault();
        }}
        onDrop={(e) => {
          const name = e.dataTransfer.getData("text/pb-tool");
          if (!name) return;
          e.preventDefault();
          onChange([...steps, { tool: name, params: {} }]);
          onParamsChange(steps.length, "{}");
        }}
        onPointerMove={(e) => {
          if (dragIndex === null) return;
          const at = dropIndexFor(e.clientX, e.clientY, dragIndex);
          setDropHint(at);
        }}
        onPointerUp={(e) => {
          if (dragIndex === null) return;
          const at = dropIndexFor(e.clientX, e.clientY, dragIndex);
          setDragIndex(null);
          setDropHint(null);
          if (at !== null) reorder(dragIndex, at);
        }}
      >
        <svg className="pb-graph-cables" width={size.w} height={size.h}>
          <defs>
            <marker id="pb-arrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto">
              <path d="M0,0 L8,4 L0,8 z" className="pb-cable-arrow" />
            </marker>
          </defs>
          {cables.map((c, i) => (
            <path
              key={`${c.kind}-${c.from}-${c.to}-${i}`}
              d={cablePath(c)}
              className={c.kind === "flow" ? "pb-cable" : "pb-cable pb-cable--data"}
              markerEnd="url(#pb-arrow)"
            />
          ))}
          {dropHint !== null && (
            <line
              x1={dropHint === 0 ? 4 : nodeRect(Math.min(dropHint, steps.length - 1)).x + (dropHint >= steps.length ? NODE_W : 0) - 6}
              y1={4}
              x2={dropHint === 0 ? 4 : nodeRect(Math.min(dropHint, steps.length - 1)).x + (dropHint >= steps.length ? NODE_W : 0) - 6}
              y2={size.h}
              className="pb-drop-hint"
            />
          )}
        </svg>
        {steps.map((s, i) => {
          const r = nodeRect(i);
          return (
            <div
              key={i}
              className={
                "pb-node" +
                (selected === i ? " is-selected" : "") +
                (dragIndex === i ? " is-dragging" : "")
              }
              style={{ left: r.x, top: r.y, width: NODE_W, minHeight: NODE_H }}
              onPointerDown={(e) => {
                // Drag dari header saja — klik body untuk edit.
                if ((e.target as HTMLElement).closest("button, textarea, select")) return;
                setDragIndex(i);
              }}
            >
              <div className="pb-node-head" title="Drag to reorder">
                <span className="pb-node-num mono">{i + 1}</span>
                <button
                  type="button"
                  className="icon-btn pb-node-remove"
                  aria-label={`Remove step ${i + 1}`}
                  disabled={steps.length <= 1}
                  onClick={() => {
                    onRemoveStep(i);
                    if (selected === i) setSelected(null);
                  }}
                >
                  <XIcon size={11} />
                </button>
              </div>
              <button
                type="button"
                className="pb-node-tool mono"
                onClick={() => setSelected(selected === i ? null : i)}
                title="Click to edit parameters"
              >
                {s.tool || "unspecified"}
              </button>
            </div>
          );
        })}
        {steps.length === 0 && (
          <p className="pb-graph-hint pb-graph-empty">Drag a tool here to start the chain.</p>
        )}
      </div>

      {selected !== null && steps[selected] && (
        <aside className="pb-graph-side" aria-label={`Parameters for step ${selected + 1}`}>
          <div className="model-menu-title">Step {selected + 1}</div>
          <label className="field">
            <span>Tool</span>
            <select
              className="input mono"
              value={steps[selected].tool}
              onChange={(e) => {
                const next = steps.slice();
                next[selected] = { ...next[selected], tool: e.target.value, params: {} };
                onChange(next);
                onParamsChange(selected, "{}");
              }}
            >
              {tools.map((t) => (
                <option key={t.name} value={t.name}>
                  {t.name}
                </option>
              ))}
            </select>
          </label>
          <label className="field">
            <span>
              Parameters (JSON; <span className="mono">{"{{N}}"}</span> = output of step N)
            </span>
            <textarea
              className="input mono"
              rows={8}
              value={stepParams[selected] ?? "{}"}
              spellCheck={false}
              onChange={(e) => onParamsChange(selected, e.target.value)}
            />
          </label>
          {selectedTool && (
            <p className="pb-graph-hint">{selectedTool.description}</p>
          )}
        </aside>
      )}
    </div>
  );
}
