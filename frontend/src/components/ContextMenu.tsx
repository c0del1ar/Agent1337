import { useEffect, useState, useRef } from "react";
import { CopyIcon, SearchIcon, TerminalIcon, XIcon } from "./icons";
import { toast } from "../stores/toastStore";
import { taskCancel } from "../lib/wails";

export interface ContextMenuProps {
  onOpenTask?: (taskId: string) => void;
  onOpenPalette?: (query?: string) => void;
}

interface ContextMenuState {
  x: number;
  y: number;
  type: "input" | "selection" | "task" | "message";
  targetInput?: HTMLInputElement | HTMLTextAreaElement;
  selectedText?: string;
  hasSelectionInInput?: boolean;
  taskId?: string;
  taskTool?: string;
  isTaskActive?: boolean;
  messageText?: string;
  isUserMessage?: boolean;
  codeText?: string;
}

export function ContextMenu({ onOpenTask, onOpenPalette }: ContextMenuProps) {
  const [menu, setMenu] = useState<ContextMenuState | null>(null);
  const menuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const handleContextMenu = (e: MouseEvent) => {
      // Unconditionally suppress browser context menu (Inspect, Back, Reload...)
      e.preventDefault();

      const target = e.target as HTMLElement | null;
      if (!target) return;

      // 1. Check if target is an editable input or textarea
      if (
        (target instanceof HTMLInputElement &&
          !target.readOnly &&
          !target.disabled &&
          target.type !== "checkbox" &&
          target.type !== "radio") ||
        (target instanceof HTMLTextAreaElement && !target.readOnly && !target.disabled)
      ) {
        const start = target.selectionStart ?? 0;
        const end = target.selectionEnd ?? 0;
        const hasSelection = end > start;

        setMenu({
          x: Math.min(e.clientX, window.innerWidth - 180),
          y: Math.min(e.clientY, window.innerHeight - 200),
          type: "input",
          targetInput: target,
          hasSelectionInInput: hasSelection,
        });
        return;
      }

      // Check current text selection anywhere in document
      const selected = window.getSelection()?.toString().trim();

      // 2. Check if right-clicking on a task card
      const taskCard = target.closest<HTMLElement>("[data-testid^='task-'], .task-sidebar-card");
      if (taskCard) {
        const testId = taskCard.getAttribute("data-testid") || "";
        const taskId =
          testId.replace("task-", "") ||
          taskCard.querySelector(".task-sidebar-id")?.textContent?.replace(/[…\s]/g, "") ||
          "";
        const toolName =
          taskCard.querySelector(".task-card-title")?.textContent ||
          taskCard.querySelector(".task-sidebar-tool-name")?.textContent ||
          "Task";
        const isTaskActive =
          taskCard.classList.contains("task-card--active") ||
          taskCard.querySelector(".btn--danger") !== null;

        if (taskId) {
          setMenu({
            x: Math.min(e.clientX, window.innerWidth - 180),
            y: Math.min(e.clientY, window.innerHeight - 160),
            type: "task",
            taskId,
            taskTool: toolName,
            isTaskActive,
          });
          return;
        }
      }

      // 3. Check if right-clicking on a chat message or code block
      const msgEl = target.closest<HTMLElement>(".zcode-msg, [data-message-content]");
      const codeBlock = target.closest<HTMLElement>(".chat-code-block");

      if (msgEl || codeBlock) {
        const messageText =
          msgEl?.getAttribute("data-message-content") ||
          msgEl?.querySelector(".zcode-user-text, .zcode-msg-body")?.textContent ||
          "";
        const role = msgEl?.getAttribute("data-message-role");
        const isUser = role === "user" || Boolean(msgEl?.classList.contains("zcode-msg--user"));
        const codeText = codeBlock?.querySelector("code")?.textContent || "";

        if (messageText.trim() || codeText.trim() || (selected && selected.length > 0)) {
          setMenu({
            x: Math.min(e.clientX, window.innerWidth - 200),
            y: Math.min(e.clientY, window.innerHeight - 200),
            type: "message",
            messageText: messageText.trim() ? messageText : undefined,
            isUserMessage: isUser,
            selectedText: selected && selected.length > 0 ? selected : undefined,
            codeText: codeText.trim() ? codeText : undefined,
          });
          return;
        }
      }

      // 4. Check if there is text selected anywhere else (dialogs, drawers, panels)
      if (selected && selected.length > 0) {
        setMenu({
          x: Math.min(e.clientX, window.innerWidth - 180),
          y: Math.min(e.clientY, window.innerHeight - 160),
          type: "selection",
          selectedText: selected,
        });
        return;
      }

      // On general empty canvas / background: suppress browser menu, dismiss any open context menu
      setMenu(null);
    };

    const handleClickOutside = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setMenu(null);
      }
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setMenu(null);
      }
    };

    const handleScroll = () => {
      setMenu(null);
    };

    window.addEventListener("contextmenu", handleContextMenu);
    window.addEventListener("mousedown", handleClickOutside);
    window.addEventListener("keydown", handleKeyDown);
    window.addEventListener("scroll", handleScroll, true);

    return () => {
      window.removeEventListener("contextmenu", handleContextMenu);
      window.removeEventListener("mousedown", handleClickOutside);
      window.removeEventListener("keydown", handleKeyDown);
      window.removeEventListener("scroll", handleScroll, true);
    };
  }, []);

  if (!menu) return null;

  const handleCut = async () => {
    if (!menu.targetInput) return;
    const input = menu.targetInput;
    const start = input.selectionStart ?? 0;
    const end = input.selectionEnd ?? 0;
    const val = input.value;
    const selected = val.slice(start, end);
    if (selected) {
      try {
        await navigator.clipboard.writeText(selected);
      } catch {
        toast.error("Clipboard unavailable. Use the keyboard shortcut to cut.");
        setMenu(null);
        return;
      }
      if (!input.isConnected || input.value !== val) {
        setMenu(null);
        return;
      }
      input.setRangeText("", start, end, "end");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    }
    setMenu(null);
  };

  const handleCopy = () => {
    if (menu.targetInput) {
      const input = menu.targetInput;
      const start = input.selectionStart ?? 0;
      const end = input.selectionEnd ?? 0;
      const selected = input.value.slice(start, end);
      if (selected) {
        navigator.clipboard.writeText(selected).catch(() => undefined);
      }
    } else if (menu.selectedText) {
      navigator.clipboard.writeText(menu.selectedText).catch(() => undefined);
    }
    setMenu(null);
  };

  const handlePaste = async () => {
    if (!menu.targetInput) return;
    const input = menu.targetInput;
    try {
      const text = await navigator.clipboard.readText();
      if (text) {
        const start = input.selectionStart ?? input.value.length;
        const end = input.selectionEnd ?? start;
        input.setRangeText(text, start, end, "end");
        input.dispatchEvent(new Event("input", { bubbles: true }));
      }
    } catch {
      toast.error("Clipboard unavailable. Use the keyboard shortcut to paste.");
    }
    setMenu(null);
  };

  const handleSelectAll = () => {
    menu.targetInput?.select();
    setMenu(null);
  };

  const handleCopyTaskId = () => {
    if (menu.taskId) {
      navigator.clipboard.writeText(menu.taskId).catch(() => undefined);
    }
    setMenu(null);
  };

  const handleOpenDetails = () => {
    if (menu.taskId && onOpenTask) {
      onOpenTask(menu.taskId);
    }
    setMenu(null);
  };

  const handleCancelTask = () => {
    if (menu.taskId) {
      taskCancel(menu.taskId).catch(() => undefined);
    }
    setMenu(null);
  };

  const handleSearchPalette = () => {
    if (menu.selectedText && onOpenPalette) {
      onOpenPalette(menu.selectedText);
    }
    setMenu(null);
  };

  const handleCopyMessage = () => {
    if (menu.messageText) {
      navigator.clipboard.writeText(menu.messageText).catch(() => undefined);
    }
    setMenu(null);
  };

  const handleCopyCode = () => {
    if (menu.codeText) {
      navigator.clipboard.writeText(menu.codeText).catch(() => undefined);
    }
    setMenu(null);
  };

  return (
    <div
      ref={menuRef}
      className="compositor-context-menu"
      style={{
        left: `${menu.x}px`,
        top: `${menu.y}px`,
      }}
      role="menu"
      aria-label="Desktop Context Menu"
    >
      {menu.type === "input" && (
        <>
          <button
            type="button"
            className="context-menu-item"
            onClick={handleCut}
            disabled={!menu.hasSelectionInInput}
            role="menuitem"
          >
            <span>Cut</span>
            <kbd className="context-menu-kbd mono">Ctrl+X</kbd>
          </button>
          <button
            type="button"
            className="context-menu-item"
            onClick={handleCopy}
            disabled={!menu.hasSelectionInInput}
            role="menuitem"
          >
            <span>Copy</span>
            <kbd className="context-menu-kbd mono">Ctrl+C</kbd>
          </button>
          <button
            type="button"
            className="context-menu-item"
            onClick={() => void handlePaste()}
            role="menuitem"
          >
            <span>Paste</span>
            <kbd className="context-menu-kbd mono">Ctrl+V</kbd>
          </button>
          <div className="context-menu-divider" />
          <button
            type="button"
            className="context-menu-item"
            onClick={handleSelectAll}
            role="menuitem"
          >
            <span>Select All</span>
            <kbd className="context-menu-kbd mono">Ctrl+A</kbd>
          </button>
        </>
      )}

      {menu.type === "selection" && (
        <>
          <button
            type="button"
            className="context-menu-item"
            onClick={handleCopy}
            role="menuitem"
          >
            <div style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
              <CopyIcon size={12} />
              <span>Copy</span>
            </div>
            <kbd className="context-menu-kbd mono">Ctrl+C</kbd>
          </button>
          {onOpenPalette && (
            <button
              type="button"
              className="context-menu-item"
              onClick={handleSearchPalette}
              role="menuitem"
            >
              <div style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                <SearchIcon size={12} />
                <span>Search in Palette</span>
              </div>
              <kbd className="context-menu-kbd mono">Ctrl+P</kbd>
            </button>
          )}
        </>
      )}

      {menu.type === "task" && (
        <>
          {onOpenTask && (
            <button
              type="button"
              className="context-menu-item"
              onClick={handleOpenDetails}
              role="menuitem"
            >
              <div style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                <TerminalIcon size={12} />
                <span>Open Task Details</span>
              </div>
              <kbd className="context-menu-kbd mono">Enter</kbd>
            </button>
          )}
          <button
            type="button"
            className="context-menu-item"
            onClick={handleCopyTaskId}
            role="menuitem"
          >
            <div style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
              <CopyIcon size={12} />
              <span>Copy Task ID</span>
            </div>
          </button>
          {menu.isTaskActive && (
            <>
              <div className="context-menu-divider" />
              <button
                type="button"
                className="context-menu-item"
                style={{ color: "var(--error)" }}
                onClick={handleCancelTask}
                role="menuitem"
              >
                <div style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                  <XIcon size={12} />
                  <span>Cancel Task</span>
                </div>
                <kbd className="context-menu-kbd mono">c</kbd>
              </button>
            </>
          )}
        </>
      )}

      {menu.type === "message" && (
        <>
          {menu.selectedText && (
            <button
              type="button"
              className="context-menu-item"
              onClick={handleCopy}
              role="menuitem"
            >
              <div style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                <CopyIcon size={12} />
                <span>Copy Selection</span>
              </div>
              <kbd className="context-menu-kbd mono">Ctrl+C</kbd>
            </button>
          )}
          {menu.codeText && (
            <button
              type="button"
              className="context-menu-item"
              onClick={handleCopyCode}
              role="menuitem"
            >
              <div style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                <CopyIcon size={12} />
                <span>Copy Code Block</span>
              </div>
            </button>
          )}
          {menu.messageText && (
            <button
              type="button"
              className="context-menu-item"
              onClick={handleCopyMessage}
              role="menuitem"
            >
              <div style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                <CopyIcon size={12} />
                <span>{menu.isUserMessage ? "Copy Message" : "Copy Response"}</span>
              </div>
            </button>
          )}
          {menu.selectedText && onOpenPalette && (
            <>
              <div className="context-menu-divider" />
              <button
                type="button"
                className="context-menu-item"
                onClick={handleSearchPalette}
                role="menuitem"
              >
                <div style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                  <SearchIcon size={12} />
                  <span>Search in Palette</span>
                </div>
                <kbd className="context-menu-kbd mono">Ctrl+P</kbd>
              </button>
            </>
          )}
        </>
      )}
    </div>
  );
}
