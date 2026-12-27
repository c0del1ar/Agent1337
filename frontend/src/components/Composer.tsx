import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  BoxIcon,
  ChevronRightIcon,
  FileTextIcon,
  FolderIcon,
  ImageIcon,
  ListIcon,
  PaperclipIcon,
  SendIcon,
  XIcon,
} from "./icons";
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
  conversationMentions,
  type AgentMode,
  type MentionInfo,
} from "../lib/wails";
import {
  completeMention,
  filterMentions,
  formatMentionSize,
  mentionKindLabel,
  parseMentionToken,
} from "../lib/mentions";
import {
  completeSlash,
  expandSlash,
  filterSlash,
  isSlashToken,
  parseSlash,
  type SlashCommand,
} from "../lib/slashCommands";
import { useAgentStore } from "../stores/agentStore";
import {
  getChatNavigationToken,
  getChatTurnToken,
  useChatStore,
} from "../stores/chatStore";
import {
  useOffensiveScopeHint,
  useOffensiveScopeBannerVisible,
  dismissOffensiveScopeBanner,
} from "../lib/offensiveScope";
import { OffensiveScopeHintChip } from "./OffensiveScopeHintChip";
import { AutonomySelector } from "./composer/AutonomySelector";
import { ModelFlyout } from "./composer/ModelFlyout";
import { modKeyLabel } from "../lib/platform";
import { errorText, toast } from "../stores/toastStore";

export interface ComposerProps {
  disabled: boolean;
  onEnsureConversation: () => Promise<string | null>;
  onOpenSettings?: () => void;
}

type ModeReadStatus = "loading" | "ready" | "error";
interface ModeReadView {
  convId: string | null;
  status: ModeReadStatus;
  error: string | null;
}

export function Composer({ disabled, onEnsureConversation, onOpenSettings }: ComposerProps) {
  const [value, setValue] = [useChatStore((s) => s.composerText), useChatStore((s) => s.setComposerText)];
  const attachments = useChatStore((s) => s.attachments);
  const addAttachment = useChatStore((s) => s.addAttachment);
  const removeAttachment = useChatStore((s) => s.removeAttachment);
  const streaming = useChatStore((s) => s.streaming);
  const setChatError = useChatStore((s) => s.setChatError);
  const activeConvId = useChatStore((s) => s.activeConvId);
  // Kelas offensive (ADR 0001): hint butuh-scope SEBELUM submit — gateway
  // pasti menolak panggilan kelas saat proyek belum memuat program scope.
  // Warning auto-dismiss setelah 5 detik atau dapat ditutup manual.
  const offensiveHint = useOffensiveScopeHint();
  // EmptyState owns the hint while the timeline is empty; Composer owns it
  // once messages/live turn exist — avoids duplicate chips/timers.
  const hasTimeline = useChatStore(
    (s) => s.messages.length > 0 || s.streaming || s.finalizing || s.loadingConv,
  );
  const showScopeBanner = useOffensiveScopeBannerVisible(5000, offensiveHint && hasTimeline);
  const queue = useChatStore((s) => s.queue);
  const setQueue = useChatStore((s) => s.setQueue);
  const dropQueued = useChatStore((s) => s.dropQueued);
  const [preview, setPreview] = useState<{ id: string; lines: string[] } | null>(null);
  // attachError: kegagalan attachment yang BUKAN user-cancel (mis. gambar
  // oversize) — tanpa ini, error backend menghilang diam-diam di catch.
  const [attachError, setAttachError] = useState<string | null>(null);
  const [modeError, setModeError] = useState<string | null>(null);
  const ref = useRef<HTMLTextAreaElement>(null);

  // Mode otonomi (PLAN/13): per-conversation, default standard.
  const mode = useChatStore((s) => s.autonomyMode);
  const setMode = useChatStore((s) => s.setAutonomyMode);

  // Slash command (PLAN/13 §5 #5): menu hanya terbuka selagi yang diketik
  // masih satu token nama, jadi Enter selalu berarti "selesai nama" di
  // sana dan "kirim" di mana-mana.
  const [slashIndex, setSlashIndex] = useState(0);
  const slashMatches = useMemo(() => (isSlashToken(value) ? filterSlash(value) : []), [value]);
  const slashOpen = slashMatches.length > 0;

  // Mention "@" (picker file): token aktif selagi "@..." masih satu
  // token tanpa spasi. Kandidat = himpunan tertutup attachment
  // percakapan (staged + riwayat) — sama persis dengan yang di-resolve
  // gateway, jadi apa yang di-insert picker selalu bisa dipakai.
  const mentionToken = useMemo(
    () => (slashOpen ? null : parseMentionToken(value)),
    [value, slashOpen],
  );
  const mentionQuery = mentionToken?.query ?? null;
  // Drill-in: query "chal/src/ma" → root "chal/src" (satu fetch per
  // root; filter daun dikerjakan lokal).
  const mentionRoot = useMemo(() => {
    if (mentionQuery === null) return "";
    const i = mentionQuery.lastIndexOf("/");
    return i >= 0 ? mentionQuery.slice(0, i) : "";
  }, [mentionQuery]);
  const [mentionItems, setMentionItems] = useState<MentionInfo[]>([]);
  const [mentionRootLoaded, setMentionRootLoaded] = useState<string | null>(null);
  const [mentionIndex, setMentionIndex] = useState(0);
  // Escape menutup picker untuk token yang sedang diketik (start token
  // sebagai kunci), tanpa menghapus teks.
  const [mentionDismissed, setMentionDismissed] = useState<number | null>(null);
  const mentionActive = mentionToken !== null && mentionDismissed !== mentionToken.start;
  const mentionMatches = useMemo(
    () => (mentionQuery === null ? [] : filterMentions(mentionItems, mentionQuery)),
    [mentionItems, mentionQuery],
  );
  const mentionOpen = mentionActive && mentionMatches.length > 0;
  // Kursor setelah insert mention (textarea controlled — posisi harus
  // di-set eksplisit setelah render).
  const [caretTarget, setCaretTarget] = useState<number | null>(null);
  // Satu fetch per root: generasi menaik membatalkan respons basi dan
  // mencegah request dobel selagi in-flight.
  const mentionFetchGen = useRef(0);
  const modeReqSeqRef = useRef<Map<string, number>>(new Map());
  const modeIntentRef = useRef<
    Map<string, { seq: number; mode: AgentMode; pending: boolean }>
  >(new Map());
  // Mode terakhir yang diketahui tersimpan/otoritatif per conversation.
  // Dipakai untuk rollback lokal bila write gagal dan rekonsiliasi baca
  // juga gagal, tanpa menganggap nilai optimis sudah tersimpan.
  const modePersistedRef = useRef<Map<string, AgentMode>>(new Map());
  const modeErrorRef = useRef<Map<string, string>>(new Map());
  // Status baca awal per conversation. Store default "standard" bukan
  // mode terkonfirmasi sampai AgentModeGet berhasil; status ini mencegah
  // UI menyajikan default sebagai mode tersimpan atau membuka selector
  // saat mode sebenarnya masih unknown.
  const modeReadStateRef = useRef<Map<string, { status: ModeReadStatus; error: string | null }>>(
    new Map(),
  );
  const modeReadGenRef = useRef<Map<string, number>>(new Map());
  const modeMountedRef = useRef(true);
  const [modeView, setModeView] = useState<ModeReadView>(() => ({
    convId: activeConvId,
    status: activeConvId ? "loading" : "ready",
    error: null,
  }));

  useEffect(() => {
    setSlashIndex(0);
  }, [value]);

  useEffect(() => {
    setMentionIndex(0);
  }, [mentionQuery]);

  useEffect(() => {
    if (mentionToken === null) {
      // Sesi picker berakhir (token selesai/dihapus): batalkan fetch
      // in-flight dan reset supaya pembukaan berikutnya segar.
      mentionFetchGen.current++;
      setMentionDismissed((prev) => (prev === null ? prev : null));
      setMentionRootLoaded((prev) => (prev === null ? prev : null));
      setMentionItems((prev) => (prev.length === 0 ? prev : []));
      return;
    }
    if (!mentionActive) return; // dismissed — jangan fetch ulang
    if (mentionRootLoaded === mentionRoot) return;
    const gen = ++mentionFetchGen.current;
    const root = mentionRoot;
    const convId = useChatStore.getState().activeConvId ?? "";
    const staged = useChatStore.getState().attachments.map((a) => a.id);
    conversationMentions(convId, root, staged)
      .then((items) => {
        if (mentionFetchGen.current !== gen) return;
        setMentionItems(items);
        setMentionRootLoaded(root);
      })
      .catch(() => {
        if (mentionFetchGen.current !== gen) return;
        setMentionItems([]);
        setMentionRootLoaded(root);
      });
  }, [mentionToken, mentionActive, mentionRoot, mentionRootLoaded]);

  useEffect(() => {
    if (caretTarget === null) return;
    const el = ref.current;
    if (el) {
      el.focus();
      el.setSelectionRange(caretTarget, caretTarget);
    }
    setCaretTarget(null);
  }, [caretTarget]);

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
    modeMountedRef.current = true;
    return () => {
      modeMountedRef.current = false;
    };
  }, []);

  const startModeRead = useCallback(
    (convId: string) => {
      const gen = (modeReadGenRef.current.get(convId) ?? 0) + 1;
      modeReadGenRef.current.set(convId, gen);
      const seqAtStart = modeReqSeqRef.current.get(convId) ?? 0;
      const persisted = modePersistedRef.current.get(convId);
      modeReadStateRef.current.set(convId, { status: "loading", error: null });
      if (useChatStore.getState().activeConvId === convId) {
        if (persisted) setMode(persisted);
        setModeView({ convId, status: "loading", error: null });
      }
      agentModeGet(convId)
        .then((next) => {
          if (!modeMountedRef.current) return;
          if (modeReadGenRef.current.get(convId) !== gen) return;
          if (useChatStore.getState().activeConvId !== convId) return;
          if ((modeReqSeqRef.current.get(convId) ?? 0) !== seqAtStart) return;
          if (modeIntentRef.current.get(convId)?.pending) return;
          modePersistedRef.current.set(convId, next);
          modeReadStateRef.current.set(convId, { status: "ready", error: null });
          const intent = modeIntentRef.current.get(convId);
          if (intent?.seq === seqAtStart) {
            modeIntentRef.current.set(convId, { ...intent, mode: next, pending: false });
          }
          setMode(next);
          setModeView({ convId, status: "ready", error: null });
        })
        .catch((err: unknown) => {
          if (!modeMountedRef.current) return;
          if (modeReadGenRef.current.get(convId) !== gen) return;
          if (useChatStore.getState().activeConvId !== convId) return;
          if ((modeReqSeqRef.current.get(convId) ?? 0) !== seqAtStart) return;
          if (modeIntentRef.current.get(convId)?.pending) return;
          const message = `Could not verify approval mode: ${errorText(err)}`;
          modeReadStateRef.current.set(convId, { status: "error", error: message });
          setModeView({ convId, status: "error", error: message });
        });
    },
    [setMode],
  );

  useEffect(() => {
    if (!activeConvId) {
      return;
    }
    const intent = modeIntentRef.current.get(activeConvId);
    if (intent?.pending) {
      // Mode write untuk conversation ini masih in-flight; tampilkan intent
      // terbaru dan jangan biarkan modeGet lama menimpanya.
      const readState = modeReadStateRef.current.get(activeConvId) ?? {
        status: "ready" as const,
        error: null,
      };
      setMode(intent.mode);
      setModeView({ convId: activeConvId, status: readState.status, error: readState.error });
      return;
    }
    const persisted = modePersistedRef.current.get(activeConvId);
    if (persisted) setMode(persisted);
    startModeRead(activeConvId);
  }, [activeConvId, setMode, startModeRead]);

  const retryModeRead = () => {
    const convId = useChatStore.getState().activeConvId;
    if (!convId) return;
    if (modeIntentRef.current.get(convId)?.pending) return;
    startModeRead(convId);
  };

  const markModeVerified = (convId: string) => {
    const state = modeReadStateRef.current.get(convId);
    if (state?.status === "ready" && !state.error) return;
    modeReadStateRef.current.set(convId, { status: "ready", error: null });
    if (useChatStore.getState().activeConvId === convId) {
      setModeView({ convId, status: "ready", error: null });
    }
  };

  useEffect(() => {
    setPreview(null);
    setAttachError(null);
    setModeError(activeConvId ? modeErrorRef.current.get(activeConvId) ?? null : null);
  }, [activeConvId]);

  const setModeErrorFor = (convId: string, message: string | null) => {
    if (message) modeErrorRef.current.set(convId, message);
    else modeErrorRef.current.delete(convId);
    if (useChatStore.getState().activeConvId === convId) setModeError(message);
  };

  const applyMode = (next: AgentMode) => {
    const convId = activeConvId;
    if (!convId) {
      setMode(next);
      return;
    }
    const verifiedAtStart = modeReadStateRef.current.get(convId)?.status === "ready";
    const seq = (modeReqSeqRef.current.get(convId) ?? 0) + 1;
    modeReqSeqRef.current.set(convId, seq);
    modeIntentRef.current.set(convId, { seq, mode: next, pending: true });
    setModeErrorFor(convId, null);
    if (verifiedAtStart) {
      // Conversation ini sudah punya mode terkonfirmasi: pertahankan
      // perilaku optimis + rollback/rekonsiliasi yang lama.
      setMode(next);
    } else {
      // Mode tersimpan belum diketahui. Jangan promosikan status ke
      // ready sebelum write benar-benar sukses; selector tetap unavailable
      // selama write pending.
      const persisted = modePersistedRef.current.get(convId);
      if (persisted) setMode(persisted);
      else setMode(next);
      // Batalkan pembacaan lama yang masih in-flight; status read baru
      // ditentukan oleh hasil write/rekonsiliasi eksplisit ini.
      modeReadGenRef.current.set(convId, (modeReadGenRef.current.get(convId) ?? 0) + 1);
      modeReadStateRef.current.set(convId, { status: "loading", error: null });
      if (useChatStore.getState().activeConvId === convId) {
        setModeView({ convId, status: "loading", error: null });
      }
    }
    agentModeSet(convId, next)
      .then((saved) => {
        if (modeReqSeqRef.current.get(convId) !== seq) return;
        modePersistedRef.current.set(convId, saved);
        const intent = modeIntentRef.current.get(convId);
        if (intent?.seq === seq) {
          modeIntentRef.current.set(convId, { seq, mode: saved, pending: false });
        }
        markModeVerified(convId);
        if (useChatStore.getState().activeConvId === convId) setMode(saved);
      })
      .catch((err: unknown) => {
        // Failure dari request lama diabaikan total: request yang lebih
        // baru sudah memiliki intent, dan rekonsiliasi lama tidak boleh
        // menimpanya.
        if (modeReqSeqRef.current.get(convId) !== seq) return;
        if (modeIntentRef.current.get(convId)?.seq !== seq) return;
        const failedIntent = modeIntentRef.current.get(convId);
        if (failedIntent?.seq === seq) {
          modeIntentRef.current.set(convId, { ...failedIntent, pending: false });
        }
        const writeDetail = errorText(err);
        setModeErrorFor(convId, `Could not change approval mode: ${writeDetail}`);
        toast.error("Could not change approval mode", writeDetail);

        // Rekonsiliasi: ambil mode yang benar-benar tersimpan. Hasilnya
        // hanya boleh diterapkan bila request gagal ini masih pemilik
        // intent terbaru DAN conversation-nya masih aktif.
        agentModeGet(convId)
          .then((persisted) => {
            if (modeReqSeqRef.current.get(convId) !== seq) return;
            if (modeIntentRef.current.get(convId)?.seq !== seq) return;
            modePersistedRef.current.set(convId, persisted);
            modeIntentRef.current.set(convId, { seq, mode: persisted, pending: false });
            markModeVerified(convId);
            if (useChatStore.getState().activeConvId === convId) setMode(persisted);
          })
          .catch((readErr: unknown) => {
            if (modeReqSeqRef.current.get(convId) !== seq) return;
            if (modeIntentRef.current.get(convId)?.seq !== seq) return;
            const fallback = modePersistedRef.current.get(convId) ?? "standard";
            modeIntentRef.current.set(convId, { seq, mode: fallback, pending: false });
            if (useChatStore.getState().activeConvId === convId) setMode(fallback);
            const readDetail = errorText(readErr);
            if (verifiedAtStart) {
              setModeErrorFor(
                convId,
                `Could not change approval mode (${writeDetail}); saved mode could not be confirmed: ${readDetail}`,
              );
            } else {
              const message = `Could not verify approval mode (${writeDetail}); saved mode could not be confirmed: ${readDetail}`;
              modeReadStateRef.current.set(convId, { status: "error", error: message });
              if (useChatStore.getState().activeConvId === convId) {
                setModeView({ convId, status: "error", error: message });
              }
              // Satu alert error dengan Retry; detail write sudah tercakup.
              setModeErrorFor(convId, null);
            }
          });
      });
  };

  const dismissModeError = () => {
    const convId = useChatStore.getState().activeConvId;
    if (convId) modeErrorRef.current.delete(convId);
    setModeError(null);
  };

  const openPreview = async (id: string) => {
    if (preview?.id === id) {
      setPreview(null);
      return;
    }
    const convId = activeConvId;
    try {
      const lines = await attachmentPreview(id);
      if (useChatStore.getState().activeConvId !== convId) return;
      setPreview({ id, lines });
    } catch {
      if (useChatStore.getState().activeConvId === convId) setPreview(null);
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

  // Pilih kandidat mention: file → "@ref " (token selesai); folder →
  // "@ref/" (drill-in, picker tetap terbuka memuat isi folder).
  const takeMention = (item: MentionInfo) => {
    const token = mentionToken;
    if (!token) return;
    const drill = item.dir;
    const ref = drill && !item.ref.endsWith("/") ? item.ref + "/" : item.ref;
    const { text, caret } = completeMention(value, token.start, ref, { space: !drill });
    setValue(text);
    setMentionIndex(0);
    setCaretTarget(caret);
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
        applyMode(outcome.mode);
        return;
      }
      if (outcome.kind === "error") {
        setValue("");
        setChatError(outcome.text);
        return;
      }
      text = outcome.text;
    }

    const startingConvId = useChatStore.getState().activeConvId;
    const submittedDraftText = value;
    const submittedAttachmentIds = attachments.map((a) => a.id);
    const convId = await onEnsureConversation();
    if (!convId) {
      if (useChatStore.getState().activeConvId === startingConvId) {
        setChatError("Failed to create conversation");
      }
      return;
    }
    let draftKey = startingConvId ?? "__new__";
    if (startingConvId === null && useChatStore.getState().activeConvId === convId) {
      draftKey = convId;
    }
    const modeVerified =
      startingConvId === null ||
      modeReadStateRef.current.get(convId)?.status === "ready";
    if (mode && modeVerified) {
      await agentModeSet(convId, mode).catch(() => undefined);
    }
    const stillActive = () => useChatStore.getState().activeConvId === convId;
    let turnToken = getChatTurnToken();
    // Optimis seketika: bubble user + indikator giliran tampil tanpa
    // menunggu round-trip chatSend atau delta pertama provider. Draft asli
    // tetap disimpan sampai backend mengonfirmasi send sukses.
    if (stillActive()) {
      useChatStore.getState().applyLocalUser(convId, text);
      useChatStore.getState().beginTurn(convId);
      turnToken = getChatTurnToken();
    }
    try {
      // Saat giliran lain berjalan backend mengantre, bukan menolak —
      // jadi bubble di sini akan cocok dengan riwayat setelah giliran
      // berjalan.
      await chatSend(convId, text, submittedAttachmentIds);
      // Konsumsi hanya snapshot draft yang dikirim, untuk percakapan asal.
      useChatStore.getState().consumeSubmittedDraft(draftKey, {
        text: submittedDraftText,
        attachmentIds: submittedAttachmentIds,
      });
    } catch (err) {
      if (stillActive() && getChatTurnToken() === turnToken) {
        useChatStore.getState().cancelPendingTurn();
        setChatError(String(err));
      }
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
    const convId = useChatStore.getState().activeConvId ?? "";
    const navToken = getChatNavigationToken();
    const ownsPicker = () =>
      (useChatStore.getState().activeConvId ?? "") === convId &&
      getChatNavigationToken() === navToken;
    try {
      // convID aktif disimpan untuk simetri binding; lampiran live-reference
      // menunjuk file/folder di path aslinya (tidak ada salinan).
      const a =
        kind === "folder"
          ? await attachmentPickFolder(convId)
          : await attachmentPick(kind, convId);
      if (a && ownsPicker()) addAttachment(a);
    } catch (err) {
      // user cancel: diam. Error nyata (mis. gambar oversize) ditampilkan
      // hanya bila picker masih milik percakapan/sesi yang sama.
      const msg = String(err).replace(/^Error:\s*/, "");
      if (msg && ownsPicker()) setAttachError(msg);
    }
  };

  const activeConfirmedMode = activeConvId
    ? modePersistedRef.current.get(activeConvId)
    : undefined;
  const activeModeView: ModeReadView = activeConvId
    ? modeView.convId === activeConvId
      ? modeView
      : { convId: activeConvId, status: "loading", error: null }
    : { convId: null, status: "ready", error: null };
  const modeReadStatus = activeModeView.status;
  const modeReadError = activeModeView.error;
  const modeSelectionReady = !activeConvId || modeReadStatus === "ready";
  const displayedMode: AgentMode | null = !activeConvId
    ? mode
    : activeConfirmedMode ?? (modeReadStatus === "ready" ? mode : null);

  return (
    <div className={`composer-bar ${displayedMode === "full" ? "composer-bar--full-access" : ""}`}>
      {queuedHere.length > 0 && (
        <div className="composer-queue">
          <span className="section-label">Queue ({queuedHere.length})</span>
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
              {a.kind === "sample" ? (
                <BoxIcon size={12} />
              ) : a.kind === "image" ? (
                <ImageIcon size={12} />
              ) : a.kind === "folder" ? (
                <FolderIcon size={12} />
              ) : (
                <PaperclipIcon size={12} />
              )}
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
      {activeConvId && modeReadStatus === "loading" && (
        <div className="composer-attachments">
          <span className="attach-chip" role="status">
            Checking approval mode…
          </span>
        </div>
      )}
      {activeConvId && modeReadStatus === "error" && modeReadError && (
        <div className="composer-attachments">
          <span className="attach-chip text-error" role="alert">
            {modeReadError}
            {activeConfirmedMode
              ? " Showing the last confirmed mode; it may be stale."
              : " Approval mode selection is disabled until the saved mode can be read."}
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={retryModeRead}
            >
              Retry
            </button>
          </span>
        </div>
      )}
      {attachError && (
        <div className="composer-attachments">
          <span className="attach-chip text-error" role="alert">
            {attachError}
            <button
              className="attach-remove"
              onClick={() => setAttachError(null)}
              aria-label="Dismiss attachment error"
            >
              <XIcon size={11} />
            </button>
          </span>
        </div>
      )}
      {modeError && (
        <div className="composer-attachments">
          <span className="attach-chip text-error" role="alert">
            {modeError}
            <button
              className="attach-remove"
              onClick={dismissModeError}
              aria-label="Dismiss mode error"
            >
              <XIcon size={11} />
            </button>
          </span>
        </div>
      )}
      {offensiveHint && hasTimeline && showScopeBanner && (
        <div className="composer-attachments">
          <OffensiveScopeHintChip onDismiss={dismissOffensiveScopeBanner} />
        </div>
      )}
      {preview && (
        <div className="attach-preview mono" role="dialog" aria-label="Attachment preview">
          <div className="attach-preview-head">
            <span className="section-label">
              Preview (first {preview.lines.length} lines)
            </span>
            <button
              className="icon-btn"
              onClick={() => setPreview(null)}
              aria-label="Close preview"
            >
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
      <div
        className={`composer ${displayedMode === "full" ? "composer--full-access" : ""}`}
        data-mode={displayedMode ?? "unknown"}
      >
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
          {mentionOpen && (
            <div className="mention-menu" role="listbox" aria-label="Mention files">
              <div className="mention-menu-header">
                <span className="mention-menu-title">
                  {mentionRoot ? "Files in " + mentionRoot + "/" : "Files in this conversation"}
                </span>
                <span className="mention-menu-sub">
                  Insert an exact file reference — the agent reads it by name
                </span>
              </div>
              {mentionMatches.map((m, i) => (
                <button
                  key={m.ref}
                  role="option"
                  aria-selected={i === mentionIndex}
                  className={"mention-item " + (i === mentionIndex ? "is-active" : "")}
                  onMouseEnter={() => setMentionIndex(i)}
                  onClick={() => takeMention(m)}
                >
                  <span
                    className={
                      "mention-item-icon mention-item-icon--" +
                      mentionKindLabel(m.kind, m.dir)
                    }
                  >
                    {m.dir || m.kind === "folder" ? (
                      <FolderIcon size={13} />
                    ) : m.kind === "image" ? (
                      <ImageIcon size={13} />
                    ) : m.kind === "targets" ? (
                      <ListIcon size={13} />
                    ) : m.kind === "sample" ? (
                      <BoxIcon size={13} />
                    ) : (
                      <FileTextIcon size={13} />
                    )}
                  </span>
                  <span className="mention-item-ref mono">@{m.ref}</span>
                  <span className="mention-item-meta">
                    {m.dir ? "folder" : formatMentionSize(m.sizeBytes)}
                  </span>
                  {m.dir && (
                    <span className="mention-item-chevron" aria-hidden="true">
                      <ChevronRightIcon size={12} />
                    </span>
                  )}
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
                : "Describe your task… (/ for commands, @ to mention files, or paste a local path)"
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
              if (mentionOpen) {
                if (e.key === "ArrowDown") {
                  e.preventDefault();
                  setMentionIndex((i) => (i + 1) % mentionMatches.length);
                  return;
                }
                if (e.key === "ArrowUp") {
                  e.preventDefault();
                  setMentionIndex((i) => (i - 1 + mentionMatches.length) % mentionMatches.length);
                  return;
                }
                if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey)) {
                  e.preventDefault();
                  takeMention(mentionMatches[mentionIndex] ?? mentionMatches[0]);
                  return;
                }
                if (e.key === "Escape") {
                  // Tutup picker tanpa menghapus teks; token dikunci
                  // lewat start supaya ketikan berikutnya tidak membuka
                  // ulang picker yang sama.
                  e.preventDefault();
                  if (mentionToken) setMentionDismissed(mentionToken.start);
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
          <div className="composer-controls-left">
            {modeSelectionReady ? (
              <AutonomySelector mode={mode} onSelectMode={applyMode} disabled={disabled} />
            ) : activeConfirmedMode !== undefined ? (
              <AutonomySelector
                mode={activeConfirmedMode}
                onSelectMode={applyMode}
                disabled
              />
            ) : (
              <button
                type="button"
                className="mode-trigger"
                disabled
                aria-label={
                  modeReadStatus === "loading"
                    ? "Checking agent mode"
                    : "Agent mode unavailable"
                }
                title={
                  modeReadStatus === "loading"
                    ? "Checking saved approval mode…"
                    : "Approval mode could not be verified"
                }
              >
                <span className="mode-trigger-label">
                  {modeReadStatus === "loading" ? "Checking mode…" : "Mode unavailable"}
                </span>
              </button>
            )}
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
          </div>
          <div className="composer-controls-right">
            <ModelFlyout onOpenSettings={onOpenSettings} disabled={disabled} />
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
      </div>
      <p className="composer-hint">
        <span className="mono">{modKeyLabel("P")}</span> palette ·{" "}
        <span className="mono">{modKeyLabel("G")}</span> approvals ·{" "}
        <span className="mono">{modKeyLabel("N")}</span> New chat · Enter to send · Shift+Enter
        newline · /slash commands · @ mention file
      </p>
    </div>
  );
}
