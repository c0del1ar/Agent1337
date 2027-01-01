import { useCallback, useContext, useEffect, useId, useMemo, useRef, useState } from "react";
import {
  BoxIcon,
  ChevronRightIcon,
  FileTextIcon,
  FolderIcon,
  ImageIcon,
  LinkIcon,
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
  chatReleaseDraftAttachmentPreview,
  chatQueueList,
  chatQueueRemove,
  chatSubmit,
  chatSkills,
  type ChatSkillInfo,
  type AttachmentInfo,
  type MessageInput,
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
  SLASH_COMMANDS,
  completeSlash,
  expandSlash,
  filterSlash,
  isSlashToken,
  parseSlash,
  type SlashCommand,
} from "../lib/slashCommands";
import { useAgentStore } from "../stores/agentStore";
import { useProviderStore } from "../stores/providerStore";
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
import { ComposerAttachment } from "./composer/ComposerAttachment";
import { OpenChatPreview } from "./chat/PreviewWorkspace";
import { ModelFlyout } from "./composer/ModelFlyout";
import { chatInputBytes } from "../lib/chatInputText";
import { isCompositionKey } from "../lib/keyboard";
import { modKeyLabel } from "../lib/platform";
import { errorText, toast } from "../stores/toastStore";

export interface ComposerProps {
  disabled: boolean;
  onEnsureConversation: () => Promise<string | null>;
  onOpenSettings?: () => void;
  onManageSkills?: () => void;
}

type ModeReadStatus = "loading" | "ready" | "error";
interface ModeReadView {
  convId: string | null;
  status: ModeReadStatus;
  error: string | null;
}

// The backend enforces the same limit in validateChatInputs.
const FILE_EXCERPTS_LIMIT_BYTES = 24 * 1024;

function releaseDraftPreview(attachment: AttachmentInfo) {
  if (attachment.draftPreviewConversationId !== undefined) {
    void chatReleaseDraftAttachmentPreview(attachment.draftPreviewConversationId, attachment.id).catch(() => undefined);
  }
}

export function Composer({ disabled, onEnsureConversation, onOpenSettings, onManageSkills }: ComposerProps) {
  const [value, setValue] = [useChatStore((s) => s.composerText), useChatStore((s) => s.setComposerText)];
  const attachments = useChatStore((s) => s.attachments);
  const openChatPreview = useContext(OpenChatPreview);
  const imageInput = useProviderStore((s) => s.info?.imageInput);
  const imageUnsupported = imageInput === "unsupported";
  const blockedImage = imageUnsupported && attachments.some((item) => item.kind === "image" && item.referenceOnly === false);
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
  // attachError: kegagalan attachment yang BUKAN user-cancel (mis. gambar
  // oversize) — tanpa ini, error backend menghilang diam-diam di catch.
  const [attachError, setAttachError] = useState<string | null>(null);
  const [pickingAttachment, setPickingAttachment] = useState(false);
  const attachmentPickerOpen = useRef(false);
  const [modeError, setModeError] = useState<string | null>(null);
  const ref = useRef<HTMLTextAreaElement>(null);
  const composing = useRef(false);

  // Mode otonomi (PLAN/13): per-conversation, default standard.
  const mode = useChatStore((s) => s.autonomyMode);
  const setMode = useChatStore((s) => s.setAutonomyMode);

  // Slash command (PLAN/13 §5 #5): menu hanya terbuka selagi yang diketik
  // masih satu token nama, jadi Enter selalu berarti "selesai nama" di
  // sana dan "kirim" di mana-mana.
  const [slashIndex, setSlashIndex] = useState(0);
  const [dismissedSlash, setDismissedSlash] = useState("");
  const slashMatches = useMemo(() => (isSlashToken(value) ? filterSlash(value) : []), [value]);
  const slashOpen = slashMatches.length > 0 && dismissedSlash !== value;

  const pendingWorkspaceId = useChatStore((s) => s.pendingWorkspaceId);
  const skillScope = JSON.stringify([activeConvId, pendingWorkspaceId]);
  const [skillView, setSkillView] = useState<{ scope: string; items: ChatSkillInfo[]; error?: boolean } | null>(null);
  const [dismissedSkill, setDismissedSkill] = useState("");
  const [skillIndex, setSkillIndex] = useState(0);
  const chosenSkills = useRef(new Map<string, string>());
  const skillToken = /^\$([a-z0-9][a-z0-9._-]*)?$/i.exec(value.trimStart());
  const skillOpen = Boolean(skillToken) && dismissedSkill !== value;
  const listedSkills = skillView?.scope === skillScope ? skillView.items : [];
  const skillMatches = listedSkills.filter((item) =>
    item.name.toLowerCase().startsWith(skillToken?.[1]?.toLowerCase() ?? ""));
  useEffect(() => {
    if (!skillOpen) return;
    let current = true;
    setSkillView(null);
    chatSkills(activeConvId ?? "", pendingWorkspaceId ?? "").then(
      (items) => { if (current) setSkillView({ scope: skillScope, items }); },
      () => { if (current) setSkillView({ scope: skillScope, items: [], error: true }); },
    );
    return () => { current = false; };
  }, [activeConvId, pendingWorkspaceId, skillOpen, skillScope]);

  // Mention "@" (picker file): token aktif selagi "@..." masih satu
  // token tanpa spasi. Kandidat = himpunan tertutup attachment
  // percakapan (staged + riwayat) — sama persis dengan yang di-resolve
  // gateway, jadi apa yang di-insert picker selalu bisa dipakai.
  const mentionToken = useMemo(
    () => (slashOpen || skillOpen ? null : parseMentionToken(value)),
    [value, slashOpen, skillOpen],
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
  const mentionListId = useId();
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
    const staged = useChatStore.getState().attachments.filter((a) => a.kind !== "paste").map((a) => a.id);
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

  const removeStagedAttachment = (attachment: AttachmentInfo) => {
    removeAttachment(attachment.id);
    releaseDraftPreview(attachment);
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
    const insertion = completeSlash(cmd);
    setDismissedSlash(insertion);
    setValue(insertion);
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

  const takeSkill = (skill: ChatSkillInfo) => {
    const insertion = "$" + skill.name + " ";
    chosenSkills.current.set(skillScope, skill.name);
    setValue(insertion);
    setCaretTarget(insertion.length);
  };

  const cancelQueued = async (id: string) => {
    try {
      if (await chatQueueRemove(id)) {
        dropQueued(id);
      } else {
        setQueue(await chatQueueList());
      }
    } catch {
      setChatError("Could not cancel the queued message.");
    }
  };

  const setAttachmentReference = useChatStore((state) => state.setAttachmentReference);
  const { inputs, fileExcerptBytes, hasFileExcerpt } = useMemo(() => {
    let fileExcerptBytes = 0;
    let hasFileExcerpt = false;
    const inputs = attachments.map((a): MessageInput => {
      if (a.kind === "paste") return { id: a.id, name: "Pasted text", kind: "paste", text: a.excerpt };
      if (a.excerpt) {
        hasFileExcerpt = true;
        if (!a.referenceOnly) {
          fileExcerptBytes += chatInputBytes(a.excerpt);
          return { id: a.id, name: a.filename, kind: "excerpt", text: a.excerpt, truncated: a.excerptTruncated };
        }
      }
      if (a.kind === "image" && a.referenceOnly === false) {
        return { id: a.id, name: a.filename, kind: "image" };
      }
      return { id: a.id, name: a.filename, kind: "reference" };
    });
    return { inputs, fileExcerptBytes, hasFileExcerpt };
  }, [attachments]);
  const bytesOverLimit = fileExcerptBytes - FILE_EXCERPTS_LIMIT_BYTES;
  const excerptsOverLimit = bytesOverLimit > 0;
  const excerptBudgetError = useId();
  const canSubmit = Boolean(value.trim() || attachments.some((attachment) => attachment.kind === "paste"));

  const pendingSubmissions = useRef(new Set<string>());
  const submissionIDs = useRef(new Map<string, string>());
  const latestSubmit = useRef(0);
  const draftFingerprint = JSON.stringify([value, attachments.map(({ id, referenceOnly }) => [id, referenceOnly])]);
  const draftReservation = JSON.stringify([activeConvId ?? "__new__", draftFingerprint]);
  const [, bumpPendingVersion] = useState(0);
  const sendingDraft = pendingSubmissions.current.has(draftReservation);

  const submit = async () => {
    let text = value.trim();
    if (disabled || excerptsOverLimit || (!text && !attachments.some((item) => item.kind === "paste"))) return;

    const parsed = parseSlash(text);
    if (parsed && SLASH_COMMANDS.some((command) => command.name === parsed.name)) {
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
        setChatError(outcome.text);
        return;
      }
      text = outcome.text;
    }
    if (blockedImage) return;

    const candidate = /^\$([a-z0-9][a-z0-9._-]*)(?=\s|$)/i.exec(text)?.[1].toLowerCase();
    const chosenSkill = chosenSkills.current.get(skillScope);
    const knownSkill = candidate && (candidate === chosenSkill || listedSkills.some((item) => item.name === candidate));
    const typedSkill = candidate && (knownSkill || !/^\d+(?:\.\d+)?$/.test(candidate)) ? candidate : undefined;
    let skill: string | undefined;
    const startingConvId = useChatStore.getState().activeConvId;
    const reservation = draftReservation;
    if (pendingSubmissions.current.has(reservation)) return;
    pendingSubmissions.current.add(reservation);
    bumpPendingVersion((version) => version + 1);
    const sequence = ++latestSubmit.current;
    const turnAtSubmission = getChatTurnToken();
    const submittedDraftText = value;
    const submittedDraftIds = attachments.map((a) => a.id);
    const submittedAttachmentIds = attachments.filter((a) => a.kind !== "paste").map((a) => a.id);
    let convId: string | null = null;
    let draftKey = startingConvId ?? "__new__";
    let movedReservation: string | null = null;
    try {
      convId = await onEnsureConversation();
      if (!convId) {
        if (useChatStore.getState().activeConvId === startingConvId) {
          setChatError("Could not create the conversation. Your draft is still here.");
        }
        return;
      }
      if (startingConvId === null) {
        const current = useChatStore.getState();
        if (current.activeConvId === convId || current.drafts[convId]) draftKey = convId;
        movedReservation = JSON.stringify([draftKey, draftFingerprint]);
        pendingSubmissions.current.add(movedReservation);
        bumpPendingVersion((version) => version + 1);
      }

      if (typedSkill) {
        const currentSkills = await chatSkills(convId).catch((error) => {
          if (knownSkill) throw error;
          return [];
        });
        if (currentSkills.some((item) => item.name === typedSkill)) {
          skill = typedSkill;
        } else if (knownSkill) {
          if (useChatStore.getState().activeConvId === convId) {
            setChatError("The selected skill is unavailable. Check whether it is enabled in Library Skills.");
          }
          return;
        }
      }

      const modeVerified =
        startingConvId === null ||
        modeReadStateRef.current.get(convId)?.status === "ready";
      if (mode && modeVerified) {
        await agentModeSet(convId, mode).catch(() => undefined);
      }

      const key = JSON.stringify([convId, text, submittedAttachmentIds, inputs, skill]);
      const submissionId = submissionIDs.current.get(key) ?? crypto.randomUUID();
      submissionIDs.current.set(key, submissionId);
      const receipt = await chatSubmit({ id: submissionId, conversationId: convId, text, attachmentIds: submittedAttachmentIds, inputs, ...(skill ? { skill } : {}) });
      submissionIDs.current.delete(key);
      if (skill && chosenSkills.current.get(skillScope) === skill) chosenSkills.current.delete(skillScope);
      const store = useChatStore.getState();
      const queued = store.queue.some((item) => item.messageId === receipt.messageId);
      store.applyLocalUser(convId, text, {
        id: receipt.messageId,
        createdAt: receipt.createdAt,
        attachments: submittedAttachmentIds,
        attachmentReceipts: attachments.filter((item) => item.kind !== "paste").map((item) => ({
          id: item.id,
          name: item.filename,
          sizeBytes: item.sizeBytes,
          folder: item.kind === "folder",
        })),
        inputs: skill ? [...inputs, { id: "skill:" + skill, name: skill, kind: "skill" }] : inputs,
        submissionState: queued ? "queued" : undefined,
      });
      store.consumeSubmittedDraft(draftKey, {
        text: submittedDraftText,
        attachmentIds: submittedDraftIds,
        references: new Map(attachments.map((attachment) => [attachment.id, attachment.referenceOnly])),
      });
      const retained = new Set(useChatStore.getState().drafts[draftKey]?.attachments.map((attachment) => attachment.id));
      for (const attachment of attachments) {
        if (!retained.has(attachment.id)) releaseDraftPreview(attachment);
      }
    } catch {
      if (sequence === latestSubmit.current &&
          (startingConvId === null || getChatTurnToken() === turnAtSubmission) &&
          useChatStore.getState().activeConvId === (convId ?? startingConvId)) {
        setChatError("Could not send the message. Your draft is still here.");
      }
    } finally {
      pendingSubmissions.current.delete(reservation);
      if (movedReservation) pendingSubmissions.current.delete(movedReservation);
      bumpPendingVersion((version) => version + 1);
    }
  };

  // Stop: batalkan giliran aktif + seluruh worker-nya (M-3 cancel-tree),
  // lalu sinkronkan pohon agen — event status bisa menyusul terlambat.
  const stop = () => {
    const convId = useChatStore.getState().activeConvId;
    if (!convId) return;
    chatStop(convId, useChatStore.getState().activeRunId)
      .then(() => useAgentStore.getState().refresh(convId))
      .catch(() => {
        if (useChatStore.getState().activeConvId === convId) setChatError("Could not stop the current turn.");
      });
  };

  const pick = async (kind: "auto" | "folder" | "reference", opener: HTMLButtonElement) => {
    if (attachmentPickerOpen.current) return;
    attachmentPickerOpen.current = true;
    setPickingAttachment(true);
    setAttachError(null);
    const convId = useChatStore.getState().activeConvId ?? "";
    const navToken = getChatNavigationToken();
    const ownsPicker = () =>
      opener.isConnected &&
      (useChatStore.getState().activeConvId ?? "") === convId &&
      getChatNavigationToken() === navToken;
    let focusTarget: HTMLElement | null = opener;
    try {
      const attachment =
        kind === "folder"
          ? await attachmentPickFolder(convId)
          : await attachmentPick(kind, convId);
      if (attachment) {
        const picked = kind === "folder" ? attachment : {
          ...attachment,
          draftPreviewConversationId: convId,
          ...(kind === "reference" ? { referenceOnly: true, excerpt: undefined, excerptTruncated: undefined } : {}),
        };
        if (ownsPicker()) {
          addAttachment(picked);
          focusTarget = ref.current;
        } else {
          releaseDraftPreview(picked);
        }
      }
    } catch (err) {
      const msg = String(err).replace(/^Error:\s*/, "");
      if (msg && ownsPicker()) setAttachError(msg);
    } finally {
      attachmentPickerOpen.current = false;
      setPickingAttachment(false);
      const focused = document.activeElement;
      if (ownsPicker() && (focused === opener || focused === document.body || focused === document.documentElement)) {
        focusTarget?.focus({ preventScroll: true });
      }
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
        <details className="composer-queue-disclosure">
          <summary>Queue · {queuedHere.length}</summary>
          <span className="composer-queue-reason">
            {streaming ? "Waiting for this conversation" : "Waiting for a conversation slot"}
          </span>
          <div className="composer-queue">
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
        </details>
      )}
      {attachments.length > 0 && (
        <div className="composer-attachments composer-attachment-list">
          {attachments.map((attachment) => (
            <ComposerAttachment
              key={attachment.id}
              attachment={attachment}
              imageInput={imageInput}
              onChangeReference={setAttachmentReference}
              onPreview={openChatPreview && attachment.draftPreviewConversationId !== undefined
                ? (origin) => openChatPreview({
                  conversationId: activeConvId ?? "",
                  reference: attachment.id,
                  attachmentName: attachment.filename,
                  draftOwnerConversationId: attachment.draftPreviewConversationId,
                  origin,
                }) : undefined}
              onRemove={() => removeStagedAttachment(attachment)}
            />
          ))}
        </div>
      )}
      {hasFileExcerpt && (
        <div className="chat-submission-state composer-attachment-budget">
          {excerptsOverLimit ? (
            <span id={excerptBudgetError} role="alert">
              <span className="sr-only">File excerpts. </span>
              {fileExcerptBytes.toLocaleString()} / {FILE_EXCERPTS_LIMIT_BYTES.toLocaleString()} bytes ·{" "}
              <span className="text-error">
                {bytesOverLimit.toLocaleString()} {bytesOverLimit === 1 ? "byte" : "bytes"} over. Turn off Include text.
              </span>
            </span>
          ) : (
            <span role="status">
              File excerpts · {fileExcerptBytes.toLocaleString()} of {FILE_EXCERPTS_LIMIT_BYTES.toLocaleString()} bytes
            </span>
          )}
        </div>
      )}
      {blockedImage && <p role="alert" className="chat-submission-state">Turn off Send image or choose an image-capable model to send this draft.</p>}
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
      <div
        className={`composer ${displayedMode === "full" ? "composer--full-access" : ""}`}
        data-mode={displayedMode ?? "unknown"}
      >
        <div className="composer-input-wrap">
          {slashOpen && (
            <div id="composer-slash-options" className="slash-menu" role="listbox" aria-label="Slash commands">
              {slashMatches.map((c, i) => (
                <button
                  key={c.name}
                  id={"composer-slash-option-" + i}
                  role="option"
                  tabIndex={-1}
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
          {skillOpen && (
            <div className="slash-menu composer-skill-menu">
              <div id="composer-skill-options" role="listbox" aria-label="Installed skills">
                {skillMatches.map((item, index) => (
                  <button key={item.name} id={"composer-skill-option-" + index} type="button" role="option" tabIndex={-1} aria-selected={index === skillIndex}
                    className={"slash-item " + (index === skillIndex ? "is-active" : "")}
                    onMouseEnter={() => setSkillIndex(index)} onClick={() => takeSkill(item)}>
                    <span className="slash-name">{"$" + item.name}</span>
                    <span className="slash-hint">{item.description}</span>
                  </button>
                ))}
              </div>
              {!skillMatches.length && <p role={skillView?.error ? "alert" : "status"}>
                {!skillView || skillView.scope !== skillScope ? "Loading skills…"
                  : skillView.error ? "Could not load installed skills."
                    : listedSkills.length ? "No matching skill." : "No enabled skills for this conversation."}
              </p>}
              {onManageSkills && <button type="button" className="btn btn--ghost btn--sm"
                onClick={() => { setDismissedSkill(value); onManageSkills(); }}>Manage skills</button>}
            </div>
          )}
          {mentionOpen && (
            <div id={mentionListId} className="mention-menu" role="listbox" aria-label="Mention files">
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
                  id={mentionListId + "-" + i}
                  role="option"
                  tabIndex={-1}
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
                : "Describe your task… (/ commands, $ skills, @ files)"
            }
            rows={1}
            aria-describedby={excerptsOverLimit ? excerptBudgetError : undefined}
            aria-autocomplete="list"
            aria-controls={slashOpen ? "composer-slash-options" : skillOpen ? "composer-skill-options"
              : mentionOpen ? mentionListId : undefined}
            aria-activedescendant={slashOpen && slashMatches[slashIndex] ? "composer-slash-option-" + slashIndex
              : skillOpen && skillMatches[skillIndex] ? "composer-skill-option-" + skillIndex
              : mentionOpen && mentionMatches[mentionIndex] ? mentionListId + "-" + mentionIndex : undefined}
            value={value}
            disabled={disabled}
            onCompositionStart={() => { composing.current = true; }}
            onCompositionEnd={() => { composing.current = false; }}
            onBlur={() => { composing.current = false; }}
            onChange={(e) => {
              const next = e.target.value;
              const selected = chosenSkills.current.get(skillScope);
              if (selected && next.trimStart().split(/\s/, 1)[0].toLowerCase() !== "$" + selected) {
                chosenSkills.current.delete(skillScope);
              }
              setValue(next);
              setSlashIndex(0);
              setSkillIndex(0);
              setDismissedSlash("");
              setDismissedSkill("");
            }}
            onPaste={(event) => {
              const text = event.clipboardData.getData("text/plain");
              const lines = text.split("\n").length;
              const bytes = chatInputBytes(text);
              if (!text.trim() || (bytes < 2048 && lines < 20)) return;
              event.preventDefault();
              addAttachment({
                id: crypto.randomUUID(), filename: "Pasted text", kind: "paste",
                sizeBytes: bytes, lineCount: lines, path: "", excerpt: text,
              });
            }}
            onKeyDown={(e) => {
              if (composing.current || isCompositionKey(e.nativeEvent)) {
                e.stopPropagation();
                return;
              }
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
                if (!e.shiftKey && (e.key === "Tab" || e.key === "Enter")) {
                  e.preventDefault();
                  takeSlash(slashMatches[slashIndex] ?? slashMatches[0]);
                  return;
                }
                if (e.key === "Escape") {
                  e.preventDefault();
                  e.stopPropagation();
                  setDismissedSlash(value);
                  return;
                }
              }
              if (skillOpen) {
                if (e.key === "Escape") {
                  e.preventDefault();
                  e.stopPropagation();
                  setDismissedSkill(value);
                  return;
                }
                if (skillMatches.length && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
                  e.preventDefault();
                  const direction = e.key === "ArrowDown" ? 1 : -1;
                  setSkillIndex((index) => (index + direction + skillMatches.length) % skillMatches.length);
                  return;
                }
                if (skillMatches.length && (!e.shiftKey && (e.key === "Tab" || e.key === "Enter"))) {
                  e.preventDefault();
                  takeSkill(skillMatches[skillIndex] ?? skillMatches[0]);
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
                if (!e.shiftKey && (e.key === "Tab" || e.key === "Enter")) {
                  e.preventDefault();
                  takeMention(mentionMatches[mentionIndex] ?? mentionMatches[0]);
                  return;
                }
                if (e.key === "Escape") {
                  // Tutup picker tanpa menghapus teks; token dikunci
                  // lewat start supaya ketikan berikutnya tidak membuka
                  // ulang picker yang sama.
                  e.preventDefault();
                  e.stopPropagation();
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
              type="button"
              className="icon-btn"
              onClick={(event) => void pick("auto", event.currentTarget)}
              title="Attach a file. Review text before including it."
              aria-label="Attach file"
              aria-disabled={pickingAttachment}
            >
              <PaperclipIcon />
            </button>
            <button
              type="button"
              className="icon-btn"
              onClick={(event) => void pick("folder", event.currentTarget)}
              title="Attach working folder — the agent can list, read, and (with your approval) edit files inside it for this task"
              aria-label="Attach working folder"
              aria-disabled={pickingAttachment}
            >
              <FolderIcon />
            </button>
            <button
              type="button"
              className="icon-btn"
              onClick={(event) => void pick("reference", event.currentTarget)}
              title="Attach file as reference"
              aria-label="Attach file as reference"
              aria-disabled={pickingAttachment}
            >
              <LinkIcon />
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
              disabled={disabled || !canSubmit || blockedImage || excerptsOverLimit || sendingDraft}
              title={streaming ? "Send (queued after this turn)" : "Send (Enter)"}
              aria-label="Send message"
            >
              <SendIcon />
            </button>
          </div>
        </div>
      </div>

    </div>
  );
}
