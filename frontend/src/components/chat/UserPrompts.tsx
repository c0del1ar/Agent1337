import { useMemo, useState } from "react";
import { CheckIcon, HexagonIcon } from "../icons";
import { askUserRespond, mcpElicitRespond, parseElicitFields, type AskUserEvent, type MCPElicitEvent } from "../../lib/wails";

/**
 * ElicitForm — form pertanyaan server MCP di tengah call. Call server
 * MEMBLOKIR sampai user menjawab; Accept mengirim content form,
 * Decline menolak (server melihat action=decline). Schema form hanya
 * properti top-level per spesifikasi — string/number/bool/enum.
 */
export function ElicitForm({ e }: { e: MCPElicitEvent }) {
  const fields = useMemo(() => parseElicitFields(e.schema), [e.schema]);
  const [values, setValues] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const respond = async (action: "accept" | "decline") => {
    setBusy(true);
    setErr(null);
    try {
      const content: Record<string, unknown> = {};
      if (action === "accept") {
        for (const f of fields) {
          if (values[f.name] !== undefined && values[f.name] !== "") {
            content[f.name] = f.type === "number" ? Number(values[f.name]) : values[f.name];
          } else if (f.type === "boolean") {
            content[f.name] = values[f.name] === "true";
          }
        }
      }
      await mcpElicitRespond(e.id, action, content);
    } catch (rerr) {
      setErr(String(rerr).replace(/^Error:\s*/, ""));
      setBusy(false);
      return;
    }
  };

  return (
    <div className="zcode-msg zcode-msg--assistant elicit-form" data-testid="elicit-form">
      <div className="zcode-assistant-head">
        <span className="zcode-assistant-badge">
          <HexagonIcon size={14} className="logo-mark" />
          {e.server}
        </span>
        {e.tool && <span className="mono elicit-tool">{e.tool} needs input</span>}
      </div>
      <div className="zcode-msg-body md">{e.message}</div>
      {fields.length > 0 && (
        <div className="elicit-fields">
          {fields.map((f) => (
            <label key={f.name} className="elicit-field">
              <span className="mono elicit-label">
                {f.name}
                {f.required ? " *" : ""}
                {f.description ? <span className="text-muted"> — {f.description}</span> : null}
              </span>
              {f.type === "enum" && f.enum ? (
                <select
                  className="input mono elicit-input"
                  value={values[f.name] ?? ""}
                  onChange={(ev) => setValues((v) => ({ ...v, [f.name]: ev.target.value }))}
                >
                  <option value="">—</option>
                  {f.enum.map((opt) => (
                    <option key={opt} value={opt}>
                      {opt}
                    </option>
                  ))}
                </select>
              ) : f.type === "boolean" ? (
                <select
                  className="input mono elicit-input"
                  value={values[f.name] ?? ""}
                  onChange={(ev) => setValues((v) => ({ ...v, [f.name]: ev.target.value }))}
                >
                  <option value="">—</option>
                  <option value="true">true</option>
                  <option value="false">false</option>
                </select>
              ) : (
                <input
                  className="input mono elicit-input"
                  type={f.type === "number" ? "number" : "text"}
                  value={values[f.name] ?? ""}
                  onChange={(ev) => setValues((v) => ({ ...v, [f.name]: ev.target.value }))}
                />
              )}
            </label>
          ))}
        </div>
      )}
      <div className="settings-actions elicit-actions">
        <button className="btn btn--primary" onClick={() => respond("accept")} disabled={busy}>
          {busy ? "Sending…" : "Submit"}
        </button>
        <button className="btn btn--ghost" onClick={() => respond("decline")} disabled={busy}>
          Decline
        </button>
        {err && <span className="text-error elicit-err">{err}</span>}
      </div>
    </div>
  );
}

/**
 * AskUserCard — pertanyaan `ask_user` dari model. Giliran MEMBLOKIR
 * sampai user menjawab, jadi kartu ini adalah satu-satunya jalan maju:
 * pilih satu/beberapa opsi, atau ketik jawaban bebas. Dismiss = jawab
 * "declined" — model diberi tahu untuk lanjut dengan asumsinya sendiri.
 */
export function AskUserCard({ e }: { e: AskUserEvent }) {
  const [selected, setSelected] = useState<string[]>([]);
  const [freeText, setFreeText] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const toggle = (label: string) => {
    setSelected((cur) => {
      if (e.multiSelect) {
        return cur.includes(label) ? cur.filter((x) => x !== label) : [...cur, label];
      }
      return cur.includes(label) ? [] : [label];
    });
  };

  const submit = async (declined: boolean) => {
    setBusy(true);
    setErr(null);
    try {
      const answers = declined ? [] : [...selected];
      const free = freeText.trim();
      if (!declined && free) answers.push(free);
      await askUserRespond(e.id, answers, declined);
    } catch (rerr) {
      setErr(String(rerr).replace(/^Error:\s*/, ""));
      setBusy(false);
    }
  };

  return (
    <div
      className="zcode-msg zcode-msg--assistant elicit-form ask-user"
      data-testid="ask-user-card"
    >
      <div className="zcode-assistant-head">
        <span className="zcode-assistant-badge">
          <HexagonIcon size={14} className="logo-mark" />
          Agent1337
        </span>
        <span className="mono elicit-tool">{e.header}</span>
      </div>
      <div className="zcode-msg-body md">{e.question}</div>
      <div className="ask-options">
        {e.options.map((o) => {
          const active = selected.includes(o.label);
          return (
            <button
              key={o.label}
              type="button"
              className={`ask-option${active ? " ask-option--selected" : ""}`}
              onClick={() => toggle(o.label)}
              disabled={busy}
              aria-pressed={active}
            >
              <span className="ask-option-label">
                {active ? <CheckIcon size={12} /> : null}
                {o.label}
              </span>
              {o.description ? <span className="ask-option-desc">{o.description}</span> : null}
              {o.preview ? <pre className="ask-option-preview">{o.preview}</pre> : null}
            </button>
          );
        })}
      </div>
      <label className="elicit-field">
        <span className="mono elicit-label">Or type your own answer</span>
        <input
          className="input mono elicit-input"
          type="text"
          value={freeText}
          onChange={(ev) => setFreeText(ev.target.value)}
          disabled={busy}
        />
      </label>
      <div className="settings-actions elicit-actions">
        <button
          className="btn btn--primary"
          onClick={() => void submit(false)}
          disabled={busy || (selected.length === 0 && !freeText.trim())}
        >
          {busy ? "Sending…" : "Answer"}
        </button>
        <button className="btn btn--ghost" onClick={() => void submit(true)} disabled={busy}>
          Dismiss
        </button>
        {err && <span className="text-error elicit-err">{err}</span>}
      </div>
    </div>
  );
}
