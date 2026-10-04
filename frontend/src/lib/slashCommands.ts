/**
 * lib/slashCommands.ts — gula composer (PLAN/13 §5 #5).
 *
 * Slash command bukan fitur baru: tiap perintah diperluas jadi pesan
 * yang sudah jelas apa yang harus dilakukan, atau jadi aksi lokal yang
 * tidak perlu model sama sekali (/cancel). Semua fungsi di sini murni
 * dan tidak menyentuh backend supaya bisa diuji tanpa Wails.
 */

import type { AgentMode } from "./wails";

export interface SlashCommand {
  name: string;
  /** Contoh argumen yang ditampilkan di menu. */
  placeholder: string;
  hint: string;
}

export const SLASH_COMMANDS: SlashCommand[] = [
  {
    name: "scan",
    placeholder: "<cidr>",
    hint: "Temukan host hidup lalu port terbuka di satu jaringan",
  },
  {
    name: "report",
    placeholder: "",
    hint: "Ringkas temuan kerja ini jadi laporan",
  },
  { name: "cancel", placeholder: "", hint: "Batalkan giliran yang sedang berjalan" },
  {
    name: "mode",
    placeholder: "plan|cautious|standard|full",
    hint: "Ganti mode otonomi percakapan ini",
  },
  { name: "help", placeholder: "", hint: "Tampilkan daftar perintah" },
];

export const MODES: AgentMode[] = ["plan", "cautious", "standard", "full"];

export type SlashOutcome =
  | { kind: "message"; text: string }
  | { kind: "stop" }
  | { kind: "mode"; mode: AgentMode }
  | { kind: "error"; text: string };

/** Token yang sedang diketik: "/sca 10.0" -> { name: "sca", arg: "10.0" }. */
export function parseSlash(input: string): { name: string; arg: string } | null {
  const raw = input.trim();
  if (!raw.startsWith("/") || raw.length < 2) return null;
  if (raw.includes("\n")) return null;
  const sp = raw.indexOf(" ");
  const name = (sp === -1 ? raw.slice(1) : raw.slice(1, sp)).toLowerCase();
  if (!/^[a-z][a-z-]*$/.test(name)) return null;
  return { name, arg: sp === -1 ? "" : raw.slice(sp + 1).trim() };
}

/** Filter autocomplete: prefix yang diketik, tanpa garis miring. */
export function filterSlash(prefix: string): SlashCommand[] {
  const p = prefix.trim().replace(/^\//, "").toLowerCase();
  if (!p) return SLASH_COMMANDS;
  return SLASH_COMMANDS.filter((c) => c.name.startsWith(p));
}

/**
 * Apakah input ini masih satu token nama. Selagi ini true, Enter berarti
 * "selesai nama perintah", bukan "kirim" — kalau tidak, mengetik "/sc"
 * lalu Enter akan menembakkan "/sc" ke provider.
 */
export function isSlashToken(input: string): boolean {
  return /^\/[a-z-]*$/.test(input.trim().toLowerCase());
}

/** Command selesai ditik: "/mode p" -> "/mode " supaya argumen bisa menyusul. */
export function completeSlash(cmd: SlashCommand): string {
  return "/" + cmd.name + (cmd.placeholder ? " " : "");
}

export function expandSlash(name: string, arg: string): SlashOutcome {
  switch (name) {
    case "scan": {
      const cidr = arg.trim();
      if (!cidr) {
        return { kind: "error", text: "Pakai: /scan <cidr atau alamat> — contoh /scan 10.0.0.0/24" };
      }
      if (!looksLikeTarget(cidr)) {
        return {
          kind: "error",
          text: '"' + cidr + '" bukan CIDR atau alamat yang masuk akal. Contoh: /scan 10.0.0.0/24',
        };
      }
      return {
        kind: "message",
        text:
          "Scan jaringan " +
          cidr +
          " secara bertahap: pakai discover_hosts untuk host yang hidup, lalu port_scan pada hasilnya, " +
          "lalu http_probe pada port web yang terbuka. Rantai hasil antar tool dengan task:<id>. " +
          "Laporkan setiap tahap, dan berhenti kalau butuh izin.",
      };
    }
    case "report":
      return {
        kind: "message",
        text:
          "Tulis laporan hasil kerja ini: cakupan yang benar-benar dipindai, lalu temuan utama " +
          "diurutkan menurut tingkat risiko (tabel markdown: temuan, target, bukti, dampak), " +
          "kemudian rekomendasi tindak lanjut. Jangan mengarang temuan yang tidak ada di hasil.",
      };
    case "cancel":
      return { kind: "stop" };
    case "mode": {
      const m = arg.trim().toLowerCase();
      if (!m) {
        return { kind: "error", text: "Pakai: /mode <" + MODES.join("|") + ">" };
      }
      if (!MODES.includes(m as AgentMode)) {
        return {
          kind: "error",
          text: 'Mode "' + arg.trim() + '" tidak dikenal. Pilihan: ' + MODES.join(", "),
        };
      }
      return { kind: "mode", mode: m as AgentMode };
    }
    case "help":
      return {
        kind: "message",
        text:
          "Perintah slash: " +
          SLASH_COMMANDS.map(
            (c) => "/" + c.name + (c.placeholder ? " " + c.placeholder : "") + " — " + c.hint,
          ).join(" | "),
      };
    default:
      return { kind: "error", text: 'Perintah "/' + name + '" tidak dikenal. Coba /help.' };
  }
}

/**
 * Alamat harus terlihat seperti alamat: ada titik, titik dua, atau
 * prefiks CIDR. Tanpa ini "/scan jurnal" akan lolos dan berakhir
 * sebagai scan yang gagal di provider.
 */
function looksLikeTarget(s: string): boolean {
  return /^[A-Za-z0-9._:-]+(\/\d{1,2})?$/.test(s) && /[.:/]/.test(s);
}
