import { createContext, useCallback, useContext, useEffect, useId, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import ReactMarkdown, { defaultUrlTransform, type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { CheckIcon, CopyIcon } from "./icons";
import { chatChoosePreview, chatPreview, type ChatFilePreview } from "../lib/wails";
import { BrowserOpenURL } from "../../wailsjs/runtime/runtime";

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

function localReference(href: string): { reference: string; line?: number } | null {
  if (/^(#|https?:|mailto:)/i.test(href)) return null;
  if (/^att:[a-zA-Z0-9_-]+$/.test(href)) return { reference: href };
  const fileUrl = /^file:\/\/(?:localhost(?=\/))?(\/.*)$/i.exec(href);
  if ((!fileUrl && /^[\w+.-]+:/.test(href) && !/^[a-z]:[\\/]/i.test(href)) || href.startsWith("//")) return null;
  const path = (fileUrl?.[1] ?? href).split("#", 1)[0];
  const line = /#L(\d+)(?:-L\d+)?$/.exec(href);
  try {
    return { reference: decodeURIComponent(path.replace(/^\/([A-Z]:\/)/i, "$1")), line: line ? Number(line[1]) : undefined };
  } catch {
    return null;
  }
}

function LocalPreview({
  conversationId, reference, line, onClose, returnFocus,
}: {
  conversationId: string;
  reference: string;
  line?: number;
  onClose: () => void;
  returnFocus: HTMLElement;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const lineRef = useRef<HTMLElement | null>(null);
  const titleId = useId();
  const [preview, setPreview] = useState<ChatFilePreview | null>(null);
  const [pending, setPending] = useState(true);
  const [error, setError] = useState("");
  const alive = useRef(false);
  useEffect(() => {
    alive.current = true;
    dialog.current?.showModal?.();
    chatPreview(conversationId, reference).then((file) => {
      if (alive.current) setPreview(file);
    }).catch(() => {
      if (alive.current) setError("This link could not be opened from the conversation. You can choose the file yourself.");
    }).finally(() => {
      if (alive.current) setPending(false);
    });
    return () => {
      alive.current = false;
      if (returnFocus.isConnected) returnFocus.focus();
    };
  }, [conversationId, reference, returnFocus]);
  useEffect(() => {
    lineRef.current?.scrollIntoView?.({ block: "center" });
  }, [preview]);
  const choose = async () => {
    setPending(true);
    try {
      const chosen = await chatChoosePreview(conversationId);
      if (chosen && alive.current) {
        setPreview(chosen);
        setError("");
      }
    } catch {
      if (alive.current) setError("Could not preview the selected file.");
    } finally {
      if (alive.current) setPending(false);
    }
  };
  const close = () => {
    dialog.current?.close?.();
    if (returnFocus.isConnected) returnFocus.focus();
    onClose();
  };
  return createPortal(
    <dialog ref={dialog} className="chat-file-preview" aria-labelledby={titleId}
      onCancel={(event) => { event.preventDefault(); close(); }}
      onKeyDown={(event) => {
        if (event.key !== "Escape") return;
        event.preventDefault();
        event.stopPropagation();
        close();
      }}>
      <header>
        <h2 id={titleId}>{preview?.name ?? "File preview"}</h2>
        <button type="button" className="chat-error-btn" onClick={close} autoFocus>Close</button>
      </header>
      {pending && <p role="status">Loading preview…</p>}
      {error && <p role="alert">{error}</p>}
      {error && !pending && (
        <button type="button" className="chat-error-btn" onClick={() => void choose()}>Choose file</button>
      )}
      {preview && (
        <div className="chat-file-preview-body">
          {preview.truncated && <p role="status">Showing the first 256 KiB.</p>}
          {preview.format === "image" && <img src={preview.image} alt={preview.name} />}
          {preview.format === "unsupported" && <p>This file format has no in-app preview.</p>}
          {preview.format === "markdown" && !line && <MarkdownBody text={preview.text ?? ""} readOnly />}
          {(preview.format === "text" || (preview.format === "markdown" && line)) && (
            line ? <pre>{(preview.text ?? "").split("\n").map((value, idx) => (
              <span key={idx} className={idx + 1 === line ? "chat-preview-highlight" : undefined}
                ref={idx + 1 === line ? lineRef : undefined}>
                {idx + 1}  {value}{"\n"}
              </span>
            ))}</pre> : <pre>{preview.text}</pre>
          )}
        </div>
      )}
    </dialog>,
    document.body,
  );
}

type PreviewTarget = { reference: string; line?: number; origin: HTMLElement };

const MarkdownLinks = createContext<{
  conversationId?: string;
  readOnly?: boolean;
  openPreview?: (target: PreviewTarget) => void;
}>({});

// Keep renderers stable while opening a preview so the invoking link remains
// mounted and can take focus when the dialog closes.
const markdownComponents: Components = {
  a({ href, children }) {
    const { conversationId, readOnly, openPreview } = useContext(MarkdownLinks);
    if (readOnly || !href) return <span>{children}</span>;
    const target = conversationId ? localReference(href) : null;
    if (target) {
      return <button className="chat-file-link" type="button"
        onClick={(event) => openPreview?.({ ...target, origin: event.currentTarget })}>{children}</button>;
    }
    return (
      <a href={href} target="_blank" rel="noreferrer noopener" onClick={(event) => {
        if (/^https?:/i.test(href) && (window as Window & { runtime?: object }).runtime) {
          event.preventDefault();
          BrowserOpenURL(href);
        }
      }}>{children}</a>
    );
  },
  img({ src, alt }) {
    const { conversationId, readOnly } = useContext(MarkdownLinks);
    return readOnly || conversationId ? <span>{alt || "Image reference"}</span> : <img src={src} alt={alt} />;
  },
  pre({ children }) {
    return <>{children}</>;
  },
  table({ children }) {
    return <div className="md-table-scroll"><table>{children}</table></div>;
  },
  code({ className, children, ...props }) {
    const match = /language-([a-zA-Z0-9_-]+)/.exec(className || "");
    const code = String(children).replace(/\n$/, "");
    if (match || String(children).includes("\n")) {
      return <CodeBlock language={match?.[1]} code={code} />;
    }
    return <code className="zcode-inline-code" {...props}>{children}</code>;
  },
};

export function MarkdownBody({ text, conversationId, readOnly }: {
  text: string;
  conversationId?: string;
  readOnly?: boolean;
}) {
  const [preview, setPreview] = useState<PreviewTarget | null>(null);
  return (
    <MarkdownLinks.Provider value={{ conversationId, readOnly, openPreview: setPreview }}>
      <ReactMarkdown
        urlTransform={(url, key) => key === "href" && conversationId && localReference(url) ? url : defaultUrlTransform(url)}
        remarkPlugins={[remarkGfm]}
        components={markdownComponents}
      >
        {text}
      </ReactMarkdown>
      {preview && conversationId && <LocalPreview conversationId={conversationId} reference={preview.reference}
        line={preview.line} returnFocus={preview.origin} onClose={() => setPreview(null)} />}
    </MarkdownLinks.Provider>
  );
}
