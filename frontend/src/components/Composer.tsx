import { useEffect, useMemo, useRef, useState } from "react";
import { BoxIcon, FolderIcon, ImageIcon, PaperclipIcon, SendIcon, XIcon } from "./icons";
import {
  agentModeGet,
  agentModeSet,
  attachmentPick,
  attachmentPickFolder,
  attachmentPreview,
  chatQueueList,
  chatQueueRemove,
  chatSend,
  chatStop,
  type AgentMode,
} from "../lib/wails";
import {
  completeSlash,
  expandSlash,
  filterSlash,
  isSlashToken,
  parseSlash,
  type SlashCommand,
} from "../lib/slashCommands";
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
  const queue = useChatStore((s) => s.queue);
  const setQueue = useChatStore((s) => s.setQueue);
  const dropQueued = useChatStore((s) => s.dropQueued);
  const [preview, setPreview] = useState<{ id: string; lines: string[] } | null>(null);
  // attachError: kegagalan attachment yang BUKAN user-cancel (mis. gambar
  // oversize) — tanpa ini, error backend menghilang diam-diam di catch.
  const [attachError, setAttachError] = useState<string | null>(null);
  const ref = useRef<HTMLTextAreaElement>(null);

  // Mode otonomi (PLAN/13): per-conversation, default standard.
  const [mode, setMode] = useState<AgentMode>("standard");
  const [modeMenuOpen, setModeMenuOpen] = useState(false);
  const [confirmFull, setConfirmFull] = useState(false);
  const modeSelectRef = useRef<HTMLDivElement>(null);

  // Slash command (PLAN/13 §5 #5): menu hanya terbuka selagi yang diketik
  // masih satu token nama, jadi Enter selalu berarti "selesai nama" di
  // sana dan "kirim" di mana-mana.
  const [slashIndex, setSlashIndex] = useState(0);
  const slashMatches = useMemo(() => (isSlashToken(value) ? filterSlash(value) : []), [value]);
  const slashOpen = slashMatches.length > 0;

  useEffect(() => {
    setSlashIndex(0);
  }, [value]);

  // Click outside and Escape handler for mode select menu
  useEffect(() => {
    if (!modeMenuOpen) return;
    const handleClickOutside = (e: MouseEvent) => {
      if (modeSelectRef.current && !modeSelectRef.current.contains(e.target as Node)) {
        setModeMenuOpen(false);
        setConfirmFull(false);
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setModeMenuOpen(false);
        setConfirmFull(false);
      }
    };
    window.addEventListener("mousedown", handleClickOutside);
    window.addEventListener("keydown", handleKeyDown);
    return () => {
      window.removeEventListener("mousedown", handleClickOutside);
      window.removeEventListener("keydown", handleKeyDown);
    };
  }, [modeMenuOpen]);

  // Antrean global per runtime, tapi UI hanya menampilkan antrean
  // percakapan yang sedang dibuka. Setelah reload event chat:queue sudah
  // terlewat, jadi daftar diambil ulang sekali.
  const queuedHere = useMemo(
    () => queue.filter((q) => q.convId === activeConvId).sort((a, b) => a.position - b.position),
    [queue, activeConvId],
  );

  useEffect(() => {
    chatQueueList()
      .then(setQueue)
      .catch(() => undefined);
  }, [setQueue]);

  useEffect(() => {
    if (!activeConvId) {
      return;
    }
    agentModeGet(activeConvId).then(setMode).catch(() => undefined);
  }, [activeConvId]);

  const applyMode = (next: AgentMode) => {
    setModeMenuOpen(false);
    setConfirmFull(false);
    setMode(next);
    if (activeConvId) {
      agentModeSet(activeConvId, next).then(setMode).catch(() => undefined);
    }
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

  // Autosize: when empty or first rendered, stay strictly compact (28px base height).
  // Only expand when content exceeds a single line, up to maximum 200px.
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (!value || value.length === 0) {
      el.style.height = "28px";
      return;
    }
    el.style.height = "auto";
    el.style.height = `${Math.min(Math.max(el.scrollHeight, 28), 200)}px`;
  }, [value]);

  const takeSlash = (cmd: SlashCommand) => {
    setValue(completeSlash(cmd));
    setSlashIndex(0);
    ref.current?.focus();
  };

  const cancelQueued = (id: string) => {
    // Optimis: chip hilang seketika, daftar penuh dikembalikan backend
    // kalau pemanggilannya gagal.
    dropQueued(id);
    chatQueueRemove(id).catch(() => {
      chatQueueList()
        .then(setQueue)
        .catch(() => undefined);
    });
  };

  const submit = async () => {
    let text = value.trim();
    if (!text || disabled) return;

    const parsed = parseSlash(text);
    if (parsed) {
      const outcome = expandSlash(parsed.name, parsed.arg);
      if (outcome.kind === "stop") {
        setValue("");
        stop();
        return;
      }
      if (outcome.kind === "mode") {
        setValue("");
        chooseMode(outcome.mode);
        return;
      }
      if (outcome.kind === "error") {
        setValue("");
        setSendError(outcome.text);
        return;
      }
      text = outcome.text;
    }

    const convId = await onEnsureConversation();
    if (!convId) {
      setSendError("Gagal membuat percakapan");
      return;
    }
    if (mode) {
      await agentModeSet(convId, mode).catch(() => undefined);
    }
    const ids = attachments.map((a) => a.id);
    // Optimis seketika: bubble user + indikator giliran tampil tanpa
    // menunggu round-trip chatSend atau delta pertama provider.
    useChatStore.getState().applyLocalUser(convId, text);
    useChatStore.getState().beginTurn(convId);
    setValue("");
    try {
      // Saat giliran lain berjalan backend mengantre, bukan menolak —
      // jadi bubble di sini akan cocok dengan riwayat setelah giliran
      // berjalan.
      await chatSend(convId, text, ids);
      // Attachment dikonsumsi giliran ini.
      attachments.forEach((a) => removeAttachment(a.id));
    } catch (err) {
      useChatStore.getState().cancelPendingTurn();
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

  const pick = async (kind: "auto" | "folder") => {
    try {
      // convID aktif disimpan untuk simetri binding; lampiran live-reference
      // menunjuk file/folder di path aslinya (tidak ada salinan).
      const convId = useChatStore.getState().activeConvId ?? "";
      const a =
        kind === "folder"
          ? await attachmentPickFolder(convId)
          : await attachmentPick(kind, convId);
      if (a) addAttachment(a);
    } catch (err) {
      // user cancel: diam. Error nyata (mis. gambar oversize) ditampilkan.
      const msg = String(err).replace(/^Error:\s*/, "");
      if (msg) setAttachError(msg);
    }
  };

  return (
    <div className="composer-bar">
      {queuedHere.length > 0 && (
        <div className="composer-queue">
          <span className="section-label">Antrean ({queuedHere.length})</span>
          {queuedHere.map((q) => (
            <span key={q.id} className="queue-chip" title={q.text}>
              <span className="queue-pos mono">{q.position}</span>
              <span className="queue-text">{q.text}</span>
              <button
                className="attach-remove"
                onClick={() => cancelQueued(q.id)}
                aria-label={"Cancel queued message " + q.position}
              >
                <XIcon size={11} />
              </button>
            </span>
          ))}
        </div>
      )}
      {attachments.length > 0 && (
        <div className="composer-attachments">
          {attachments.map((a) => (
            <span
              key={a.id}
              className="attach-chip attach-chip--clickable"
              title={a.path}
              onClick={() => void openPreview(a.id)}
            >
              {a.kind === "sample" ? <BoxIcon size={12} /> : a.kind === "image" ? <ImageIcon size={12} /> : a.kind === "folder" ? <FolderIcon size={12} /> : <PaperclipIcon size={12} />}
              <span className="mono">
                {a.filename}
                {a.kind === "sample"
                  ? " · sample · " + (a.sizeBytes / 1024).toFixed(1) + " KB"
                  : a.kind === "image"
                  ? " · image · " + (a.sizeBytes / 1024).toFixed(1) + " KB"
                  : a.kind === "folder"
                  ? " · folder"
                  : " · " + a.lineCount.toLocaleString() + " entries"}
              </span>
              <button
                className="attach-remove"
                onClick={() => removeAttachment(a.id)}
                aria-label={"Remove " + a.filename}
              >
                <XIcon size={11} />
              </button>
            </span>
          ))}
        </div>
      )}
      {attachError && (
        <div className="composer-attachments">
          <span className="attach-chip text-error" role="alert">
            {attachError}
            <button className="attach-remove" onClick={() => setAttachError(null)} aria-label="Dismiss attachment error">
              <XIcon size={11} />
            </button>
          </span>
        </div>
      )}
      {preview && (
        <div className="attach-preview mono" role="dialog" aria-label="Attachment preview">
          <div className="attach-preview-head">
            <span className="section-label">
              Preview (first {preview.lines.length} lines)
            </span>
            <button className="icon-btn" onClick={() => setPreview(null)} aria-label="Close preview">
              ×
            </button>
          </div>
          {preview.lines.map((l, i) => (
            <div key={i} className="log-line">
              {l || " "}
            </div>
          ))}
        </div>
      )}
      <div className="composer">
        <div className="composer-input-wrap">
          {slashOpen && (
            <div className="slash-menu" role="listbox" aria-label="Slash commands">
              {slashMatches.map((c, i) => (
                <button
                  key={c.name}
                  role="option"
                  aria-selected={i === slashIndex}
                  className={"slash-item " + (i === slashIndex ? "is-active" : "")}
                  onMouseEnter={() => setSlashIndex(i)}
                  onClick={() => takeSlash(c)}
                >
                  <span className="slash-name">/{c.name}</span>
                  {c.placeholder && <span className="slash-arg">{c.placeholder}</span>}
                  <span className="slash-hint">{c.hint}</span>
                </button>
              ))}
            </div>
          )}
          <textarea
            ref={ref}
            id="chat-composer-input"
            className="composer-input"
            placeholder={
              streaming
                ? "Assistant is working — anything you type is queued…"
                : "Describe your task… (/ for commands, Ctrl+K)"
            }
            rows={1}
            value={value}
            disabled={disabled}
            onChange={(e) => setValue(e.target.value)}
            onKeyDown={(e) => {
              if (slashOpen) {
                if (e.key === "ArrowDown") {
                  e.preventDefault();
                  setSlashIndex((i) => (i + 1) % slashMatches.length);
                  return;
                }
                if (e.key === "ArrowUp") {
                  e.preventDefault();
                  setSlashIndex((i) => (i - 1 + slashMatches.length) % slashMatches.length);
                  return;
                }
                if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey)) {
                  e.preventDefault();
                  takeSlash(slashMatches[slashIndex] ?? slashMatches[0]);
                  return;
                }
                if (e.key === "Escape") {
                  e.preventDefault();
                  setValue("");
                  return;
                }
              }
              if (
                (e.key === "Enter" && !e.shiftKey) ||
                ((e.ctrlKey || e.metaKey) && e.key === "Enter")
              ) {
                e.preventDefault();
                void submit();
              }
            }}
            aria-label="Message"
          />
        </div>
        <div className="composer-controls">
          <div className="mode-select" ref={modeSelectRef}>
            <button
              type="button"
              className={"mode-pill mode-pill--" + mode}
              onClick={() => setModeMenuOpen((v) => !v)}
              title={"Approval mode: " + MODE_LABELS[mode] + " — " + MODE_HINTS[mode]}
              aria-label={"Agent mode: " + MODE_LABELS[mode]}
              aria-expanded={modeMenuOpen}
            >
              {MODE_LABELS[mode]}
            </button>
            {modeMenuOpen && (
              <div className="mode-menu" role="menu" aria-label="Agent mode">
                {(Object.keys(MODE_LABELS) as AgentMode[]).map((m) => (
                  <button
                    key={m}
                    type="button"
                    className={"mode-item " + (m === mode ? "is-active" : "")}
                    role="menuitem"
                    onClick={() => chooseMode(m)}
                  >
                    <span className={"mode-dot mode-pill--" + m}>{MODE_LABELS[m]}</span>
                    <span className="mode-hint">{MODE_HINTS[m]}</span>
                  </button>
                ))}
                {confirmFull && (
                  <div className="mode-confirm" role="alertdialog" aria-label="Confirm full access">
                    Agent dapat menjalankan apa pun — termasuk perintah destruktif — tanpa bertanya. Audit
                    tetap merekam. Lanjut?
                    <div>
                      <button
                        type="button"
                        className="btn btn--danger"
                        onClick={() => applyMode("full")}
                      >
                        Confirm Full Access
                      </button>
                      <button
                        type="button"
                        className="btn btn--ghost"
                        onClick={() => setConfirmFull(false)}
                      >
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
            onClick={() => void pick("auto")}
            title="Attach file — image, target list, or sample (auto-detected); the agent reads it in place, by its filename"
            aria-label="Attach file"
          >
            <PaperclipIcon />
          </button>
          <button
            className="icon-btn"
            onClick={() => void pick("folder")}
            title="Attach working folder — the agent can list, read, and (with your approval) edit files inside it for this task"
            aria-label="Attach working folder"
          >
            <FolderIcon />
          </button>
          <div className="composer-controls-spacer" aria-hidden="true" />
          {streaming && (
            <button
              className="btn-stop"
              onClick={stop}
              title="Stop the turn and cancel all its workers"
              aria-label="Stop"
            >
              ■
            </button>
          )}
          <button
            className="btn-send"
            onClick={() => void submit()}
            disabled={disabled || value.trim().length === 0}
            title={streaming ? "Send (queued after this turn)" : "Send (Enter)"}
            aria-label="Send message"
          >
            <SendIcon />
          </button>
        </div>
      </div>
      <p className="composer-hint">
        Enter to send · Shift+Enter for a new line · /slash for commands — chat drives the scan tools;
        tasks run locally with live progress.
      </p>
    </div>
  );
}
