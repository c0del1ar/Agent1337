import { describe, expect, it } from "vitest";
import {
  completeMention,
  filterMentions,
  formatMentionSize,
  mentionKindLabel,
  parseMentionToken,
  type MentionItem,
} from "../lib/mentions";

const items: MentionItem[] = [
  { ref: "chal", kind: "folder", sizeBytes: 0, dir: true },
  { ref: "targets.txt", kind: "targets", sizeBytes: 30, dir: false },
  { ref: "flag.png", kind: "sample", sizeBytes: 10, dir: false },
  { ref: "chal/src", kind: "folder", sizeBytes: 0, dir: true },
  { ref: "chal/README.md", kind: "file", sizeBytes: 7, dir: false },
];

describe("parseMentionToken", () => {
  it("menemukan token @ di awal dan setelah spasi", () => {
    expect(parseMentionToken("@fl")).toEqual({ start: 0, query: "fl" });
    expect(parseMentionToken("baca @chal/")).toEqual({ start: 5, query: "chal/" });
    expect(parseMentionToken("multi\nbaris @tar")).toEqual({ start: 12, query: "tar" });
  });

  it("tidak memicu pada email atau @ di tengah kata", () => {
    expect(parseMentionToken("user@host")).toBeNull();
    expect(parseMentionToken("a@b @c")).toEqual({ start: 4, query: "c" });
  });

  it("null saat token sudah selesai (ada spasi sesudahnya)", () => {
    expect(parseMentionToken("@flag.png lalu")).toBeNull();
    expect(parseMentionToken("halo dunia")).toBeNull();
  });

  it("@ sendirian = query kosong (picker penuh)", () => {
    expect(parseMentionToken("@")).toEqual({ start: 0, query: "" });
  });
});

describe("filterMentions", () => {
  it("query kosong = semua, folder dulu", () => {
    const got = filterMentions(items, "");
    expect(got[0].ref).toBe("chal");
    expect(got[1].ref).toBe("chal/src");
  });

  it("cocokkan substring case-insensitive", () => {
    expect(filterMentions(items, "FLAG").map((m) => m.ref)).toEqual(["flag.png"]);
    expect(filterMentions(items, "chal/").map((m) => m.ref)).toEqual([
      "chal/src",
      "chal/README.md",
    ]);
  });

  it("tidak ada yang cocok = kosong", () => {
    expect(filterMentions(items, "zzz")).toEqual([]);
  });
});

describe("completeMention", () => {
  it("mengganti token dengan ref + spasi, kursor setelahnya", () => {
    const got = completeMention("baca @fl", 5, "flag.png");
    expect(got.text).toBe("baca @flag.png ");
    expect(got.caret).toBe("baca @flag.png ".length);
  });

  it("mempertahankan teks setelah token tanpa spasi ganda", () => {
    const got = completeMention("@fl dan sisanya", 0, "flag.png");
    expect(got.text).toBe("@flag.png dan sisanya");
  });

  it("token di akhir baris multi-baris", () => {
    const input = "halo\n@tar";
    const tok = parseMentionToken(input)!;
    expect(tok).toEqual({ start: 5, query: "tar" });
    const got = completeMention(input, tok.start, "targets.txt");
    expect(got.text).toBe("halo\n@targets.txt ");
  });

  it("space: false = drill-in folder tanpa spasi", () => {
    const got = completeMention("baca @ch", 5, "chal/", { space: false });
    expect(got.text).toBe("baca @chal/");
    expect(got.caret).toBe("baca @chal/".length);
    // Token masih aktif setelah drill-in (tanpa spasi penutup).
    expect(parseMentionToken(got.text)).toEqual({ start: 5, query: "chal/" });
  });
});

describe("mentionKindLabel", () => {
  it("memetakan kind ke label ikon", () => {
    expect(mentionKindLabel("folder", true)).toBe("folder");
    expect(mentionKindLabel("file", true)).toBe("folder");
    expect(mentionKindLabel("image", false)).toBe("image");
    expect(mentionKindLabel("targets", false)).toBe("targets");
    expect(mentionKindLabel("sample", false)).toBe("sample");
    expect(mentionKindLabel("file", false)).toBe("file");
  });
});

describe("formatMentionSize", () => {
  it("B / KB / MB, dan kosong untuk folder", () => {
    expect(formatMentionSize(0)).toBe("");
    expect(formatMentionSize(512)).toBe("512 B");
    expect(formatMentionSize(2048)).toBe("2.0 KB");
    expect(formatMentionSize(3 * 1024 * 1024)).toBe("3.0 MB");
  });
});
