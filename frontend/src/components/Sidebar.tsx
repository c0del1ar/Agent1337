import { lazy, Suspense, useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import {
  Agent1337Logo,
  ChevronDownIcon,
  ChevronRightIcon,
  EyeOffIcon,
  FolderIcon,
  PanelLeftIcon,
  PinIcon,
  PinOffIcon,
  PlusIcon,
  ShieldIcon,
  XIcon,
} from "./icons";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import { toolDisplayName } from "./TaskCard";
import { errorText, toast } from "../stores/toastStore";
import { usePromoteStore } from "../stores/promoteStore";
import { useScopeBadgeStore } from "../stores/scopeBadgeStore";
import { modKeyLabel } from "../lib/platform";

/**
 * Modal perbandingan report hanya dipakai dari menu konteks proyek, jadi
 * dimuat saat user benar-benar membukanya — bukan ikut bundle awal sidebar
 * yang selalu ter-mount.
 */
const ReportCompareModal = lazy(() =>
  import("./ReportCompareModal").then((m) => ({ default: m.ReportCompareModal })),
);

/** Panel scope program bug bounty (issue #21) — sama seperti modal
 * perbandingan: hanya dimuat saat dibuka. */
const ScopePanel = lazy(() =>
  import("./ScopePanel").then((m) => ({ default: m.ScopePanel })),
);

/** Panel temuan terstruktur (issue #22). */
const FindingsPanel = lazy(() =>
  import("./FindingsPanel").then((m) => ({ default: m.FindingsPanel })),
);
import {
  conversationCreate,
  conversationCreatePrivate,
  conversationDelete,
  conversationList,
  conversationSearch,
  playbookList,
  playbookRun,
  projectCompareReports,
  projectExportReport,
  projectExportStix,
  projectReportOpen,
  projectReports,
  workspaceAdd,
  workspaceList,
  workspaceOpenRoot,
  workspaceRemove,
  type Playbook,
  type ReportComparison,
  type ReportListItem,
  type WorkspaceEntry,
} from "../lib/wails";
import { DownloadIcon, SearchIcon, ShareIcon } from "./icons";
import { onEvent } from "../lib/wails";
import type { Conversation } from "../lib/wails";

export interface SidebarProps {
  collapsed?: boolean;
  open?: boolean;
  isClosing?: boolean;
  pinned?: boolean;
  width?: number;
  onResizeWidth?: (w: number) => void;
  onTogglePin?: () => void;
  onClose?: () => void;
  onNewChat: () => void;
  onOpenTask: (id: string) => void;
  devPanel?: ReactNode;
}

export function Sidebar({
  collapsed,
  open,
  isClosing = false,
  pinned = false,
  width,
  onResizeWidth,
  onTogglePin,
  onClose,
  onNewChat,
  onOpenTask,
  devPanel,
}: SidebarProps) {
  const conversations = useChatStore((s) => s.conversations);
  const activeConvId = useChatStore((s) => s.activeConvId);
  const setConversations = useChatStore((s) => s.setConversations);
  const reset = useChatStore((s) => s.reset);
  const drafts = useChatStore((s) => s.drafts);
  const dropDraft = useChatStore((s) => s.dropDraft);
  const setPendingWorkspace = useChatStore((s) => s.setPendingWorkspace);
  const tasks = useTaskStore((s) => s.tasks);

  // Proyek (multi-workspace, PLAN/08 post-MVP): daftar folder tempat
  // bukti file percakapan terikat proyek ditulis.
  const [projects, setProjects] = useState<WorkspaceEntry[]>([]);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [addingProject, setAddingProject] = useState(false);
  /** Proyek yang reportnya sedang dirender. */
  const [exporting, setExporting] = useState<string | null>(null);
  const [exportingStix, setExportingStix] = useState<string | null>(null);
  /** Riwayat report per proyek (dimuat saat proyek dibuka). */
  const [reports, setReports] = useState<Record<string, ReportListItem[]>>({});
  const [loadingReports, setLoadingReports] = useState<Record<string, boolean>>({});
  /** Dua report terpilih per proyek untuk dibandingkan. */
  const [compareSelection, setCompareSelection] = useState<Record<string, string[]>>({});
  const [comparing, setComparing] = useState(false);
  const [compareError, setCompareError] = useState("");
  const [compareProject, setCompareProject] = useState<WorkspaceEntry | null>(null);
  const [comparison, setComparison] = useState<ReportComparison | null>(null);
  /** Proyek yang panel scope-nya terbuka (issue #21). */
  const [scopeProject, setScopeProject] = useState<WorkspaceEntry | null>(null);
  /** Proyek yang panel temuan-nya terbuka (issue #22). */
  const [findingsProject, setFindingsProject] = useState<WorkspaceEntry | null>(null);
  /** Draft pra-isi dari promote-to-finding (TaskDetailDrawer). */
  const [findingsDraft, setFindingsDraft] = useState<import("../lib/wails").Finding | null>(null);
  const pendingPromote = usePromoteStore((s) => s.pending);
  const consumePromote = usePromoteStore((s) => s.consume);
  const scopeBadges = useScopeBadgeStore((s) => s.badges);
  const markBadge = useScopeBadgeStore((s) => s.mark);
  const clearBadge = useScopeBadgeStore((s) => s.clear);
  /** Daftar playbook untuk kontrol Run per proyek. */
  const [playbooks, setPlaybooks] = useState<Playbook[]>([]);
  /** Playbook terpilih per proyek. */
  const [runSelection, setRunSelection] = useState<Record<string, string>>({});
  const [running, setRunning] = useState<string | null>(null);
  /** Filter judul percakapan (sidebar search). */
  const [query, setQuery] = useState("");
  const [contentMatches, setContentMatches] = useState<Set<string>>(() => new Set());
  const [isResizing, setIsResizing] = useState(false);

  // Promote-to-finding: drawer menaruh draft; sidebar (pemilik panel)
  // meneruskannya ke FindingsPanel proyek terkait.
  useEffect(() => {
    if (!pendingPromote) return;
    const ws = projects.find((p) => p.id === pendingPromote.projectId);
    if (!ws) {
      toast.error("Cannot promote", "Project not found in the sidebar list.");
      consumePromote();
      return;
    }
    setFindingsDraft(pendingPromote.draft);
    setFindingsProject(ws);
    consumePromote();
  }, [pendingPromote, projects, consumePromote]);

  // Delta scope (#30): toast + badge proyek; badge hilang saat panel
  // Scope proyek itu dibuka.
  useEffect(() => {
    return onEvent<{ projectId: string; added: number; removed: number; changed: number }>(
      "programs:delta",
      (payload) => {
        if (!payload?.projectId) return;
        const name = projects.find((p) => p.id === payload.projectId)?.name ?? payload.projectId;
        const parts = [
          `+${payload.added ?? 0}`,
          `−${payload.removed ?? 0}`,
          `≠${payload.changed ?? 0}`,
        ].join(" ");
        toast.info(`Scope changed: ${name}`, parts);
        markBadge(payload.projectId);
      },
    );
  }, [projects, markBadge]);

  const handleMouseDown = useCallback(
    (e: React.MouseEvent) => {
      if (!onResizeWidth) return;
      e.preventDefault();
      setIsResizing(true);
      const startX = e.clientX;
      const startW = width ?? 280;

      const onMouseMove = (moveEv: MouseEvent) => {
        const delta = moveEv.clientX - startX;
        const newW = Math.max(220, Math.min(560, startW + delta));
        onResizeWidth(newW);
      };

      const onMouseUp = () => {
        setIsResizing(false);
        window.removeEventListener("mousemove", onMouseMove);
        window.removeEventListener("mouseup", onMouseUp);
      };

      window.addEventListener("mousemove", onMouseMove);
      window.addEventListener("mouseup", onMouseUp);
    },
    [onResizeWidth, width],
  );

  const setConversationsOuter = setConversations;

  useEffect(() => {
    workspaceList().then(setProjects);
    playbookList().then(setPlaybooks);
  }, []);

  // PLAN/06 §5: Pending approvals are an inbox, not a chat bubble.
  // Every pending_confirmation task surfaces regardless of which conversation is active.
  const pendingGates = useMemo(
    () => Object.values(tasks).filter((t) => t.status === "pending_confirmation" && !t.gateDecision),
    [tasks],
  );

  const openConversation = useChatStore((s) => s.openConversation);

  const deleteConv = async (id: string, ev: React.MouseEvent) => {
    ev.stopPropagation();
    const target = conversations.find((c) => c.id === id);
    const label = target?.title || "New chat";
    const message = target?.ephemeral
      ? "Close this private session? Its history, artifacts, traffic, and browser profile will be discarded."
      : `Delete conversation "${label}"? This cannot be undone.`;
    if (!window.confirm(message)) return;
    await conversationDelete(id);
    dropDraft(id);
    setConversations(conversations.filter((c) => c.id !== id));
    if (activeConvId === id) reset();
  };

  const newChatIn = (wsId: string | null) => {
    setPendingWorkspace(wsId);
    onNewChat();
  };

  /** Sesi Private: percakapan ephemeral (browser profil temp, tanpa
   * memory/instruction proyek, state dibuang saat ditutup). */
  const newPrivateChatIn = async (wsId: string | null) => {
    try {
      const conv = await conversationCreatePrivate(wsId ?? "");
      const list = await conversationList();
      setConversationsOuter(list);
      await openConversation(conv.id);
    } catch (err) {
      toast.error("Could not start private session", errorText(err));
    }
  };

  /** Jalankan playbook: buat percakapan baru di proyek ini, lalu run. */
  const runPlaybook = async (ws: WorkspaceEntry) => {
    const pbId = runSelection[ws.id];
    if (!pbId) return;
    setRunning(ws.id);
    try {
      const conv = await conversationCreate(ws.id);
      const list = await conversationList();
      setConversationsOuter(list);
      await openConversation(conv.id);
      await playbookRun(pbId, conv.id);
      // Progres mengalir lewat event playbook:step + task sidebar.
    } catch (err) {
      toast.error("Could not run playbook", errorText(err));
    } finally {
      setRunning(null);
    }
  };

  const addProject = async () => {
    setAddingProject(true);
    try {
      const entry = await workspaceAdd();
      if (entry) {
        setProjects(await workspaceList());
        // Proyek baru langsung terbuka supaya percakapan pertamanya
        // terlihat jelas milik proyek itu.
        setExpanded((e) => ({ ...e, [entry.id]: true }));
      }
    } catch (err) {
      toast.error("Could not add project", errorText(err));
    } finally {
      setAddingProject(false);
    }
  };

  const removeProject = async (ws: WorkspaceEntry, ev: React.MouseEvent) => {
    ev.stopPropagation();
    if (
      !confirm(
        `Remove project "${ws.name}" from the list?\n\nIts folder and all files inside are NOT deleted. Conversations of this project stay — new task results will go to the main workspace.`,
      )
    ) {
      return;
    }
    try {
      await workspaceRemove(ws.id);
      setProjects(await workspaceList());
      setReports((prev) => {
        const next = { ...prev };
        delete next[ws.id];
        return next;
      });
      setCompareSelection((prev) => {
        const next = { ...prev };
        delete next[ws.id];
        return next;
      });
    } catch (err) {
      toast.error("Could not remove project", errorText(err));
    }
  };

  /** Muat riwayat report satu proyek (terbaru dulu). */
  const loadReports = async (projectID: string) => {
    if (loadingReports[projectID]) return;
    setLoadingReports((prev) => ({ ...prev, [projectID]: true }));
    try {
      const list = await projectReports(projectID);
      setReports((prev) => ({ ...prev, [projectID]: list }));
    } catch (err) {
      // Riwayat gagal dimuat bukan alasan menyembunyikan proyek; report
      // export tetap berfungsi. Tampilkan daftar kosong.
      console.warn("project reports:", err);
      setReports((prev) => ({ ...prev, [projectID]: [] }));
    } finally {
      setLoadingReports((prev) => ({ ...prev, [projectID]: false }));
    }
  };

  const exportReport = async (ws: WorkspaceEntry, ev: React.MouseEvent) => {
    ev.stopPropagation();
    setExporting(ws.id);
    try {
      const path = await projectExportReport(ws.id);
      // Backend sudah membuka report di browser; path tetap ditampilkan
      // supaya user tahu file mana yang barusan dibuat.
      toast.success("Project report exported", path);
      // Report baru langsung muncul di riwayat proyek.
      await loadReports(ws.id);
    } catch (err) {
      toast.error("Could not export project report", errorText(err));
    } finally {
      setExporting(null);
    }
  };

  const toggleProject = (ws: WorkspaceEntry, isOpen: boolean) => {
    // Riwayat dimuat oleh effect di bawah saat proyek terbuka.
    setExpanded((e) => ({ ...e, [ws.id]: !isOpen }));
  };

  const toggleReportChoice = (projectID: string, reportID: string) => {
    setCompareSelection((prev) => {
      const cur = prev[projectID] ?? [];
      if (cur.includes(reportID)) {
        return { ...prev, [projectID]: cur.filter((id) => id !== reportID) };
      }
      // Maksimal dua report; pilihan ketiga menggantikan yang paling lama
      // dipilih (perilaku checklist ringkas, bukan error).
      return { ...prev, [projectID]: [...cur, reportID].slice(-2) };
    });
  };

  const compareReports = async (ws: WorkspaceEntry) => {
    const chosen = compareSelection[ws.id] ?? [];
    if (chosen.length !== 2) return;
    // Pilihan disimpan dalam urutan klik; bandingkan yang lebih lama
    // sebagai "from" supaya delta selalu terbaca kronologis.
    const list = reports[ws.id] ?? [];
    const ordered = [...chosen].sort((a, b) => {
      const ta = list.find((r) => r.id === a)?.createdAt ?? 0;
      const tb = list.find((r) => r.id === b)?.createdAt ?? 0;
      return ta - tb;
    });
    setCompareProject(ws);
    setComparison(null);
    setCompareError("");
    setComparing(true);
    try {
      const cmp = await projectCompareReports(ws.id, ordered[0], ordered[1]);
      setComparison(cmp);
    } catch (err) {
      setCompareError(String(err).replace(/^Error:\s*/, ""));
    } finally {
      setComparing(false);
    }
  };

  const closeCompare = () => {
    setCompareProject(null);
    setComparison(null);
    setCompareError("");
    setComparing(false);
  };

  const exportStix = async (ws: WorkspaceEntry, ev: React.MouseEvent) => {
    ev.stopPropagation();
    setExportingStix(ws.id);
    try {
      const path = await projectExportStix(ws.id);
      // File ditulis ke <proyek>/Reports/; beri tahu lokasinya supaya
      // user bisa langsung mengunggah ke MISP/OpenCTI.
      toast.success("STIX 2.1 bundle exported", path);
    } catch (err) {
      toast.error("Could not export STIX bundle", errorText(err));
    } finally {
      setExportingStix(null);
    }
  };

  // Percakapan umum = tanpa proyek ATAU proyeknya sudah tidak terdaftar
  // (folder dilepas) — tetap harus terlihat, tidak boleh hilang.
  const knownProjects = useMemo(() => new Set(projects.map((p) => p.id)), [projects]);
  // Sidebar search: filter judul, case-insensitive. Judul kosong
  // ("New chat") dicocokkan dengan label yang tampil, bukan string kosong.
  const matches = (c: Conversation) => {
    const q = query.trim().toLowerCase();
    if (!q) return true;
    const title = (c.title || "new chat").toLowerCase();
    return title.includes(q) || contentMatches.has(c.id);
  };
  const projectNameMatches = (ws: WorkspaceEntry) => {
    const q = query.trim().toLowerCase();
    return !q || ws.name.toLowerCase().includes(q) || ws.path.toLowerCase().includes(q);
  };
  const projectConvs = (wsId: string) =>
    conversations.filter((c) => c.workspaceId === wsId && matches(c));
  const generalConvs = conversations.filter(
    (c) =>
      (!c.workspaceId || !knownProjects.has(c.workspaceId)) && matches(c),
  );
  // Saat mencari: proyek tanpa hasil disembunyikan supaya daftar hasil
  // rapat; proyek yang punya hasil dipaksa terbuka.
  const searching = query.trim() !== "";

  const anyProjectMatches = projects.some(
    (ws) => projectConvs(ws.id).length > 0 || (searching && projectNameMatches(ws)),
  );
  const anySearchMatches = anyProjectMatches || generalConvs.length > 0;

  // Proyek yang terbuka (manual atau dipaksa search) memuat riwayatnya
  // sekali; proyek baru yang langsung di-expand ikut termuat.
  useEffect(() => {
    for (const ws of projects) {
      if (
        (searching || expanded[ws.id]) &&
        reports[ws.id] === undefined &&
        !loadingReports[ws.id]
      ) {
        void loadReports(ws.id);
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [searching, expanded, projects, reports, loadingReports]);

  useEffect(() => {
    const q = query.trim();
    if (!q) {
      setContentMatches(new Set());
      return;
    }
    let alive = true;
    const timer = window.setTimeout(() => {
      conversationSearch(q)
        .then((ids) => {
          if (alive) setContentMatches(new Set(ids));
        })
        .catch(() => {
          if (alive) setContentMatches(new Set());
        });
    }, 180);
    return () => {
      alive = false;
      window.clearTimeout(timer);
    };
  }, [query]);

  const handleSearchKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Escape") {
      setQuery("");
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      const firstConvBtn = document.querySelector<HTMLButtonElement>(".sidebar-nav .conv-btn");
      firstConvBtn?.focus();
    }
  };

  const handleConvKeyDown = (e: React.KeyboardEvent<HTMLButtonElement>) => {
    const allBtns = Array.from(document.querySelectorAll<HTMLButtonElement>(".sidebar-nav .conv-btn"));
    const currentIndex = allBtns.indexOf(e.currentTarget);
    if (currentIndex === -1) return;

    if (e.key === "ArrowDown") {
      e.preventDefault();
      const nextBtn = allBtns[currentIndex + 1];
      nextBtn?.focus();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      if (currentIndex === 0) {
        const searchInput = document.querySelector<HTMLInputElement>(".sidebar-search input");
        searchInput?.focus();
      } else {
        const prevBtn = allBtns[currentIndex - 1];
        prevBtn?.focus();
      }
    } else if (e.key === "Home") {
      e.preventDefault();
      allBtns[0]?.focus();
    } else if (e.key === "End") {
      e.preventDefault();
      allBtns[allBtns.length - 1]?.focus();
    }
  };

  const convList = (list: typeof conversations) =>
    list.length === 0 ? null : (
      <ul className="task-list project-chats-list">
        {list.map((c) => {
          const draft = drafts[c.id];
          const hasDraft = Boolean(draft && (draft.text.trim() !== "" || draft.attachments.length > 0));
          return (
          <li key={c.id} className={c.id === activeConvId ? "conv-active" : ""}>
            <div className="conv-row">
              <button
                type="button"
                className="task-list-item conv-btn"
                onClick={() => void openConversation(c.id)}
                onKeyDown={handleConvKeyDown}
                title={c.title || "New chat"}
              >
                <span className="task-list-name">{c.title || "New chat"}</span>
                {hasDraft && (
                  <span className="conv-draft-dot" title="Unsent draft" aria-label="Has unsent draft" />
                )}
                {c.ephemeral && (
                  <span
                    className="pill conv-private-pill"
                    title="Private session — not saved; discarded when closed"
                  >
                    <EyeOffIcon size={9} />
                    private
                  </span>
                )}
              </button>
              <button
                type="button"
                className="conv-delete"
                aria-label={`Delete conversation ${c.title || "New chat"}`}
                title="Delete conversation"
                onClick={(e) => void deleteConv(c.id, e)}
              >
                ×
              </button>
            </div>
          </li>
          );
        })}
      </ul>
    );

  const handleClose = useCallback(() => {
    onClose?.();
  }, [onClose]);

  if (open !== undefined && !open && !isClosing) {
    return null;
  }

  const isDrawerMode = open !== undefined;
  const isOverlay = isDrawerMode && !pinned;
  const isCollapsed = isDrawerMode ? false : !!collapsed;

  const content = (
    <aside
      className={`sidebar ${
        isDrawerMode
          ? pinned
            ? "sidebar-drawer-pinned"
            : "sidebar-drawer-overlay"
          : collapsed
          ? "sidebar--collapsed"
          : ""
      } ${isClosing ? "is-closing" : ""} ${isResizing ? "is-resizing" : ""}`}
      style={{
        width: width ? `${width}px` : undefined,
      }}
    >
      <div className="sidebar-head" style={{ justifyContent: "space-between", alignItems: "center" }}>
        <div className="sidebar-brand">
          <span className="sidebar-brand-mark">
            <Agent1337Logo size={18} />
          </span>
          {!isCollapsed && (
            <span className="sidebar-brand-text">
              <span className="sidebar-brand-name">Agent1337</span>
              <span className="sidebar-brand-sub">SecOps Console</span>
            </span>
          )}
        </div>
        {!isCollapsed && isDrawerMode && (
          <div className="drawer-header-actions" style={{ display: "flex", alignItems: "center", gap: 4 }}>
            {onTogglePin && (
              <button
                type="button"
                className={`tile-action-btn ${pinned ? "is-active" : ""}`}
                style={{ width: 24, height: 24, padding: 0 }}
                onClick={onTogglePin}
                title={
                  pinned
                    ? "Pinned (Docked alongside workspace) — Click to unpin and float as overlay drawer"
                    : "Unpinned (Overlay drawer) — Click to pin and dock alongside workspace"
                }
                aria-label={pinned ? "Unpin sidebar" : "Pin sidebar"}
              >
                {pinned ? <PinIcon size={13} /> : <PinOffIcon size={13} />}
              </button>
            )}
            {onClose && (
              <button
                type="button"
                className="tile-action-btn"
                style={{ width: 24, height: 24, padding: 0 }}
                onClick={handleClose}
                title="Collapse sidebar (Ctrl+B)"
                aria-label="Collapse sidebar"
              >
                <PanelLeftIcon size={14} />
              </button>
            )}
          </div>
        )}
      </div>

      <div className="sidebar-body">
        <button
          className="btn-new-chat"
          onClick={onNewChat}
          title={`New chat (${modKeyLabel("N")})`}
          aria-label="New chat"
        >
          <PlusIcon />
          {!isCollapsed && <span>New chat</span>}
        </button>
        {!isCollapsed && (
          <>
            <button
              type="button"
              className="btn-new-chat btn-new-chat--secondary"
              onClick={() => void newPrivateChatIn(null)}
              title="New private session — ephemeral state, temporary browser profile"
              aria-label="New private session"
            >
              <EyeOffIcon />
              <span>Private session</span>
            </button>
            <p className="sidebar-private-hint">
              Ephemeral — history and artifacts are discarded on close.
            </p>
          </>
        )}
        {isCollapsed && (
          <button
            type="button"
            className="btn-new-chat"
            onClick={() => void newPrivateChatIn(null)}
            title="New private session — ephemeral state"
            aria-label="New private session"
          >
            <EyeOffIcon />
          </button>
        )}

        {isCollapsed && pendingGates.length > 0 && (
          <button
            className="sidebar-collapsed-badge"
            title={`${pendingGates.length} pending gate approval(s)`}
            aria-label={`${pendingGates.length} pending approvals`}
            onClick={() => onOpenTask(pendingGates[0].id)}
          >
            ⚠
          </button>
        )}

        {!isCollapsed && (
          <nav className="sidebar-nav" aria-label="History">
            <div className="sidebar-search">
              <SearchIcon size={13} />
              <input
                className="input"
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={handleSearchKeyDown}
                placeholder="Search chats…"
                aria-label="Search chats by title"
              />
            </div>
            {pendingGates.length > 0 && (
              <div className="sidebar-gate-inbox" role="region" aria-label="Pending approvals inbox">
                <div className="section-label sidebar-section-title sidebar-gate-title">
                  <span>Approvals</span>
                  <span className="pill pill--warn">{pendingGates.length}</span>
                </div>
                <ul className="task-list">
                  {pendingGates.map((t) => (
                    <li key={t.id}>
                      <button
                        className="task-list-item sidebar-gate-item"
                        onClick={() => onOpenTask(t.id)}
                        title={`Approval required: ${toolDisplayName(t.tool)} - ${t.gateReason || "high risk"}`}
                        aria-label={`Pending approval: ${toolDisplayName(t.tool)}, ${t.gateReason || "high risk"}`}
                      >
                        <span className="dot-status dot-status--canceling" />
                        <span className="task-list-name">{toolDisplayName(t.tool)}</span>
                        <span className="sidebar-gate-pill">Review</span>
                      </button>
                    </li>
                  ))}
                </ul>
              </div>
            )}

            <div className="section-label sidebar-section-title sidebar-section-row">
              <span>Projects</span>
              <button
                type="button"
                className="section-add-btn"
                onClick={() => void addProject()}
                disabled={addingProject}
                title="Add project — pick a folder; its task results and attachments are stored there"
                aria-label="Add project"
              >
                +
              </button>
            </div>
            {projects.length === 0 ? (
              <p className="sidebar-empty">
                No projects yet — group scans per client/engagement
              </p>
            ) : (
              projects.map((ws) => {
                const convs = projectConvs(ws.id);
                // Saat mencari: proyek tanpa hasil disembunyikan, yang
                // punya hasil dipaksa terbuka.
                if (searching && convs.length === 0 && !projectNameMatches(ws)) return null;
                const open = searching || !!expanded[ws.id];
                return (
                  <div key={ws.id} className="sidebar-project">
                    <div className="conv-row">
                      <button
                        type="button"
                        className="task-list-item conv-btn project-btn"
                        onClick={() => toggleProject(ws, open)}
                        title={`${ws.name}\n${ws.path}`}
                        aria-expanded={open}
                      >
                        {open ? <ChevronDownIcon size={12} /> : <ChevronRightIcon size={12} />}
                        <FolderIcon size={12} />
                        <span className="task-list-name">{ws.name}</span>
                        {scopeBadges[ws.id] && (
                          <span className="project-scope-badge" title="Program scope changed — open Scope" />
                        )}
                        {convs.length > 0 && <span className="pill">{convs.length}</span>}
                      </button>
                      <details className="project-actions-menu" onClick={(e) => e.stopPropagation()}>
                        <summary
                          className="project-action-btn"
                          aria-label={`Project actions for ${ws.name}`}
                          title="Project actions"
                        >
                          <ChevronDownIcon size={12} />
                        </summary>
                        <div className="project-actions-menu-body" role="menu" aria-label={`Actions for ${ws.name}`}>
                          <button
                            type="button"
                            role="menuitem"
                            className="project-action-item"
                            onClick={(e) => void exportReport(ws, e)}
                            disabled={exporting === ws.id}
                          >
                            {exporting === ws.id ? "Exporting…" : "Export report (HTML)"}
                          </button>
                          <button
                            type="button"
                            role="menuitem"
                            className="project-action-item"
                            onClick={(e) => void exportStix(ws, e)}
                            disabled={exportingStix === ws.id}
                          >
                            {exportingStix === ws.id ? "Exporting STIX…" : "Export STIX 2.1 bundle"}
                          </button>
                          <button
                            type="button"
                            role="menuitem"
                            className="project-action-item"
                            onClick={(e) => {
                              e.stopPropagation();
                              void workspaceOpenRoot(ws.id).catch((err) =>
                                toast.error("Could not open project folder", errorText(err)),
                              );
                            }}
                          >
                            Open folder
                          </button>
                          <button
                            type="button"
                            role="menuitem"
                            className="project-action-item is-danger"
                            onClick={(e) => void removeProject(ws, e)}
                          >
                            Remove project…
                          </button>
                        </div>
                      </details>
                    </div>
                    {open && (
                      <>
                        <div className="project-chats">
                          {convList(convs) ?? (
                            <p className="sidebar-empty">No chats in this project yet</p>
                          )}
                          <button
                            type="button"
                            className="project-new-chat"
                            onClick={() => newChatIn(ws.id)}
                            title="New chat in this project"
                          >
                            <PlusIcon size={11} />
                            <span>New chat</span>
                          </button>
                          <details className="project-action-menu">
                            <summary className="project-new-chat" title="More project actions">
                              <span>More actions</span>
                            </summary>
                            <div className="project-action-menu-body">
                              <button
                                type="button"
                                className="project-new-chat"
                                onClick={() => void newPrivateChatIn(ws.id)}
                                title="New private session in this project — ephemeral state"
                              >
                                <EyeOffIcon size={11} />
                                <span>Private session</span>
                              </button>
                              <button
                                type="button"
                                className="project-new-chat"
                                onClick={() => {
                                  clearBadge(ws.id);
                                  setScopeProject(ws);
                                }}
                                title="Program scope: sync HackerOne scope, manage entries, and set Bug Hunting Platform mode"
                              >
                                <ShieldIcon size={11} />
                                <span>Scope</span>
                              </button>
                              <button
                                type="button"
                                className="project-new-chat"
                                onClick={() => setFindingsProject(ws)}
                                title="Findings: structured vulnerability reports with platform markdown export"
                              >
                                <ShieldIcon size={11} />
                                <span>Findings</span>
                              </button>
                              {playbooks.length > 0 && (
                                <div className="project-run-row">
                                  <select
                                    className="input mono"
                                    style={{ fontSize: "var(--text-xs)" }}
                                    value={runSelection[ws.id] ?? ""}
                                    onChange={(e) =>
                                      setRunSelection((r) => ({ ...r, [ws.id]: e.target.value }))
                                    }
                                    aria-label={`Run playbook in ${ws.name}`}
                                  >
                                    <option value="">Run playbook…</option>
                                    {playbooks.map((p) => (
                                      <option key={p.id} value={p.id}>
                                        {p.name}
                                      </option>
                                    ))}
                                  </select>
                                  <button
                                    type="button"
                                    className="btn btn--ghost"
                                    style={{ fontSize: "var(--text-xs)" }}
                                    disabled={!runSelection[ws.id] || running !== null}
                                    onClick={() => void runPlaybook(ws)}
                                  >
                                    {running === ws.id ? "Running…" : "Run"}
                                  </button>
                                </div>
                              )}
                            </div>
                          </details>
                        </div>
                        {(() => {
                          const history = reports[ws.id];
                          if (!history || history.length === 0) return null;
                          const chosen = compareSelection[ws.id] ?? [];
                          return (
                            <details className="project-reports-disclosure">
                              <summary>Reports ({history.length})</summary>
                              <div className="project-reports" aria-label={`Report history for ${ws.name}`}>
                                <div className="project-reports-head">
                                  <span>Report history</span>
                                  <span className="project-reports-head-actions">
                                    {loadingReports[ws.id] && <span>…</span>}
                                    <button
                                      type="button"
                                      className="project-compare-btn"
                                      disabled={chosen.length !== 2 || comparing}
                                      title={
                                        chosen.length === 2
                                          ? "Compare the two selected reports"
                                          : "Select two reports to compare"
                                      }
                                      onClick={() => void compareReports(ws)}
                                    >
                                      {comparing && compareProject?.id === ws.id ? "Comparing…" : "Compare"}
                                    </button>
                                  </span>
                                </div>
                                {history.map((r) => {
                                  const checked = chosen.includes(r.id);
                                  return (
                                    <div key={r.id} className="project-report-row" title={r.path}>
                                      <input
                                        type="checkbox"
                                        className="project-report-check"
                                        checked={checked}
                                        onChange={() => toggleReportChoice(ws.id, r.id)}
                                        aria-label={`Select report ${r.file} for comparison`}
                                      />
                                      <button
                                        type="button"
                                        className="project-report-open"
                                        onClick={() => {
                                          void projectReportOpen(ws.id, r.id).catch((err) =>
                                            toast.error("Could not open report", errorText(err)),
                                          );
                                        }}
                                        title={`Open ${r.path}`}
                                      >
                                        <span className="project-report-file">
                                          {new Date(r.createdAt * 1000).toLocaleString(undefined, {
                                            month: "short",
                                            day: "2-digit",
                                            hour: "2-digit",
                                            minute: "2-digit",
                                          })}
                                        </span>
                                        <span className="project-report-meta">
                                          {r.taskCount} task{r.taskCount === 1 ? "" : "s"} · {r.file}
                                        </span>
                                      </button>
                                    </div>
                                  );
                                })}
                              </div>
                            </details>
                          );
                        })()}
                      </>
                    )}
                  </div>
                );
              })
            )}

            {(!searching || generalConvs.length > 0 || !anySearchMatches) && (
              <>
                <div className="section-label sidebar-section-title">Chats</div>
                {generalConvs.length === 0 ? (
                  <p className="sidebar-empty">
                    {searching ? "No chats match the search" : "No conversations yet"}
                  </p>
                ) : (
                  convList(generalConvs)
                )}
              </>
            )}
          </nav>
        )}

        {!isCollapsed && devPanel}
      </div>

      {!isCollapsed && onResizeWidth && (
        <div
          className={`sidebar-resize-handle ${isResizing ? "is-resizing" : ""}`}
          onMouseDown={handleMouseDown}
          title="Drag to resize sidebar width"
          role="separator"
          aria-orientation="vertical"
          aria-label="Resize sidebar width"
        >
          <div className="sidebar-resize-handle-bar" />
        </div>
      )}

      {compareProject !== null && (
        <Suspense fallback={null}>
          <ReportCompareModal
            open
            projectName={compareProject?.name ?? ""}
            comparison={comparison}
            loading={comparing}
            error={compareError}
            onClose={closeCompare}
          />
        </Suspense>
      )}

      {scopeProject !== null && (
        <Suspense fallback={null}>
          <ScopePanel open project={scopeProject} onClose={() => setScopeProject(null)} />
        </Suspense>
      )}

      {findingsProject !== null && (
        <Suspense fallback={null}>
          <FindingsPanel
            open
            project={findingsProject}
            initialDraft={findingsDraft}
            onConsumeDraft={() => setFindingsDraft(null)}
            onClose={() => {
              setFindingsDraft(null);
              setFindingsProject(null);
            }}
          />
        </Suspense>
      )}
    </aside>
  );

  if (isOverlay) {
    return (
      <>
        <div className={`sidebar-backdrop ${isClosing ? "is-closing" : ""}`} onClick={handleClose} />
        {content}
      </>
    );
  }

  return content;
}
