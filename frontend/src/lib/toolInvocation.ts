/**
 * toolInvocation — menerjemahkan argumen tool (map JSON) menjadi bentuk
 * pemanggilan gaya CLI.
 *
 * Alasannya bukan kosmetik: JSON mentah memaksa mata memindai kurung kurawal,
 * tanda kutip, dan koma untuk menemukan satu alamat IP. Baris perintah
 * menyatakan hal yang sama dalam bentuk yang sudah dibaca orang setiap hari:
 * nama program, lalu flag dan nilainya.
 *
 * Pemetaan yang dipakai:
 *   {"target": "10.0.0.1"}            → --target 10.0.0.1
 *   {"timeout_ms": 10000}             → --timeout-ms 10000
 *   {"https_only": true}              → --https-only
 *   {"https_only": false}             → --https-only=false
 *   {"targets": ["a", "b"]}           → --targets a --targets b
 *   {"headers": {"X-A": "1"}}         → --headers '{"X-A":"1"}'
 *   {"command": "whoami"}             → $ whoami
 *
 * Nilai yang tidak bisa dipetakan rapi (objek bersarang) tetap ditampilkan,
 * tapi ditandai `structured` supaya UI bisa menawarkan JSON mentah.
 */

/** Satu flag beserta nilai yang menyertainya. Boolean tidak punya nilai. */
export interface InvocationEntry {
  /** Teks flag, termasuk `=false` untuk boolean yang dimatikan. */
  flag: string;
  /** Nilai yang sudah dikutip bila perlu. Kosong untuk flag boolean. */
  values: string[];
  /** Jumlah item yang tidak ditampilkan (hanya untuk array panjang). */
  omitted?: number;
}

/** Token yang menyusun satu baris pemanggilan. */
export type InvocationTokenKind = "flag" | "value" | "more";

export interface InvocationToken {
  kind: InvocationTokenKind;
  text: string;
}

export interface ToolInvocation {
  /** Nama tool apa adanya — dipakai sebagai nama program di baris perintah. */
  program: string;
  /** Isi argumen `command` (shell_run), bila ada: ditampilkan setelah `$`. */
  command?: string;
  entries: InvocationEntry[];
  /** Satu baris utuh untuk tooltip dan clipboard. */
  plain: string;
  /** Ada nilai bersarang yang hanya bisa diwakili sebagai JSON. */
  structured: boolean;
}

/**
 * Batas jumlah item array yang diekspansi menjadi flag berulang. Di atas ini
 * blok argumen berubah dari "mudah dibaca" menjadi dinding teks; sisanya
 * diringkas menjadi `… +N more`.
 */
const MAX_LIST_ITEMS = 8;

/**
 * Karakter yang aman ditulis tanpa kutip di shell. Nilai di luar ini
 * dikutip supaya batas antar-argumen tidak kabur — misalnya path dengan
 * spasi, atau URL yang mengandung `&`.
 */
const SHELL_SAFE = /^[A-Za-z0-9_@%+=:,./-]+$/;

/** snake_case / camelCase → kebab-case, konvensi flag CLI. */
function toFlagName(key: string): string {
  return key
    .replace(/([a-z0-9])([A-Z])/g, "$1-$2")
    .replace(/_/g, "-")
    .toLowerCase();
}

/**
 * Kutip satu nilai bila perlu. Kutip tunggal dipilih karena di dalamnya
 * shell tidak melakukan ekspansi apa pun; kutip tunggal yang memang bagian
 * dari nilai ditulis ulang dengan pola `'\''`.
 */
function quoteValue(value: string): string {
  if (value === "") return "''";
  if (SHELL_SAFE.test(value)) return value;
  return `'${value.replace(/'/g, "'\\''")}'`;
}

function asScalar(value: unknown): string | null {
  if (typeof value === "string") return value;
  if (typeof value === "number") return Number.isFinite(value) ? String(value) : null;
  if (typeof value === "boolean") return String(value);
  return null;
}

export function buildInvocation(
  name: string,
  args?: Record<string, unknown>,
): ToolInvocation {
  const entries: InvocationEntry[] = [];
  let command: string | undefined;
  let structured = false;

  for (const [rawKey, rawValue] of Object.entries(args ?? {})) {
    if (rawValue === null || rawValue === undefined) continue;
    const flag = `--${toFlagName(rawKey)}`;

    // `command` adalah isi perintah itu sendiri, bukan parameter dari
    // perintah lain: shell_run "whoami" lebih terbaca sebagai `$ whoami`
    // daripada `shell_run --command whoami`.
    if (rawKey === "command" && typeof rawValue === "string" && rawValue.trim() !== "") {
      command = rawValue.trim();
      continue;
    }

    if (Array.isArray(rawValue)) {
      const items = rawValue.filter((v) => v !== null && v !== undefined);
      if (items.length === 0) continue;

      if (items.every((v) => asScalar(v) !== null)) {
        // Satu flag per item: tool menerima array, dan `--targets a,b`
        // menyiratkan satu string yang justru tidak dikirim model.
        const shown = items.slice(0, MAX_LIST_ITEMS);
        for (const item of shown) {
          entries.push({ flag, values: [quoteValue(asScalar(item)!)] });
        }
        const hidden = items.length - MAX_LIST_ITEMS;
        if (hidden > 0) {
          // Entri penanda tanpa flag: mengulang `--targets` di sini akan
          // terbaca seolah ada target bernama "… +3 more".
          entries.push({ flag: "", values: [], omitted: hidden });
        }
      } else {
        entries.push({ flag, values: [quoteValue(JSON.stringify(rawValue))] });
        structured = true;
      }
      continue;
    }

    if (typeof rawValue === "object") {
      entries.push({ flag, values: [quoteValue(JSON.stringify(rawValue))] });
      structured = true;
      continue;
    }

    if (typeof rawValue === "boolean") {
      // Flag boolean hanya hadir saat true; false ditulis eksplisit supaya
      // nilai yang dikirim model tidak diam-diam hilang dari tampilan.
      entries.push({ flag: rawValue ? flag : `${flag}=false`, values: [] });
      continue;
    }

    const scalar = asScalar(rawValue);
    if (scalar === null) continue;
    entries.push({ flag, values: [quoteValue(scalar)] });
  }

  const head = command ? `$ ${command}` : name;
  const plain = [
    head,
    ...entries.flatMap((e) => [
      ...(e.flag ? [e.flag] : []),
      ...e.values,
      ...(e.omitted ? [`… +${e.omitted} more`] : []),
    ]),
  ].join(" ");

  return { program: name, command, entries, plain, structured };
}

/** Ratakan entri menjadi token berwarna untuk dirender. */
export function invocationTokens(
  entries: InvocationEntry[],
): InvocationToken[] {
  return entries.flatMap((entry) => [
    ...(entry.flag ? [{ kind: "flag" as const, text: entry.flag }] : []),
    ...entry.values.map((value) => ({ kind: "value" as const, text: value })),
    ...(entry.omitted
      ? [{ kind: "more" as const, text: `… +${entry.omitted} more` }]
      : []),
  ]);
}

/**
 * invocationPreview — bentuk ringkas untuk baris tool yang belum dibuka.
 *
 * Baris itu satu tinggi dan dipakai puluhan kali per percakapan; menumpahkan
 * seluruh flag di sana membuat nama tool kehilangan ruang. Yang diambil hanya
 * beberapa entri pertama, dan sisanya diringkas menjadi hitungan.
 */
export function invocationPreview(
  invocation: ToolInvocation,
  maxEntries = 2,
): { entries: InvocationEntry[]; hidden: number } {
  if (invocation.command) return { entries: [], hidden: 0 };
  return {
    entries: invocation.entries.slice(0, maxEntries),
    hidden: Math.max(0, invocation.entries.length - maxEntries),
  };
}
