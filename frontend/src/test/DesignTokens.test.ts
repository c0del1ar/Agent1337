import { describe, it, expect } from "vitest";

// Dibaca lewat Vite (bukan fs) supaya tidak butuh @types/node.
const CSS = import.meta.glob(["../design/tokens.css", "../app/*.css", "../app/phantom/*.css"], {
  query: "?raw",
  import: "default",
  eager: true,
}) as Record<string, string>;

const read = (path: string): string => {
  const css = CSS[`../${path}`];
  if (css === undefined) throw new Error(`stylesheet tidak ditemukan: ${path}`);
  return css;
};

/** Blok token satu tema; `marker` adalah pembuka selektornya. */
function themeBlock(css: string, marker: string): string {
  const start = css.indexOf(marker);
  if (start < 0) throw new Error(`blok tema tidak ditemukan: ${marker}`);
  return css.slice(start, css.indexOf("\n}", start));
}

function token(block: string, name: string): string {
  // Ambil kemunculan TERAKHIR: blok tema menimpa nilai sebelumnya.
  const all = [...block.matchAll(new RegExp(`--${name}:\\s*(#[0-9a-fA-F]{6})`, "g"))];
  if (all.length === 0) throw new Error(`token --${name} tidak ada`);
  return all[all.length - 1][1];
}

/** Rasio kontras WCAG 2.1. */
function contrast(a: string, b: string): number {
  const lum = (hex: string) => {
    const [r, g, bl] = [1, 3, 5]
      .map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
      .map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r + 0.7152 * g + 0.0722 * bl;
  };
  const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

describe("token tema", () => {
  const tokens = read("design/tokens.css");
  // Primitif bersama ada di blok `:root`, lalu tema menimpanya (light
  // ditulis setelah dark, jadi urutannya mengikuti cascade aslinya).
  const base = themeBlock(tokens, ":root {");
  const dark = themeBlock(tokens, ':root[data-theme="dark"]');
  const light = themeBlock(tokens, ':root[data-theme="light"]');
  const themes = { dark: `${base}\n${dark}`, light: `${base}\n${dark}\n${light}` };
  // Primitif violet, warna status, dan teks inti dipakai sebagai warna teks, jadi harus
  // terbaca di semua permukaan tema masing-masing (AA teks kecil = 4.5:1).
  const surfaces = ["bg-app", "bg-compositor", "bg-sidebar", "bg-surface", "bg-raised", "bg-inset"];
  const textTokens = [
    "text-primary",
    "text-secondary",
    "text-muted",
    "violet-300",
    "violet-400",
    "ok",
    "warn",
    "error",
    "info",
  ];

  for (const theme of ["dark", "light"] as const) {
    it(`warna teks terbaca di atas setiap permukaan tema ${theme}`, () => {
      for (const name of textTokens) {
        const fg = token(themes[theme], name);
        for (const surface of surfaces) {
          const ratio = contrast(fg, token(themes[theme], surface));
          expect(ratio, `--${name} di atas --${surface} (${theme})`).toBeGreaterThanOrEqual(4.5);
        }
      }
    });
  }
});

describe("penskalaan font", () => {
  it("tidak ada font-size px yang tidak ikut --font-scale", () => {
    const offenders: string[] = [];
    for (const [path, css] of Object.entries(CSS)) {
      css.split("\n").forEach((line, i) => {
        if (/font-size:\s*[0-9.]+px/.test(line)) offenders.push(`${path.slice(3)}:${i + 1} ${line.trim()}`);
      });
    }
    expect(offenders).toEqual([]);
  });
});

describe("peta geo", () => {
  // Benua harus terbaca di atas laut. Ambang 1.25:1 cukup untuk bentuk,
  // bukan untuk teks: peta ini dekorasi orientasi, bukan alat ukur.
  const tokens = read("design/tokens.css");
  const base = themeBlock(tokens, ":root {");
  const dark = themeBlock(tokens, ':root[data-theme="dark"]');
  const light = themeBlock(tokens, ':root[data-theme="light"]');

  for (const [theme, block] of [
    ["dark", `${base}\n${dark}`],
    ["light", `${base}\n${dark}\n${light}`],
  ] as const) {
    it(`darat dan laut bisa dibedakan di tema ${theme}`, () => {
      const ratio = contrast(token(block, "geo-land"), token(block, "geo-sea"));
      expect(ratio, `geo-land vs geo-sea (${theme})`).toBeGreaterThanOrEqual(1.25);
    });

    it(`garis pantai terbaca di atas darat pada tema ${theme}`, () => {
      const ratio = contrast(token(block, "geo-land-line"), token(block, "geo-land"));
      expect(ratio, `geo-land-line vs geo-land (${theme})`).toBeGreaterThanOrEqual(1.25);
    });
  }
});
