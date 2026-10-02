import { useMemo, useState } from "react";
import {
  devRunTool,
  toolList,
  type GatewayResult,
  type ToolInfo,
  type ToolParam,
} from "../../lib/wails";

/**
 * DevPanel — "direct mode" dev (PLAN/08 Phase 1, digeneralisasi): form
 * digenerate dari ToolList() sehingga tool apa pun bisa dijalankan tanpa
 * chat, memakai jalur gateway→taskmgr produksi yang sama. Hanya ada di
 * build dev (import.meta.env.DEV); dihilangkan pada build rilis.
 */

interface Props {
  onSubmitted: (taskId?: string) => void;
}

type FieldValue = string | number | boolean | undefined;

function defaultFor(p: ToolParam): FieldValue {
  if (p.default === undefined || p.default === null) return "";
  if (p.type === "int") return Number(p.default);
  if (p.type === "bool") return Boolean(p.default);
  return String(p.default);
}

function fieldName(tool: string, param: string): string {
  return `${tool}.${param}`;
}

export function DevPanel({ onSubmitted }: Props) {
  const [open, setOpen] = useState(false);
  const [tools, setTools] = useState<ToolInfo[] | null>(null);
  const [selected, setSelected] = useState<string>("");
  const [values, setValues] = useState<Record<string, FieldValue>>({});
  const [result, setResult] = useState<GatewayResult | null>(null);
  const [busy, setBusy] = useState(false);

  if (!import.meta.env.DEV) return null;

  const loadTools = () => {
    toolList()
      .then((list) => {
        // Scanner saja untuk direct-run; utility sync punya jalur sendiri nanti.
        const scanners = list.filter((t) => t.kind === "scanner");
        setTools(scanners);
        if (scanners.length > 0 && !selected) {
          setSelected(scanners[0].name);
          initValues(scanners[0]);
        }
      })
      .catch((err) => setResult({ status: "error", error: String(err) }));
  };

  const initValues = (t: ToolInfo) => {
    const next: Record<string, FieldValue> = {};
    for (const p of t.params) next[fieldName(t.name, p.name)] = defaultFor(p);
    setValues((prev) => ({ ...prev, ...next }));
  };

  const openPanel = () => {
    setOpen(true);
    if (!tools) loadTools();
  };

  const tool = useMemo(
    () => tools?.find((t) => t.name === selected) ?? null,
    [tools, selected],
  );

  const pickTool = (name: string) => {
    setSelected(name);
    setResult(null);
    const t = tools?.find((x) => x.name === name);
    if (t) initValues(t);
  };

  const setField = (p: ToolParam, v: FieldValue) => {
    setValues((prev) => ({ ...prev, [fieldName(selected, p.name)]: v }));
  };

  const buildArgs = (t: ToolInfo): Record<string, unknown> => {
    const args: Record<string, unknown> = {};
    for (const p of t.params) {
      const v = values[fieldName(t.name, p.name)];
      if (v === undefined || v === "") continue;
      switch (p.type) {
        case "int":
          args[p.name] = Number(v);
          break;
        case "bool":
          args[p.name] = Boolean(v);
          break;
        default:
          args[p.name] = String(v);
      }
    }
    return args;
  };

  const run = async () => {
    if (!tool) return;
    setBusy(true);
    setResult(null);
    try {
      const res = await devRunTool(tool.name, buildArgs(tool));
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
        <button className="btn btn--ghost btn--wide" onClick={openPanel}>
          ⚙ Dev: Run tool directly
        </button>
      </div>
    );
  }

  return (
    <div className="dev-panel">
      <div className="dev-panel-head">
        <span className="section-label">Dev — direct tool run</span>
        <button className="icon-btn" onClick={() => setOpen(false)} aria-label="Close dev panel">
          ×
        </button>
      </div>

      <label className="field">
        <span>Tool</span>
        <select className="input" value={selected} onChange={(e) => pickTool(e.target.value)}>
          {(tools ?? []).map((t) => (
            <option key={t.name} value={t.name}>
              {t.name} (v{t.version})
            </option>
          ))}
        </select>
      </label>

      {tool && (
        <>
          {tool.params.map((p) => (
            <ParamField
              key={fieldName(tool.name, p.name)}
              param={p}
              value={values[fieldName(tool.name, p.name)]}
              onChange={(v) => setField(p, v)}
            />
          ))}
          <button className="btn btn--primary btn--wide" onClick={run} disabled={busy}>
            {busy ? "Submitting…" : `Run ${tool.name} via gateway`}
          </button>
        </>
      )}

      {result && (
        <p className={result.status === "ok" ? "text-ok" : "text-error"}>
          {result.status === "ok"
            ? `Task submitted: ${result.taskId}`
            : `${result.status}: ${result.error}`}
        </p>
      )}
    </div>
  );
}

function ParamField({
  param,
  value,
  onChange,
}: {
  param: ToolParam;
  value: FieldValue;
  onChange: (v: FieldValue) => void;
}) {
  const label = (
    <span>
      {param.name}
      {param.required ? " *" : ""}{" "}
      <span className="text-muted">({param.type})</span>
    </span>
  );

  if (param.type === "bool") {
    return (
      <label className="check">
        <input
          type="checkbox"
          checked={Boolean(value)}
          onChange={(e) => onChange(e.target.checked)}
        />
        {param.name}
      </label>
    );
  }

  if (param.type === "enum" && param.enum) {
    return (
      <label className="field">
        {label}
        <select
          className="input"
          value={String(value ?? "")}
          onChange={(e) => onChange(e.target.value)}
        >
          {param.enum.map((opt) => (
            <option key={opt} value={opt}>
              {opt}
            </option>
          ))}
        </select>
      </label>
    );
  }

  if (param.type === "int") {
    return (
      <label className="field">
        {label}
        <input
          className="input mono"
          type="number"
          min={param.min}
          max={param.max}
          value={value === undefined ? "" : Number(value)}
          onChange={(e) => onChange(e.target.value === "" ? undefined : Number(e.target.value))}
        />
      </label>
    );
  }

  // string / hostlist / url — textarea agar bisa multi-entri.
  return (
    <label className="field">
      {label}
      <textarea
        className="input mono"
        rows={2}
        value={String(value ?? "")}
        placeholder={param.description}
        onChange={(e) => onChange(e.target.value)}
      />
    </label>
  );
}
