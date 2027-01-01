import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useId, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import ReactMarkdown, { defaultUrlTransform, type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { CheckIcon, CopyIcon } from "./icons";
import { chatChoosePreview, chatDraftAttachmentPreview, chatOpenPreview, chatPreview, type ChatFilePreview } from "../lib/wails";
import { useFocusTrap } from "../lib/focusTrap";
import { OpenChatPreview, type PreviewTarget } from "./chat/PreviewWorkspace";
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

export function LocalPreview({
  conversationId, reference, line, attachmentName, draftOwnerConversationId, onClose, origin, docked = false,
}: PreviewTarget & { onClose: () => void; docked?: boolean }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const closeButton = useRef<HTMLButtonElement>(null);
  const lineRef = useRef<HTMLElement | null>(null);
  const bodyRef = useRef<HTMLDivElement>(null);
  const titleId = useId();
  const [preview, setPreview] = useState<ChatFilePreview | null>(null);
  const [lineTarget, setLineTarget] = useState(line);
  const [pending, setPending] = useState(true);
  const [choosingFile, setChoosingFile] = useState(false);
  const filePickerOpen = useRef(false);
  const [openPending, setOpenPending] = useState(false);
  const [error, setError] = useState("");
  const [openError, setOpenError] = useState("");
  const alive = useRef(false);

  useFocusTrap(dialog, !docked);

  useLayoutEffect(() => {
    const modal = dialog.current;
    modal?.showModal?.();
    closeButton.current?.focus();
    return () => modal?.close?.();
  }, [docked]);

  useEffect(() => {
    alive.current = true;
    let current = true;
    const request = draftOwnerConversationId === undefined
      ? chatPreview(conversationId, reference)
      : chatDraftAttachmentPreview(draftOwnerConversationId, reference);
    request.then((file) => {
      if (current) setPreview(file);
    }).catch(() => {
      if (current) setError(attachmentName
        ? "This attachment is unavailable or cannot be previewed."
        : "This link could not be opened from the conversation. You can choose the file yourself.");
    }).finally(() => {
      if (current) setPending(false);
    });
    return () => {
      current = false;
      alive.current = false;
    };
  }, [conversationId, reference, attachmentName, draftOwnerConversationId]);

  useEffect(() => {
    const body = bodyRef.current;
    const anchor = lineRef.current;
    if (body && anchor) {
      body.scrollTop += anchor.getBoundingClientRect().top - body.getBoundingClientRect().top - body.clientHeight / 2;
    }
  }, [preview, lineTarget, docked]);

  const choose = async (opener: HTMLButtonElement) => {
    if (filePickerOpen.current) return;
    filePickerOpen.current = true;
    setChoosingFile(true);
    let focusTarget: HTMLElement | null = opener;
    try {
      const chosen = await chatChoosePreview(conversationId);
      if (chosen && alive.current) {
        setPreview(chosen);
        setLineTarget(undefined);
        setError("");
        focusTarget = bodyRef.current;
      }
    } catch {
      if (alive.current) setError("Could not preview the selected file.");
    } finally {
      filePickerOpen.current = false;
      if (alive.current) {
        setChoosingFile(false);
        const focused = document.activeElement;
        if (focused === opener || focused === document.body || focused === document.documentElement) {
          focusTarget?.focus({ preventScroll: true });
        }
      }
    }
  };

  const openExternally = async () => {
    setOpenError("");
    setOpenPending(true);
    try {
      await chatOpenPreview(conversationId, reference);
    } catch {
      if (alive.current) setOpenError("Could not open this PDF. It may have moved or become unavailable.");
    } finally {
      if (alive.current) setOpenPending(false);
    }
  };

  const close = () => {
    dialog.current?.close?.();
    onClose();
    if (origin.isConnected) origin.focus();
  };
  const onEscape = (event: React.KeyboardEvent) => {
    if (event.key !== "Escape") return;
    event.preventDefault();
    event.stopPropagation();
    close();
  };

  const content = (
    <>
      <header>
        <h2 id={titleId}>{preview?.name ?? attachmentName ?? "File preview"}</h2>
        <button ref={closeButton} type="button" className="chat-error-btn" aria-label="Close file preview" onClick={close}>Close</button>
      </header>
      <div className="chat-file-preview-body" ref={bodyRef} tabIndex={0} role="region" aria-label="File content">
        {pending && <p role="status">Loading preview…</p>}
        {error && <p role="alert">{error}</p>}
        {error && !pending && !attachmentName && (
          <button type="button" className="chat-error-btn" aria-disabled={choosingFile}
            onClick={(event) => void choose(event.currentTarget)}>Choose file</button>
        )}
        {preview && (
          <>
            {preview.truncated && <p role="status">Showing the first 256 KiB.</p>}
            {preview.format === "image" && <img src={preview.image} alt={preview.name} />}
            {preview.format === "unsupported" && (
              <>
                <p>This file format has no in-app preview.</p>
                {typeof preview.sizeBytes === "number" && (
                  <p className="chat-preview-size">{preview.sizeBytes.toLocaleString()} bytes</p>
                )}
                {preview.externalOpen && draftOwnerConversationId === undefined && (
                  <button type="button" className="chat-error-btn" disabled={openPending}
                    onClick={() => void openExternally()}>{openPending ? "Opening…" : "Open PDF in system viewer"}</button>
                )}
                {openError && <p role="alert">{openError}</p>}
              </>
            )}
            {preview.format === "markdown" && !lineTarget && <MarkdownBody text={preview.text ?? ""} readOnly />}
            {(preview.format === "text" || (preview.format === "markdown" && lineTarget)) && (
              lineTarget ? <pre>{(preview.text ?? "").split("\n").map((value, idx) => (
                <span key={idx} className={idx + 1 === lineTarget ? "chat-preview-highlight" : undefined}
                  ref={idx + 1 === lineTarget ? lineRef : undefined}>
                  {idx + 1}  {value}{"\n"}
                </span>
              ))}</pre> : <pre>{preview.text}</pre>
            )}
          </>
        )}
      </div>
    </>
  );
  if (docked) {
    return <aside className="chat-file-inspector" aria-labelledby={titleId} onKeyDown={onEscape}>{content}</aside>;
  }
  return createPortal(
    <dialog ref={dialog} className="chat-file-preview" aria-labelledby={titleId}
      onCancel={(event) => { event.preventDefault(); close(); }} onKeyDown={onEscape}>
      {content}
    </dialog>,
    document.body,
  );
}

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
    if (target && conversationId) {
      return <button className="chat-file-link" type="button"
        onClick={(event) => openPreview?.({ ...target, conversationId, origin: event.currentTarget })}>{children}</button>;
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
  const openWorkspace = useContext(OpenChatPreview);
  const [preview, setPreview] = useState<PreviewTarget | null>(null);
  return (
    <MarkdownLinks.Provider value={{ conversationId, readOnly, openPreview: openWorkspace ?? setPreview }}>
      <ReactMarkdown
        urlTransform={(url, key) => key === "href" && conversationId && localReference(url) ? url : defaultUrlTransform(url)}
        remarkPlugins={[remarkGfm]}
        components={markdownComponents}
      >
        {text}
      </ReactMarkdown>
      {preview && preview.conversationId === conversationId && (
        <LocalPreview key={JSON.stringify([preview.conversationId, preview.reference, preview.line])}
          {...preview} onClose={() => setPreview(null)} />
      )}
    </MarkdownLinks.Provider>
  );
}
