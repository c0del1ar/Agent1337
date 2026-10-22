import { lazy } from "react";

/**
 * MarkdownBody memuat parser markdown (react-markdown + remark, chunk
 * terbesar di bundle) saat jawaban pertama dirender. Fallback-nya teks apa
 * adanya: chunk disajikan dari aset lokal, jadi jedanya praktis tidak
 * terlihat, dan kalau pun terlihat isi jawaban tetap terbaca.
 */
export const MarkdownBody = lazy(() =>
  import("../MarkdownBody").then((m) => ({ default: m.MarkdownBody })),
);

/** PlainTextBody — fallback sebelum chunk markdown siap. */
export function PlainTextBody({ text }: { text: string }) {
  return <div style={{ whiteSpace: "pre-wrap" }}>{text}</div>;
}
