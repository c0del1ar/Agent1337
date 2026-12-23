import { describe, it, expect } from "vitest";
import mainSource from "../main.tsx?raw";

/**
 * Lapisan CSS.
 *
 * Tiga stylesheet aplikasi (shell, compositor, premium) memang menimpa
 * satu sama lain: premium adalah skin di atas shell. Override semacam
 * itu normal — yang tidak normal adalah aturan yang ditulis dua kali
 * dengan isi identik, dan urutan muat yang berubah tanpa disadari.
 *
 * Test ini menegakkan dua hal yang tidak bisa dilihat dari satu file:
 *
 * 1. urutan import di main.tsx (base → shell → compositor → premium),
 * 2. tidak ada aturan identik yang didefinisikan di dua stylesheet.
 *
 * Untuk yang kedua, isi deklarasi dibandingkan setelah normalisasi
 * spasi. Nama selector boleh muncul di beberapa file (itu override),
 * tapi body yang sama persis di dua file berarti salinan yang tinggal
 * menunggu salah satunya diubah.
 */

const CSS = import.meta.glob(["../design/*.css", "../app/*.css"], {
  query: "?raw",
  import: "default",
  eager: true,
}) as Record<string, string>;

const APP_SHEETS = [
  "app/shell.css",
  "app/compositor.css",
  "app/premium.css",
  "app/phantom.css",
];

interface Rule {
  body: string;
  line: number;
}

/**
 * Peta selector → daftar body, hanya untuk aturan level teratas.
 * Isi @media/@keyframes sengaja dilewati: setiap blok media adalah
 * konteks sendiri, jadi aturan yang sama di dalamnya bukan salinan.
 */
function parseRules(css: string): Map<string, Rule[]> {
  const out = new Map<string, Rule[]>();
  const src = css.replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, " "));
  let depth = 0;
  let prelude = "";
  let body = "";
  let line = 1;
  let preludeLine = 1;

  for (const ch of src) {
    if (ch === "\n") line++;
    if (ch === "{") {
      if (depth === 0) {
        body = "";
        preludeLine = line;
      }
      depth++;
      continue;
    }
    if (ch === "}") {
      depth--;
      if (depth === 0) {
        const normalized = body.replace(/\s+/g, " ").trim();
        for (const raw of prelude.split(",")) {
          const selector = raw.replace(/\s+/g, " ").trim();
          if (!selector) continue;
          const list = out.get(selector) ?? [];
          list.push({ body: normalized, line: preludeLine });
          out.set(selector, list);
        }
        prelude = "";
      }
      body = "";
      continue;
    }
    if (depth === 0) prelude += ch;
    else if (depth === 1) body += ch;
  }
  return out;
}

/** Aturan yang punya body sama persis di dua stylesheet berbeda. */
function identicalAcross(sheets: { path: string; css: string }[]): string[] {
  const seen = new Map<string, Map<string, Rule>>();

  for (const { path, css } of sheets) {
    for (const [selector, entries] of parseRules(css)) {
      for (const entry of entries) {
        if (!entry.body) continue; // prelude @media/@keyframes
        const byFile = seen.get(selector) ?? new Map<string, Rule>();
        byFile.set(path, entry);
        seen.set(selector, byFile);
      }
    }
  }

  const offenders: string[] = [];
  for (const [selector, byFile] of seen) {
    if (byFile.size < 2) continue;
    const bodies = new Set([...byFile.values()].map((r) => r.body));
    if (bodies.size === 1) {
      const where = [...byFile.entries()]
        .map(([path, r]) => `${path}:${r.line}`)
        .join(" dan ");
      offenders.push(`${selector} (${where})`);
    }
  }
  return offenders;
}

describe("urutan lapisan stylesheet", () => {
  it("memuat base → shell → compositor → premium → phantom", () => {
    const order = [
      "./design/tokens.css",
      "./design/base.css",
      "./app/shell.css",
      "./app/compositor.css",
      "./app/premium.css",
      "./app/phantom.css",
    ].map((path) => mainSource.indexOf(`'${path}'`));

    expect(order.every((i) => i >= 0)).toBe(true);
    expect([...order].sort((a, b) => a - b)).toEqual(order);
  });
});

describe("lapisan Phantom Purple", () => {
  it("phantom.css tidak memuat literal warna mentah", () => {
    const css = CSS["../app/phantom.css"];
    if (css === undefined) throw new Error("stylesheet tidak ditemukan: app/phantom.css");
    // Komentar tidak dihitung. Hanya var(--token) / color-mix(... var(...)).
    const withoutComments = css.replace(/\/\*[\s\S]*?\*\//g, "");
    const raw = withoutComments.match(/#[0-9a-fA-F]{3,8}\b|\brgba?\s*\(|\bhsla?\s*\(/g);
    expect(raw ?? []).toEqual([]);
  });

  it("phantom.css hanya berisi aturan ber-scope (tanpa !important liar)", () => {
    const css = CSS["../app/phantom.css"];
    if (css === undefined) throw new Error("stylesheet tidak ditemukan: app/phantom.css");
    const lines = css.split("\n");
    lines.forEach((line, i) => {
      if (!line.includes("!important") || line.trim().startsWith("*") || line.trim().startsWith("/*")) {
        return;
      }
      const window = lines.slice(Math.max(0, i - 6), i).join("\n");
      expect(window, `!important tanpa komentar legacy: baris ${i + 1}`).toMatch(/legacy:/);
    });
  });
});

describe("duplikasi antar-stylesheet", () => {
  it("mengenali aturan identik di dua file", () => {
    const offenders = identicalAcross([
      { path: "a.css", css: ".x { color: red; }\n.y { color: blue; }" },
      { path: "b.css", css: ".x {\n  color: red;\n}\n.y { color: green; }" },
    ]);
    expect(offenders).toHaveLength(1);
    expect(offenders[0]).toContain(".x");
  });

  it("mengabaikan aturan berbeda dan isi @media", () => {
    const offenders = identicalAcross([
      {
        path: "a.css",
        css: ".x { color: red; }\n@media (max-width: 10px) { .z { color: red; } }",
      },
      {
        path: "b.css",
        css: ".x { color: blue; }\n@media (max-width: 10px) { .z { color: red; } }",
      },
    ]);
    expect(offenders).toEqual([]);
  });

  it("stylesheet aplikasi bebas salinan identik", () => {
    const sheets = APP_SHEETS.map((path) => {
      const css = CSS[`../${path}`];
      if (css === undefined) throw new Error(`stylesheet tidak ditemukan: ${path}`);
      return { path, css };
    });

    // Jaga-jaga kalau glob berhenti memuat: parser yang tidak melihat
    // apa-apa akan lolos tanpa memeriksa apapun.
    for (const { path, css } of sheets) {
      expect(parseRules(css).size, path).toBeGreaterThan(50);
    }

    expect(identicalAcross(sheets)).toEqual([]);
  });
});
