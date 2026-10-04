import { useEffect, useRef, useState } from "react";
import { BoxIcon, PaperclipIcon, SendIcon, XIcon } from "./icons";
import {
  agentModeGet,
  agentModeSet,
  attachmentPick,
  attachmentPreview,
  chatSend,
  chatStop,
  type AgentMode,
} from "../lib/wails";
import { useAgentStore } from "../stores/agentStore";
import { useChatStore } from "../stores/chatStore";

export interface ComposerProps {
  disabled: boolean;
  onEnsureConversation: () => Promise<string | null>;
}

const MODE_LABELS: Record<AgentMode, string> = {
  plan: "Plan",
  cautious: "Cautious",
  standard: "Standard",
  full: "Full Access",
};

const MODE_HINTS: Record<AgentMode, string> = {
  plan: "Tidak mengeksekusi apa pun — agent menyusun rencana saja",
  cautious: "Semua tool eksekusi minta persetujuan dulu",
  standard: "Perintah berisiko tinggi minta persetujuan",
  full: "Semua gate dilewati — audit tetap merekam",
};

export function Composer({ disabled, onEnsureConversation }: ComposerProps) {
  const [value, setValue] = [useChatStore((s) => s.composerText), useChatStore((s) => s.setComposerText)];
  const attachments = useChatStore((s) => s.attachments);
  const addAttachment = useChatStore((s) => s.addAttachment);
  const removeAttachment = useChatStore((s) => s.removeAttachment);
  const streaming = useChatStore((s) => s.streaming);
  const setSendError = useChatStore((s) => s.setSendError);
  const activeConvId = useChatStore((s) => s.activeConvId);
  const [preview, setPreview] = useState<{ id: string; lines: string[] } | null>(null);
  const ref = useRef<HTMLTextAreaElement>(null);

  // Mode otonomi (PLAN/13): per-conversation, default standard.
  const [mode, setMode] = useState<AgentMode>("standard");
  const [modeMenuOpen, setModeMenuOpen] = useState(false);
  const [confirmFull, setConfirmFull] = useState(false);

  useEffect(() => {
    if (!activeConvId) {
      setMode("standard");
      return;
    }
    agentModeGet(activeConvId).then(setMode).catch(() => undefined);
  }, [activeConvId]);

  const applyMode = (next: AgentMode) => {
    if (!activeConvId) return;
    setModeMenuOpen(false);
    setConfirmFull(false);
    setMode(next);
    agentModeSet(activeConvId, next).then(setMode).catch(() => undefined);
  };

  const chooseMode = (m: AgentMode) => {
    if (m === "full" && !confirmFull) {
      setConfirmFull(true);
      return;
    }
    applyMode(m);
  };

  const openPreview = async (id: string) => {
    if (preview?.id === id) {
      setPreview(null);
      return;
    }
    try {
      const lines = await attachmentPreview(id);
      setPreview({ id, lines });
    } catch {
      setPreview(null);
    }
  };

  // Autosize: tinggi mengikuti konten, maksimum 8 baris.
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 200)}px`;
  }, [value]);

  const submit = async () => {
    const text = value.trim();
    if (!text || disabled || streaming) return;
    const convId = await onEnsureConversation();
    if (!convId) {
      setSendError("Gagal membuat percakapan");
      return;
    }
    const ids = attachments.map((a) => a.id);
    try {
      useChatStore.getState().applyLocalUser(convId, text);
      await chatSend(convId, text, ids);
      setValue("");
      // Attachment dikonsumsi giliran ini.
      attachments.forEach((a) => removeAttachment(a.id));
    } catch (err) {
      setSendError(String(err));
    }
  };

  // Stop: batalkan giliran aktif + seluruh worker-nya (M-3 cancel-tree),
  // lalu sinkronkan pohon agen — event status bisa menyusul terlambat.
  const stop = () => {
    const convId = useChatStore.getState().activeConvId;
    if (!convId) return;
    chatStop(convId)
      .then(() => useAgentStore.getState().refresh(convId))
      .catch(() => undefined);
  };

  const pick = async (kind: "targets" | "sample") => {
    try {
      const a = await attachmentPick(kind);
      if (a) addAttachment(a);
    } catch {
      // user cancel / error dialog — abaikan
    }
  };

  return (
    <div className="composer-bar">
      {attachments.length > 0 && (
        <div className="composer-attachments">
          {attachments.map((a) => (
            <span
              key={a.id}
              className="attach-chip attach-chip--clickable"
              title={a.path}
              onClick={() => void openPreview(a.id)}
            >
              {a.kind === "sample" ? <BoxIcon size={12} /> : <PaperclipIcon size={12} />}
              <span className="mono">
                {a.filename}
                {a.kind === "sample"
                  ? ` · sample · ${(a.sizeBytes / 1024).toFixed(1)} KB`
                  : ` · ${a.lineCount.toLocaleString()} entries`}
              </span>
              <button
                className="attach-remove"
                onClick={() => removeAttachment(a.id)}
                aria-label={`Remove ${a.filename}`}
              >
                <XIcon size={11} />
              </button>
            </span>
          ))}
        </div>
      )}
      {preview && (
        <div className="attach-preview mono" role="dialog" aria-label="Attachment preview">
          <div className="attach-preview-head">
            <span className="section-label">Preview (first {preview.lines.length} lines)</span>
            <button className="icon-btn" onClick={() => setPreview(null)} aria-label="Close preview">×</button>
          </div>
          {preview.lines.map((l, i) => (
            <div key={i} className="log-line">{l || " "}</div>
          ))}
        </div>
      )}
      <div className="composer">
        <div className="mode-select">
          <button
            className={`mode-pill mode-pill--${mode}`}
            onClick={() => setModeMenuOpen((v) => !v)}
            title={`Mode: ${MODE_LABELS[mode]} — ${MODE_HINTS[mode]}`}
            aria-label={`Agent mode: ${MODE_LABELS[mode]}`}
            aria-expanded={modeMenuOpen}
          >
            {MODE_LABELS[mode]}
          </button>
          {modeMenuOpen && (
            <div className="mode-menu" role="menu" aria-label="Agent mode">
              {(Object.keys(MODE_LABELS) as AgentMode[]).map((m) => (
                <button
                  key={m}
                  className={`mode-item ${m === mode ? "is-active" : ""}`}
                  role="menuitem"
                  onClick={() => chooseMode(m)}
                >
                  <span className={`mode-dot mode-pill--${m}`}>{MODE_LABELS[m]}</span>
                  <span className="mode-hint">{MODE_HINTS[m]}</span>
                </button>
              ))}
              {confirmFull && (
                <div className="mode-confirm" role="alertdialog" aria-label="Confirm full access">
                  Agent dapat menjalankan apa pun — termasuk perintah destruktif — tanpa
                  bertanya. Audit tetap merekam. Lanjut?
                  <div>
                    <button className="btn btn--danger" onClick={() => applyMode("full")}>
                      Confirm Full Access
                    </button>
                    <button className="btn btn--ghost" onClick={() => setConfirmFull(false)}>
                      Cancel
                    </button>
                  </div>
                </div>
              )}
            </div>
          )}
        </div>
        <button
          className="icon-btn"
          onClick={() => void pick("targets")}
          title="Attach target list"
          aria-label="Attach target list"
        >
          <PaperclipIcon />
        </button>
        <button
          className="icon-btn"
          onClick={() => void pick("sample")}
          title="Attach sample file (for file tools: file_identify, strings_extract, ...)"
          aria-label="Attach sample file"
        >
          <BoxIcon />
        </button>
        <textarea
          ref={ref}
          id="chat-composer-input"
          className="composer-input"
          placeholder={streaming ? "Assistant is working…" : "Describe your task… (Ctrl+K)"}
          rows={1}
          value={value}
          disabled={disabled || streaming}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => {
            if ((e.key === "Enter" && !e.shiftKey) || ((e.ctrlKey || e.metaKey) && e.key === "Enter")) {
              e.preventDefault();
              void submit();
            }
          }}
          aria-label="Message"
        />
        {streaming ? (
          <button
            className="btn-stop"
            onClick={stop}
            title="Stop the turn and cancel all its workers"
            aria-label="Stop"
          >
            ■
          </button>
        ) : (
          <button
            className="btn-send"
            onClick={() => void submit()}
            disabled={disabled || value.trim().length === 0}
            title="Send (Enter)"
            aria-label="Send message"
          >
            <SendIcon />
          </button>
        )}
      </div>
      <p className="composer-hint">
        Enter to send · Shift+Enter for a new line — chat drives the scan tools;
        tasks run locally with live progress.
      </p>
    </div>
  );
}
