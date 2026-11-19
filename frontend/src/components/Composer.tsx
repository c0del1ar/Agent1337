import { useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import {
  AlertTriangleIcon,
  BoxIcon,
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  FileTextIcon,
  FolderIcon,
  ImageIcon,
  ListIcon,
  LockIcon,
  PaperclipIcon,
  PlayIcon,
  PlugIcon,
  SendIcon,
  SlidersIcon,
  ShieldIcon,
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
  customProviderActivate,
  customProviderDeactivate,
  customProviderModels,
  customProvidersList,
  getSettings,
  saveSettings,
  providerGet,
  providerModels,
  providerSetModel,
  type CustomProvider,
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
import { useChatStore } from "../stores/chatStore";
import {
  useOffensiveScopeHint,
  useOffensiveScopeBannerVisible,
  dismissOffensiveScopeBanner,
} from "../lib/offensiveScope";
import { OffensiveScopeHintChip } from "./OffensiveScopeHintChip";

export interface ComposerProps {
  disabled: boolean;
  onEnsureConversation: () => Promise<string | null>;
  onOpenSettings?: () => void;
}

const MODE_LABELS: Record<AgentMode, string> = {
  plan: "Plan",
  cautious: "Cautious",
  standard: "Standard",
  full: "Full Access",
};

const MODE_HINTS: Record<AgentMode, string> = {
  plan: "Drafts a plan only — nothing executes",
  cautious: "Every execution asks for approval first",
  standard: "High-risk commands ask for approval",
  full: "All gates bypassed — the audit trail still records everything",
};

const MODE_ICONS: Record<AgentMode, ReactNode> = {
  plan: <FileTextIcon size={15} />,
  cautious: <LockIcon size={15} />,
  standard: <ShieldIcon size={15} />,
  full: <PlayIcon size={15} />,
};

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
  const showScopeBanner = useOffensiveScopeBannerVisible(5000);
  const queue = useChatStore((s) => s.queue);
  const setQueue = useChatStore((s) => s.setQueue);
  const dropQueued = useChatStore((s) => s.dropQueued);
  const [preview, setPreview] = useState<{ id: string; lines: string[] } | null>(null);
  // attachError: kegagalan attachment yang BUKAN user-cancel (mis. gambar
  // oversize) — tanpa ini, error backend menghilang diam-diam di catch.
  const [attachError, setAttachError] = useState<string | null>(null);
  const ref = useRef<HTMLTextAreaElement>(null);

  // Mode otonomi (PLAN/13): per-conversation, default standard.
  const mode = useChatStore((s) => s.autonomyMode);
  const setMode = useChatStore((s) => s.setAutonomyMode);
  const [modeMenuOpen, setModeMenuOpen] = useState(false);
  const [confirmFull, setConfirmFull] = useState(false);
  const modeSelectRef = useRef<HTMLDivElement>(null);

  // Model picker (sama polanya dengan mode-select): daftar model dari
  // gateway (ProviderModels) dan pilihan user yang tersimpan.
  const [model, setModel] = useState<string>("");
  const [models, setModels] = useState<string[]>([]);
  const [builtinModels, setBuiltinModels] = useState<string[]>([]);
  const [hasKey, setHasKey] = useState(true);
  /** Provider aktif untuk label picker + switching ala Zcode. */
  const [providerLabel, setProviderLabel] = useState("Agent1337");
  const [customs, setCustoms] = useState<CustomProvider[]>([]);
  const [customActive, setCustomActive] = useState("");
  const [switching, setSwitching] = useState(false);
  /** Thinking effort (""=auto). Persist global via settings. */
  const [effort, setEffort] = useState("");
  const [effortMenuOpen, setEffortMenuOpen] = useState(false);
  const [effortCustom, setEffortCustom] = useState("");
  /** Loading UX picker: memuat daftar model / sedang switch provider. */
  const [modelsLoading, setModelsLoading] = useState(false);
  const [switchingTo, setSwitchingTo] = useState("");
  /** Flyout model per provider (Zcode-like): id → state. */
  const [flyoutId, setFlyoutId] = useState("");
  const [flyoutModels, setFlyoutModels] = useState<Record<string, string[]>>({});
  const [flyoutErr, setFlyoutErr] = useState<Record<string, string>>({});
  const [flyoutLoading, setFlyoutLoading] = useState("");
  const [flyoutPos, setFlyoutPos] = useState<{ top: number; left: number } | null>(null);
  const flyoutRef = useRef<HTMLDivElement | null>(null);
  const flyoutCloseTimer = useRef<number | null>(null);
  const effortSelectRef = useRef<HTMLDivElement | null>(null);
  const [modelMenuOpen, setModelMenuOpen] = useState(false);
  const [modelSetting, setModelSetting] = useState(false);
  const modelSelectRef = useRef<HTMLDivElement>(null);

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

  // Muat daftar model dari gateway + model terpilih saat komposer
  // muncul; picker disembunyikan bila key belum aktif (models kosong).
  useEffect(() => {
    let active = true;
    providerGet()
      .then((info) => {
        if (!active) return;
        if (info) {
          if (info.model) setModel(info.model);
          setProviderLabel(info.custom ? info.customName || "Custom" : "Agent1337");
          setHasKey(Boolean(info.hasKey || info.custom));
          if (!info.custom && info.models && info.models.length > 0) {
            setBuiltinModels(info.models);
          }
        }
        if (info?.models && info.models.length > 0) {
          // Cache dari aktivasi: cukup, tidak ada fetch → tidak loading.
          setModels(info.models);
          setModelsLoading(false);
          return;
        }
        if (info?.custom || info?.hasKey) {
          // models tidak ikut di ProviderGet bila cache kosong — tarik
          // ulang dari endpoint aktif (no-op bila belum ada key).
          setModelsLoading(true);
          return providerModels()
            .then((ids) => {
              if (active) {
                setModels(ids);
                if (!info?.custom) setBuiltinModels(ids);
              }
            })
            .catch(() => undefined)
            .finally(() => {
              if (active) setModelsLoading(false);
            });
        }
        return undefined;
      })
      .catch(() => undefined);
    customProvidersList().then((r) => {
      if (!active) return;
      setCustoms(r.list ?? []);
      setCustomActive(r.active);
    });
    getSettings()
      .then((settings) =>
        setEffort((settings["provider.reasoning_effort"] ?? "").replace(/^"|"$/g, "")),
      )
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, []);

  // Refresh lengkap setelah ganti provider/model: identitas provider,
  // model aktif, dan daftar model.
  const refreshProvider = async () => {
    setModelsLoading(true);
    try {
      await refreshProviderInner();
    } finally {
      setModelsLoading(false);
    }
  };

  const refreshProviderInner = async () => {
    const info = await providerGet();
    if (info) {
      if (info.model) setModel(info.model);
      setProviderLabel(info.custom ? info.customName || "Custom" : "Agent1337");
      setHasKey(Boolean(info.hasKey || info.custom));
      if (!info.custom && info.models && info.models.length > 0) {
        setBuiltinModels(info.models);
      }
    }
    if (info?.models && info.models.length > 0) {
      setModels(info.models);
    } else {
      try {
        const fetched = await providerModels();
        setModels(fetched);
        if (!info?.custom) setBuiltinModels(fetched);
      } catch {
        setModels([]);
      }
    }
    const r = await customProvidersList();
    setCustoms(r.list ?? []);
    setCustomActive(r.active);
  };

  // Ganti provider dari menu model (Zcode-like): null = Developer API.
  const switchProvider = async (activateId: string | null) => {
    if (switching) return;
    const target = activateId ?? "__developer";
    setSwitching(true);
    setSwitchingTo(target);
    try {
      if (activateId) {
        await customProviderActivate(activateId);
      } else {
        await customProviderDeactivate();
      }
      await refreshProvider();
      setModelMenuOpen(false);
    } finally {
      setSwitching(false);
      setSwitchingTo("");
    }
  };

  // Click outside + Escape untuk menu effort (pola menu model).
  useEffect(() => {
    if (!effortMenuOpen) return;
    const handleClickOutside = (e: MouseEvent) => {
      if (effortSelectRef.current && !effortSelectRef.current.contains(e.target as Node)) {
        setEffortMenuOpen(false);
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setEffortMenuOpen(false);
    };
    document.addEventListener("mousedown", handleClickOutside);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handleClickOutside);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [effortMenuOpen]);

  // Click outside + Escape untuk menu model.
  useEffect(() => {
    if (!modelMenuOpen) return;
    const handleClickOutside = (e: MouseEvent) => {
      const t = e.target as Node;
      if (modelSelectRef.current && !modelSelectRef.current.contains(t)) {
        // Flyout portal berada di luar DOM menu — klik di dalamnya
        // tidak boleh menutup seluruh menu.
        if (flyoutRef.current && flyoutRef.current.contains(t)) return;
        setModelMenuOpen(false);
        setFlyoutId("");
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setModelMenuOpen(false);
    };
    window.addEventListener("mousedown", handleClickOutside);
    window.addEventListener("keydown", handleKeyDown);
    return () => {
      window.removeEventListener("mousedown", handleClickOutside);
      window.removeEventListener("keydown", handleKeyDown);
    };
  }, [modelMenuOpen]);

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

  // Pilih model: simpan ke backend (divalidasi ke gateway), perbarui
  // state lokal, lalu tutup menu. Bila gagal, biarkan menu terbuka
  // agar user bisa mencoba model lain.
  const selectEffort = async (next: string) => {
    setEffortMenuOpen(false);
    if (next === effort) return;
    setEffort(next);
    try {
      await saveSettings({ "provider.reasoning_effort": next });
    } catch {
      // Gagal simpan = effort hanya untuk sesi ini; tidak fatal.
    }
  };

  // Nilai kustom (mis. level eksotik provider tertentu): terkirim mentah.
  const applyCustomEffort = async () => {
    const v = effortCustom.trim().toLowerCase();
    if (!v) return;
    setEffortCustom("");
    await selectEffort(v);
  };

  const effortLabel = (v: string) => {
    if (!v) return "Auto";
    if (v === "xhigh") return "X-High";
    return v[0].toUpperCase() + v.slice(1);
  };

  // Hover provider → flyout modelnya (PORTAL ke body — menu induk
  // terpotong overflow ancestor, absolute biasa tidak pernah keluar).
  const openFlyout = (id: string, anchor?: HTMLElement) => {
    if (flyoutCloseTimer.current !== null) {
      window.clearTimeout(flyoutCloseTimer.current);
      flyoutCloseTimer.current = null;
    }
    if (anchor) {
      const r = anchor.getBoundingClientRect();
      const width = 250;
      const flip = r.right + width + 8 > window.innerWidth;
      setFlyoutPos({
        top: Math.max(8, Math.min(r.top - 4, window.innerHeight - 200)),
        left: flip ? Math.max(8, r.left - width - 2) : r.right + 2,
      });
    }
    setFlyoutId(id);
    if (id === "__agent1337") {
      const agentModels = customActive === "" ? models : builtinModels;
      setFlyoutModels((m) => ({ ...m, __agent1337: agentModels }));
      return;
    }
    if (flyoutModels[id] || flyoutErr[id] || flyoutLoading === id) return;
    setFlyoutLoading(id);
    customProviderModels(id)
      .then((ids) => setFlyoutModels((m) => ({ ...m, [id]: ids })))
      .catch((err) =>
        setFlyoutErr((e) => ({
          ...e,
          [id]: String(err).replace(/^Error:\s*/, ""),
        })),
      )
      .finally(() => setFlyoutLoading(""));
  };

  // Meninggalkan baris/flyout: tutup dengan jeda wajar (280ms) supaya kursor
  // yang berpindah ke portal flyout tidak menutupnya prematur.
  const scheduleFlyoutClose = () => {
    if (flyoutCloseTimer.current !== null) {
      window.clearTimeout(flyoutCloseTimer.current);
    }
    flyoutCloseTimer.current = window.setTimeout(() => {
      setFlyoutId("");
      flyoutCloseTimer.current = null;
    }, 280);
  };

  const cancelFlyoutClose = () => {
    if (flyoutCloseTimer.current !== null) {
      window.clearTimeout(flyoutCloseTimer.current);
      flyoutCloseTimer.current = null;
    }
  };

  // Klik model di flyout provider lain: aktifkan provider LALU pilih
  // modelnya — dua langkah backend, satu aksi user (Zcode-like).
  const selectProviderModel = async (providerId: string, m: string) => {
    if (switching) return;
    const target = providerId;
    setSwitching(true);
    setSwitchingTo(target);
    try {
      if (providerId === "__agent1337") {
        // Kembali ke Agent1337: matikan custom bila aktif, lalu pilih model.
        if (customActive !== "") await customProviderDeactivate();
        try {
          const info = await providerSetModel(m);
          if (info.model) setModel(info.model);
          if (info.models) setModels(info.models);
        } catch {
          // Model tidak ada di endpoint — biarkan pilihan lama.
        }
        await refreshProvider();
        setModelMenuOpen(false);
        return;
      }
      await customProviderActivate(providerId);
      try {
        const info = await providerSetModel(m);
        if (info.model) setModel(info.model);
        if (info.models) setModels(info.models);
      } catch {
        // Model tak tersedia di endpoint — provider tetap aktif dengan
        // model defaultnya; biarkan user memilih dari daftar.
      }
      await refreshProvider();
      setModelMenuOpen(false);
    } finally {
      setSwitching(false);
      setSwitchingTo("");
      setFlyoutId("");
    }
  };

  const selectModel = async (next: string) => {
    if (next === model) {
      setModelMenuOpen(false);
      return;
    }
    setModelSetting(true);
    try {
      const info = await providerSetModel(next);
      setModel(info.model || next);
      if (info.models) setModels(info.models);
      setModelMenuOpen(false);
    } catch (err) {
      setChatError(String(err));
    } finally {
      setModelSetting(false);
    }
  };

  const onModelMenuKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    const items = Array.from(
      e.currentTarget.querySelectorAll<HTMLButtonElement>(".model-item"),
    );
    if (items.length === 0) return;
    const idx = items.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "ArrowDown") {
      e.preventDefault();
      items[idx === -1 ? 0 : (idx + 1) % items.length].focus();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      items[idx === -1 ? items.length - 1 : (idx - 1 + items.length) % items.length].focus();
    } else if (e.key === "Home") {
      e.preventDefault();
      items[0].focus();
    } else if (e.key === "End") {
      e.preventDefault();
      items[items.length - 1].focus();
    }
  };

  // Arrow-key navigation inside the open menu (keyboard-first, per
  // DESIGN/UI.md §3). Items are real buttons, so Tab/Enter/Space work
  // natively; this adds roving focus on top.
  const onModeMenuKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    const items = Array.from(
      e.currentTarget.querySelectorAll<HTMLButtonElement>(".mode-item"),
    );
    if (items.length === 0) return;
    const idx = items.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "ArrowDown") {
      e.preventDefault();
      items[idx === -1 ? 0 : (idx + 1) % items.length].focus();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      items[idx === -1 ? items.length - 1 : (idx - 1 + items.length) % items.length].focus();
    } else if (e.key === "Home") {
      e.preventDefault();
      items[0].focus();
    } else if (e.key === "End") {
      e.preventDefault();
      items[items.length - 1].focus();
    }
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
        chooseMode(outcome.mode);
        return;
      }
      if (outcome.kind === "error") {
        setValue("");
        setChatError(outcome.text);
        return;
      }
      text = outcome.text;
    }

    const convId = await onEnsureConversation();
    if (!convId) {
      setChatError("Failed to create conversation");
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
      setChatError(String(err));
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
    <div className={`composer-bar ${mode === "full" ? "composer-bar--full-access" : ""}`}>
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
      {offensiveHint && showScopeBanner && (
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
      <div className={`composer ${mode === "full" ? "composer--full-access" : ""}`} data-mode={mode}>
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
                <span className="mention-menu-sub">Insert an exact file reference — the agent reads it by name</span>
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
                  <span className={"mention-item-icon mention-item-icon--" + mentionKindLabel(m.kind, m.dir)}>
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
          <div className="mode-select" ref={modeSelectRef}>
            <button
              type="button"
              className={"mode-trigger mode-trigger--" + mode + (modeMenuOpen ? " is-open" : "")}
              onClick={() => setModeMenuOpen((v) => !v)}
              title={"Approval mode: " + MODE_LABELS[mode] + " — " + MODE_HINTS[mode]}
              aria-label={"Agent mode: " + MODE_LABELS[mode]}
              aria-haspopup="menu"
              aria-expanded={modeMenuOpen}
            >
              <span className="mode-trigger-icon">{MODE_ICONS[mode]}</span>
              <span className="mode-trigger-label">{MODE_LABELS[mode]}</span>
              <ChevronDownIcon size={13} className="mode-trigger-chevron" />
            </button>
            {modeMenuOpen && (
              <div
                className="mode-menu"
                role="menu"
                aria-label="Agent mode"
                onKeyDown={onModeMenuKeyDown}
              >
                <div className="mode-menu-header">
                  <span className="mode-menu-title">Approval mode</span>
                  <span className="mode-menu-sub">What the agent may do without asking</span>
                </div>
                <div className="mode-menu-list">
                  {(Object.keys(MODE_LABELS) as AgentMode[]).map((m) => (
                    <button
                      key={m}
                      type="button"
                      className={"mode-item " + (m === mode ? "is-active" : "")}
                      role="menuitemradio"
                      aria-checked={m === mode}
                      onClick={() => chooseMode(m)}
                    >
                      <span className={"mode-item-icon mode-item-icon--" + m}>
                        {MODE_ICONS[m]}
                      </span>
                      <span className="mode-item-text">
                        <span className="mode-item-title">{MODE_LABELS[m]}</span>
                        <span className="mode-hint">{MODE_HINTS[m]}</span>
                      </span>
                      {m === mode && (
                        <span className="mode-item-check" aria-hidden="true">
                          <CheckIcon size={14} />
                        </span>
                      )}
                    </button>
                  ))}
                </div>
                {confirmFull && (
                  <div className="mode-confirm" role="alertdialog" aria-label="Confirm full access">
                    <span className="mode-confirm-head">
                      <AlertTriangleIcon size={14} />
                      Full Access bypasses every gate
                    </span>
                    The agent may run anything — including destructive commands — without asking.
                    The audit trail still records everything.
                    <div className="mode-confirm-actions">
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
          <div className="model-select" ref={modelSelectRef}>
            <button
              type="button"
              className={"model-trigger" + (modelMenuOpen ? " is-open" : "") + (!hasKey && customActive === "" ? " is-unconfigured" : "")}
              onClick={() => setModelMenuOpen((v) => !v)}
              disabled={switching}
              title={
                !hasKey && customActive === ""
                  ? "Developer API key not configured — click to configure or switch provider"
                  : model
                  ? "Model: " + model
                  : "Choose a model"
              }
              aria-label={"Model: " + (model || (!hasKey && customActive === "" ? "not configured" : "choose"))}
              aria-haspopup="menu"
              aria-expanded={modelMenuOpen}
              aria-busy={switching || modelsLoading}
            >
              <PlugIcon size={14} className="model-trigger-icon" />
              {switching ? (
                <span className="model-trigger-provider is-pulse">Switching…</span>
              ) : (
                <span className="model-trigger-provider">{providerLabel}</span>
              )}
              {switching || (modelsLoading && models.length === 0) ? (
                <span className="model-trigger-label mono is-pulse">
                  {switching ? "please wait" : "loading models…"}
                </span>
              ) : model ? (
                <span className="model-trigger-label mono">{model}</span>
              ) : !hasKey && customActive === "" ? (
                <span className="model-trigger-label mono text-muted">No API key</span>
              ) : (
                <span className="model-trigger-label mono">Select model</span>
              )}
              <ChevronDownIcon size={13} className="model-trigger-chevron" />
            </button>
            {modelMenuOpen && (
              <div
                className="model-menu"
                role="menu"
                aria-label="Provider and model"
                onKeyDown={onModelMenuKeyDown}
              >
                <div className="model-menu-header">
                  <span className="model-menu-title">Providers</span>
                  <span className="model-menu-sub">Hover or click a provider for its models</span>
                </div>
                <div className="model-menu-list">
                  <div
                    className={"provider-item-wrap" + (flyoutId === "__agent1337" ? " is-open" : "")}
                    onMouseEnter={(e) => openFlyout("__agent1337", e.currentTarget)}
                    onMouseLeave={scheduleFlyoutClose}
                  >
                    <button
                      type="button"
                      className={"model-item provider-item" + (customActive === "" ? " is-active" : "")}
                      role="menuitemradio"
                      aria-checked={customActive === ""}
                      aria-haspopup="menu"
                      aria-expanded={flyoutId === "__agent1337"}
                      disabled={switching}
                      title="Built-in Agent1337 API"
                      onClick={() => void switchProvider(null)}
                    >
                      {customActive === "" && (
                        <span className="model-item-check" aria-hidden="true">
                          <CheckIcon size={12} />
                        </span>
                      )}
                      <span className="model-item-label">Agent1337</span>
                      {!hasKey && customActive === "" && (
                        <span className="badge badge--warning text-xs">No key</span>
                      )}
                      <ChevronRightIcon size={13} className="provider-flyout-chevron" />
                    </button>
                  </div>
                  {customs.map((c) => {
                    const isOpen = flyoutId === c.id;
                    return (
                      <div
                        key={c.id}
                        className={"provider-item-wrap" + (isOpen ? " is-open" : "")}
                        onMouseEnter={(e) => openFlyout(c.id, e.currentTarget)}
                        onMouseLeave={scheduleFlyoutClose}
                      >
                        <button
                          type="button"
                          className={"model-item provider-item" + (customActive === c.id ? " is-active" : "")}
                          role="menuitemradio"
                          aria-checked={customActive === c.id}
                          aria-haspopup="menu"
                          aria-expanded={isOpen}
                          disabled={switching}
                          title={c.baseUrl}
                          onClick={() => void switchProvider(c.id)}
                        >
                          {customActive === c.id && (
                            <span className="model-item-check" aria-hidden="true">
                              <CheckIcon size={12} />
                            </span>
                          )}
                          <span className="model-item-label">{c.name}</span>
                          <ChevronRightIcon size={13} className="provider-flyout-chevron" />
                        </button>
                      </div>
                    );
                  })}
                </div>
                <div className="model-menu-divider" />
                <div className="model-menu-header">
                  <span className="model-menu-title">Models — {providerLabel}</span>
                </div>
                {models.length > 0 ? (
                  <div className="model-menu-list">
                    {models.map((m) => (
                      <button
                        key={m}
                        type="button"
                        className={"model-item" + (m === model ? " is-active" : "")}
                        role="menuitemradio"
                        aria-checked={m === model}
                        disabled={modelSetting || switching}
                        onClick={() => void selectModel(m)}
                      >
                        <span className="model-item-label mono">{m}</span>
                        {m === model && (
                          <span className="model-item-check" aria-hidden="true">
                            <CheckIcon size={14} />
                          </span>
                        )}
                      </button>
                    ))}
                  </div>
                ) : !hasKey && customActive === "" ? (
                  <div className="model-menu-unconfigured">
                    <span className="model-unconfigured-text">
                      Developer API key is not configured.
                    </span>
                    {onOpenSettings && (
                      <button
                        type="button"
                        className="btn btn--ghost btn--sm"
                        onClick={() => {
                          setModelMenuOpen(false);
                          onOpenSettings();
                        }}
                      >
                        Configure in Settings
                      </button>
                    )}
                  </div>
                ) : (
                  <div className="model-menu-empty">
                    {modelsLoading ? "Loading models…" : "No models returned from endpoint"}
                  </div>
                )}
              </div>
            )}
          </div>
          {models.length > 0 && (
            <div className="model-select effort-select" ref={effortSelectRef}>
              <button
                type="button"
                className={"model-trigger" + (effortMenuOpen ? " is-open" : "")}
                onClick={() => setEffortMenuOpen((v) => !v)}
                title="Thinking effort — only reasoning models accept it; Auto never sends the field"
                aria-label={"Thinking effort: " + (effort || "auto")}
                aria-haspopup="menu"
                aria-expanded={effortMenuOpen}
              >
                <SlidersIcon size={14} className="model-trigger-icon" />
                <span className="model-trigger-label">{effortLabel(effort)}</span>
                <ChevronDownIcon size={13} className="model-trigger-chevron" />
              </button>
              {effortMenuOpen && (
                <div className="model-menu" role="menu" aria-label="Thinking effort">
                  <div className="model-menu-header">
                    <span className="model-menu-title">Thinking effort</span>
                    <span className="model-menu-sub">
                      Only reasoning models accept this — Auto never sends it (safest).
                      Extended levels (minimal/xhigh/max) are newer-model only.
                    </span>
                  </div>
                  <div className="model-menu-list">
                    {[
                      ["", "Auto"],
                      ["minimal", "Minimal"],
                      ["low", "Low"],
                      ["medium", "Medium"],
                      ["high", "High"],
                      ["xhigh", "X-High"],
                      ["max", "Max"],
                    ].map(([value, label]) => (
                      <button
                        key={label}
                        type="button"
                        className={"model-item" + (effort === value ? " is-active" : "")}
                        role="menuitemradio"
                        aria-checked={effort === value}
                        onClick={() => void selectEffort(value)}
                      >
                        <span className="model-item-label">{label}</span>
                        {effort === value && (
                          <span className="model-item-check" aria-hidden="true">
                            <CheckIcon size={14} />
                          </span>
                        )}
                      </button>
                    ))}
                  </div>
                  <div className="model-menu-divider" />
                  <div className="effort-custom-row">
                    <input
                      className="input settings-input mono"
                      placeholder="Custom value (none, provider-specific…)"
                      aria-label="Custom thinking effort"
                      value={effortCustom}
                      onChange={(e) => setEffortCustom(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") void applyCustomEffort();
                      }}
                    />
                    <button
                      type="button"
                      className="btn btn--ghost btn--sm"
                      disabled={!effortCustom.trim()}
                      onClick={() => void applyCustomEffort()}
                    >
                      Set
                    </button>
                  </div>
                </div>
              )}
            </div>
          )}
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
        <span className="mono">⌘P</span> palette · <span className="mono">⌘G</span> approvals ·{" "}
        <span className="mono">⌘N</span> new mission · Enter to send · Shift+Enter newline · /slash
        commands · @ mention file
      </p>
      {createPortal(
        (() => {
          const isBuiltin = flyoutId === "__agent1337";
          const c = isBuiltin
            ? { id: "__agent1337", name: "Agent1337" }
            : customs.find((x) => x.id === flyoutId);
          if (!c || !flyoutPos) return null;
          const list = flyoutModels[c.id];
          const err = flyoutErr[c.id];
          const loading = flyoutLoading === c.id;
          const activeModel = isBuiltin && customActive === "" ? model : customActive === c.id ? model : "";
          return (
            <div
              ref={flyoutRef}
              className="provider-flyout"
              role="menu"
              aria-label={c.name + " models"}
              style={{ top: flyoutPos.top, left: flyoutPos.left }}
              onMouseEnter={cancelFlyoutClose}
              onMouseLeave={scheduleFlyoutClose}
            >
              <div className="model-menu-header">
                <span className="model-menu-title">{c.name}</span>
              </div>
              {loading && <span className="model-menu-sub is-pulse">loading models…</span>}
              {err && (
                <span className="model-menu-sub">
                  model list unavailable — click the provider to activate with its saved model
                </span>
              )}
              {isBuiltin && !hasKey && (!list || list.length === 0) && (
                <div className="model-menu-unconfigured">
                  <span className="model-unconfigured-text">Developer API key not configured</span>
                  {onOpenSettings && (
                    <button
                      type="button"
                      className="btn btn--ghost btn--sm"
                      onClick={() => {
                        setModelMenuOpen(false);
                        setFlyoutId("");
                        onOpenSettings();
                      }}
                    >
                      Open Settings
                    </button>
                  )}
                </div>
              )}
              {list &&
                list.map((m) => (
                  <button
                    key={m}
                    type="button"
                    className={"model-item" + (m === activeModel ? " is-active" : "")}
                    role="menuitem"
                    disabled={switching}
                    onClick={() => void selectProviderModel(c.id, m)}
                  >
                    <span className="model-item-label mono">{m}</span>
                    {m === activeModel && (
                      <span className="model-item-check" aria-hidden="true">
                        <CheckIcon size={14} />
                      </span>
                    )}
                  </button>
                ))}
            </div>
          );
        })(),
        document.body,
      )}
    </div>
  );
}
