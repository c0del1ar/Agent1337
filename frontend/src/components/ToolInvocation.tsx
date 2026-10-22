import { useCallback, useState } from "react";
import { CheckIcon, CopyIcon } from "./icons";
import {
  invocationPreview,
  invocationTokens,
  type InvocationEntry,
  type InvocationToken,
  type ToolInvocation,
} from "../lib/toolInvocation";

/**
 * Nilai panjang (path, URL) dipotong hanya di baris ringkas. Blok lengkap
 * membungkus, tidak memotong: di sanalah user membuka detail dengan sengaja.
 */
function clipInline(value: string, max: number): string {
  const oneLine = value.replace(/\s+/g, " ").trim();
  return oneLine.length > max ? `${oneLine.slice(0, max)}…` : oneLine;
}

/**
 * Token dirender sebagai teks berjalan, bukan flex item: spasi antar-token
 * adalah bagian dari sintaks baris perintah, dan flex-gap akan
 * menggandakannya. Dengan begitu blok dan baris ringkas memakai aturan
 * pembungkusan teks yang sama.
 */
function Tokens({ tokens }: { tokens: InvocationToken[] }) {
  return (
    <>
      {tokens.map((token, i) => (
        // Urutan token adalah identitasnya di sini — tidak ada id stabil
        // untuk pasangan flag/nilai yang dibuat saat render.
        <span key={`${token.kind}-${i}`} className={`zcode-inv-${token.kind}`}>
          {i > 0 ? " " : null}
          {token.text}
        </span>
      ))}
    </>
  );
}

function EntryTokens({ entries }: { entries: InvocationEntry[] }) {
  return <Tokens tokens={invocationTokens(entries)} />;
}

/**
 * InvocationLine — baris pemanggilan ringkas di header tool yang tertutup.
 *
 * Hanya beberapa entri pertama yang tampil; tooltip membawa baris utuh
 * supaya detailnya tetap terjangkau tanpa membuka foldout.
 */
export function InvocationLine({ invocation }: { invocation: ToolInvocation }) {
  const preview = invocationPreview(invocation);

  if (invocation.command) {
    return (
      <span className="zcode-tool-param zcode-inv--inline mono" title={invocation.plain}>
        <span className="zcode-inv-prompt">$ </span>
        <span className="zcode-inv-command">{clipInline(invocation.command, 96)}</span>
      </span>
    );
  }

  if (preview.entries.length === 0) return null;

  return (
    <span className="zcode-tool-param zcode-inv--inline mono" title={invocation.plain}>
      <EntryTokens entries={preview.entries} />
      {preview.hidden > 0 && (
        <span className="zcode-inv-more">
          {preview.entries.length > 0 ? " " : null}+{preview.hidden} more
        </span>
      )}
    </span>
  );
}

/**
 * ToolInvocationBlock — isi foldout: satu baris perintah yang bisa dibaca
 * seperti di terminal, dengan JSON mentah tetap tersedia.
 *
 * JSON tidak dihapus, hanya diturunkan jadi pilihan sekunder: sebagian tool
 * MCP punya skema bersarang yang tidak punya padanan flag yang jujur, dan
 * untuk kasus itu bentuk mentahnya yang benar.
 */
export function ToolInvocationBlock({
  invocation,
  args,
}: {
  invocation: ToolInvocation;
  args?: Record<string, unknown>;
}) {
  const [showRaw, setShowRaw] = useState(false);
  const [copied, setCopied] = useState(false);

  const copy = useCallback(() => {
    navigator.clipboard?.writeText(invocation.plain).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    });
  }, [invocation.plain]);

  const hasArgs = args && Object.keys(args).length > 0;

  return (
    <div className="zcode-foldout-section zcode-inv-section">
      <div className="zcode-foldout-section-title">
        <span>Invocation</span>
        <div className="zcode-inv-tools">
          {hasArgs && (
            <button
              type="button"
              className={`zcode-inv-tool ${showRaw ? "is-on" : ""}`}
              onClick={() => setShowRaw((v) => !v)}
              aria-pressed={showRaw}
              title={showRaw ? "Show command form" : "Show raw JSON arguments"}
            >
              JSON
            </button>
          )}
          <button
            type="button"
            className={`zcode-inv-tool ${copied ? "is-copied" : ""}`}
            onClick={copy}
            title="Copy command"
            aria-label="Copy invocation"
          >
            {copied ? <CheckIcon size={11} /> : <CopyIcon size={11} />}
          </button>
        </div>
      </div>

      {showRaw && hasArgs ? (
        <pre className="zcode-foldout-code mono">{JSON.stringify(args, null, 2)}</pre>
      ) : (
        <div className="zcode-inv-block mono">
          {/* Prompt `$` hanya untuk perintah shell yang benar-benar
              dijalankan shell. Tool lain dipanggil langsung oleh gateway —
              memberinya prompt menyiratkan shell yang tidak ada. */}
          {invocation.command ? (
            <>
              <span className="zcode-inv-prompt">$ </span>
              <span className="zcode-inv-command">{invocation.command}</span>
            </>
          ) : (
            <>
              <span className="zcode-inv-program">{invocation.program}</span>
              {invocation.entries.length > 0 ? " " : null}
              <EntryTokens entries={invocation.entries} />
            </>
          )}
        </div>
      )}

      {invocation.structured && !showRaw && (
        <div className="zcode-inv-note">
          Nested values are shown as inline JSON — switch to JSON for the exact
          payload.
        </div>
      )}
    </div>
  );
}
