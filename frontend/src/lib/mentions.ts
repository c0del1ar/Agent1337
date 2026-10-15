/**
 * lib/mentions.ts — gula composer "@" (file mention).
 *
 * Mention bukan fitur baru di backend: gateway sudah me-resolve nama file
 * / "folder/rel/path" dari himpunan attachment percakapan. Lib ini murni
 * (tanpa Wails) dan hanya menangani sisi TEKS: mendeteksi token "@" yang
 * sedang diketik, memfilter kandidat, dan mengganti token itu dengan ref
 * yang persis — supaya apa yang diketik user == apa yang di-resolve
 * gateway.
 */

/** Satu kandidat mention — mirror main.MentionInfo (mentions_binding.go). */
export interface MentionItem {
  ref: string;
  kind: string;
  sizeBytes: number;
  dir: boolean;
}

/**
 * Token "@..." yang sedang diketik, kalau ada. Aturan:
 * - "@" harus awal input atau didahului spasi/baris baru (bukan email
 *   "user@host" — token di tengah kata tidak memicu picker);
 * - token berjalan sampai spasi berikutnya; tidak boleh ada spasi;
 * - hanya satu baris (input multi-baris: mention di baris mana pun sah,
 *   tapi token tidak menyeberangi baris).
 */
export function parseMentionToken(input: string): { start: number; query: string } | null {
  // Cari "@" terakhir yang memenuhi syarat awalan.
  for (let i = input.length - 1; i >= 0; i--) {
    if (input[i] !== "@") continue;
    if (i > 0 && !/\s/.test(input[i - 1])) continue; // "user@host"
    const query = input.slice(i + 1);
    if (/\s/.test(query)) return null; // token sudah selesai (ada spasi setelahnya)
    return { start: i, query };
  }
  return null;
}

/** Filter kandidat: prefix case-insensitive pada ref, folder dulu. */
export function filterMentions(items: MentionItem[], query: string): MentionItem[] {
  const q = query.toLowerCase();
  const matches = q ? items.filter((m) => m.ref.toLowerCase().includes(q)) : items;
  return [...matches].sort((a, b) => {
    if (a.dir !== b.dir) return a.dir ? -1 : 1;
    return a.ref.localeCompare(b.ref);
  });
}

/**
 * Ganti token "@..." (mulai `start`) dengan ref terpilih + spasi.
 * Spasi di awal sisa teks diserap supaya tidak muncul spasi ganda.
 * `space: false` dipakai saat memilih folder (drill-in): teks berakhir
 * "folder/" tanpa spasi dan picker tetap terbuka.
 * Mengembalikan teks baru dan posisi kursor setelah mention — pemanggil
 * yang mengurus focus/selection.
 */
export function completeMention(
  input: string,
  start: number,
  ref: string,
  opts?: { space?: boolean },
): { text: string; caret: number } {
  const withSpace = opts?.space !== false;
  const before = input.slice(0, start);
  let after = input.slice(start).replace(/^@[^\s]*/, "");
  if (withSpace && after.startsWith(" ")) after = after.slice(1);
  const insert = "@" + ref + (withSpace ? " " : "");
  return { text: before + insert + after, caret: (before + insert).length };
}

/** Ikon per kind — dipakai picker untuk membedakan file/folder/gambar. */
export function mentionKindLabel(kind: string, dir: boolean): string {
  if (dir || kind === "folder") return "folder";
  switch (kind) {
    case "image":
      return "image";
    case "sample":
      return "sample";
    case "targets":
      return "targets";
    default:
      return "file";
  }
}

/** Ukuran file ringkas untuk baris picker. */
export function formatMentionSize(bytes: number): string {
  if (bytes <= 0) return "";
  if (bytes < 1024) return bytes + " B";
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + " KB";
  return (bytes / (1024 * 1024)).toFixed(1) + " MB";
}
