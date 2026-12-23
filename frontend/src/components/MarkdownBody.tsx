import { useCallback, useMemo, useState } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { CheckIcon, CopyIcon } from "./icons";

/**
 * MarkdownBody — satu-satunya pemakai react-markdown + remark.
 *
 * Dipisah ke modul sendiri supaya bisa di-lazy dari ChatArea: parser
 * markdown adalah dependensi terbesar di bundle dan hanya dibutuhkan ketika
 * ada jawaban yang harus dirender. Modul ini sengaja tidak mengimpor apa pun
 * dari ChatArea agar chunk-nya tidak menyeret seluruh chat pane.
 */

function CodeBlock({ language, code }: { language?: string; code: string }) {
  const [copied, setCopied] = useState(false);

  const lines = useMemo(() => code.split("\n"), [code]);
  const lineCount = lines.length;

  const handleCopy = useCallback(() => {
    navigator.clipboard?.writeText(code).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    });
  }, [code]);

  const displayLang = (language || "code").toLowerCase();

  return (
    <div className="chat-code-block" data-language={displayLang}>
      <div className="chat-code-header">
        <span className="chat-code-lang mono">{displayLang}</span>
        <span className="chat-code-meta mono">
          {lineCount} {lineCount === 1 ? "line" : "lines"}
        </span>
        <button
          type="button"
          className={`chat-code-copy-btn ${copied ? "is-copied" : ""}`}
          onClick={handleCopy}
          title="Copy code to clipboard"
          aria-label="Copy code to clipboard"
        >
          {copied ? (
            <>
              <CheckIcon size={12} className="text-ok" />
              <span>Copied!</span>
            </>
          ) : (
            <>
              <CopyIcon size={12} />
              <span>Copy</span>
            </>
          )}
        </button>
      </div>
      <pre className="chat-code-pre mono">
        <code>{code}</code>
      </pre>
    </div>
  );
}

export function MarkdownBody({ text }: { text: string }) {
  return (
    <ReactMarkdown
      remarkPlugins={[remarkGfm]}
      components={{
        pre({ children }) {
          return <>{children}</>;
        },
        // Tabel scroll HORIZONTAL di dalam wrapper-nya sendiri — chat
        // container tidak pernah ikut scroll (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §4.3).
        table({ children }) {
          return (
            <div className="md-table-scroll">
              <table>{children}</table>
            </div>
          );
        },
        code({ className, children, ...props }) {
          const match = /language-([a-zA-Z0-9_-]+)/.exec(className || "");
          const codeStr = String(children).replace(/\n$/, "");
          const isBlock = Boolean(match) || String(children).includes("\n");
          if (isBlock) {
            return <CodeBlock language={match ? match[1] : undefined} code={codeStr} />;
          }
          return (
            <code className="zcode-inline-code" {...props}>
              {children}
            </code>
          );
        },
      }}
    >
      {text}
    </ReactMarkdown>
  );
}
