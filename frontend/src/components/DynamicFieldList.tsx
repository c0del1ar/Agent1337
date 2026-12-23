import { useCallback, useId, useState } from "react";
import { PlusIcon, XIcon } from "./icons";

/**
 * DynamicFieldList — input field dinamis untuk konfigurasi berulang
 * (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §5): baris input yang tumbuh/berkurang per entri,
 * menggantikan textarea "satu per baris" (env MCP, headers auth, args,
 * deny list).
 *
 * Dua varian:
 *  - DynamicKVField  — pasangan KEY → VALUE (env, headers). Baris
 *    duplikat key: yang terakhir menang saat onChange. Baris tanpa key
 *    tidak masuk record (draft aman diketik).
 *  - DynamicListField — daftar string (args, deny patterns).
 *
 * Kontrak aksesibilitas: satu label per input via aria-label +
 * auto-generated id; tombol hapus punya aria-label per baris.
 */

export interface DynamicKVFieldProps {
  value: Record<string, string>;
  onChange: (next: Record<string, string>) => void;
  keyPlaceholder?: string;
  valuePlaceholder?: string;
  /** true = value input bertipe password (header auth). */
  secret?: boolean;
  mono?: boolean;
  addLabel?: string;
  ariaLabel?: string;
}

interface KVRow {
  id: number;
  key: string;
  value: string;
}

let kvRowSeq = 0;

function recordToRows(value: Record<string, string>): KVRow[] {
  return Object.entries(value).map(([k, v]) => ({
    id: ++kvRowSeq,
    key: k,
    value: v,
  }));
}

// Backend maskKey output (first4…last4 or ••••). Secret inputs display no
// value for already-stored credentials; an untouched row keeps the masked
// round-trip value in its record so saving preserves the stored secret.
function isStoredSecretMask(value: string): boolean {
  return value === "••••" || /^.{4}\u2026/.test(value);
}

export function DynamicKVField({
  value,
  onChange,
  keyPlaceholder = "Key",
  valuePlaceholder = "Value",
  secret = false,
  mono = false,
  addLabel = "Add field",
  ariaLabel = "Key-value fields",
}: DynamicKVFieldProps) {
  const [rows, setRows] = useState<KVRow[]>(() => recordToRows(value));
  // Sumber perubahan = user; sync dari luar (load ulang config) hanya
  // bila serialized value beda dari hasil rows saat ini.
  const serialized = Object.entries(value)
    .map(([k, v]) => `${k}\u0000${v}`)
    .join("\u0001");
  const [lastSerialized, setLastSerialized] = useState(serialized);
  if (serialized !== lastSerialized) {
    setLastSerialized(serialized);
    const next = recordToRows(value);
    setRows(next);
  }

  const emit = useCallback(
    (next: KVRow[]) => {
      setRows(next);
      const record: Record<string, string> = {};
      for (const r of next) {
        const k = r.key.trim();
        if (k) record[k] = r.value;
      }
      onChange(record);
    },
    [onChange],
  );

  const listId = useId();
  const inputCls = `dyn-field-input ${mono ? "mono" : ""}`;

  return (
    <div className="dyn-field" role="group" aria-label={ariaLabel}>
      {rows.map((r) => (
        <div className="dyn-field-row" key={r.id}>
          <input
            id={`${listId}-k-${r.id}`}
            className={`${inputCls} dyn-field-key`}
            value={r.key}
            placeholder={keyPlaceholder}
            aria-label={`${ariaLabel} key`}
            spellCheck={false}
            onChange={(e) => {
              const key = e.target.value;
              emit(
                rows.map((x) => (x.id === r.id ? { ...x, key } : x)),
              );
            }}
          />
          <span className="dyn-field-sep" aria-hidden="true">
            →
          </span>
          <input
            className={`${inputCls} dyn-field-value`}
            type={secret ? "password" : "text"}
            value={secret && isStoredSecretMask(r.value) ? "" : r.value}
            placeholder={secret && isStoredSecretMask(r.value) ? "Stored — leave blank to keep" : valuePlaceholder}
            aria-label={`${ariaLabel} value`}
            spellCheck={false}
            onChange={(e) => {
              const v = e.target.value;
              emit(
                rows.map((x) => (x.id === r.id ? { ...x, value: v } : x)),
              );
            }}
          />
          <button
            type="button"
            className="icon-btn dyn-field-remove"
            aria-label={`Remove ${r.key || "field"}`}
            title="Remove field"
            onClick={() => emit(rows.filter((x) => x.id !== r.id))}
          >
            <XIcon size={12} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="btn btn--ghost btn--sm dyn-field-add"
        onClick={() => setRows((r) => [...r, { id: ++kvRowSeq, key: "", value: "" }])}
      >
        <PlusIcon size={12} />
        <span>{addLabel}</span>
      </button>
    </div>
  );
}

export interface DynamicListFieldProps {
  value: string[];
  onChange: (next: string[]) => void;
  placeholder?: string;
  mono?: boolean;
  addLabel?: string;
  ariaLabel?: string;
}

interface ListRow {
  id: number;
  value: string;
}

let listRowSeq = 0;

export function DynamicListField({
  value,
  onChange,
  placeholder = "Value",
  mono = false,
  addLabel = "Add item",
  ariaLabel = "List fields",
}: DynamicListFieldProps) {
  const [rows, setRows] = useState<ListRow[]>(() =>
    value.map((v) => ({ id: ++listRowSeq, value: v })),
  );
  const serialized = value.join("\u0001");
  const [lastSerialized, setLastSerialized] = useState(serialized);
  if (serialized !== lastSerialized) {
    setLastSerialized(serialized);
    setRows(value.map((v) => ({ id: ++listRowSeq, value: v })));
  }

  const emit = useCallback(
    (next: ListRow[]) => {
      setRows(next);
      onChange(next.map((r) => r.value));
    },
    [onChange],
  );

  const listId = useId();
  const inputCls = `dyn-field-input ${mono ? "mono" : ""}`;

  return (
    <div className="dyn-field" role="group" aria-label={ariaLabel}>
      {rows.map((r) => (
        <div className="dyn-field-row" key={r.id}>
          <input
            id={`${listId}-v-${r.id}`}
            className={`${inputCls} dyn-field-value`}
            value={r.value}
            placeholder={placeholder}
            aria-label={`${ariaLabel} entry`}
            spellCheck={false}
            onChange={(e) => {
              const v = e.target.value;
              emit(
                rows.map((x) => (x.id === r.id ? { ...x, value: v } : x)),
              );
            }}
          />
          <button
            type="button"
            className="icon-btn dyn-field-remove"
            aria-label={`Remove ${r.value || "entry"}`}
            title="Remove entry"
            onClick={() => emit(rows.filter((x) => x.id !== r.id))}
          >
            <XIcon size={12} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="btn btn--ghost btn--sm dyn-field-add"
        onClick={() => setRows((r) => [...r, { id: ++listRowSeq, value: "" }])}
      >
        <PlusIcon size={12} />
        <span>{addLabel}</span>
      </button>
    </div>
  );
}
