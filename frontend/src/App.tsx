import { useCallback, useEffect, useRef, useState } from "react";
import { ChatArea, type ChatMessage } from "./components/ChatArea";
import { Composer } from "./components/Composer";
import { HeaderBar } from "./components/HeaderBar";
import { Sidebar } from "./components/Sidebar";
import { useSettings } from "./features/settings/useSettings";
import { getWorkspaceInfo, type WorkspaceInfo } from "./lib/wails";

let nextMsgId = 1;

function nowTime(): string {
  return new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

const PLACEHOLDER_REPLY =
  "This is the Phase 0 skeleton — the chat shell, SQLite storage, and theming are " +
  "live, but the agent runtime and scanning tools are not wired yet. Every reply in " +
  "this build is a placeholder. The LLM agent lands in Phase 2, and the first tool " +
  "(host discovery) arrives in Phase 1.";

export default function App() {
  const settings = useSettings();
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [busy, setBusy] = useState(false);
  const [workspace, setWorkspace] = useState<WorkspaceInfo | null>(null);
  const replyTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    getWorkspaceInfo().then(setWorkspace);
    return () => {
      if (replyTimer.current) clearTimeout(replyTimer.current);
    };
  }, []);

  const send = useCallback((text: string) => {
    setMessages((prev) => [
      ...prev,
      { id: nextMsgId++, role: "user", text, time: nowTime() },
    ]);
    setBusy(true);
    // Dummy: balasan canned tanpa LLM (Phase 0). Jalur ChatSend → agent
    // runtime menggantikan ini di Phase 2.
    replyTimer.current = setTimeout(() => {
      setMessages((prev) => [
        ...prev,
        { id: nextMsgId++, role: "assistant", text: PLACEHOLDER_REPLY, time: nowTime() },
      ]);
      setBusy(false);
    }, 500);
  }, []);

  const newChat = useCallback(() => {
    if (replyTimer.current) clearTimeout(replyTimer.current);
    setMessages([]);
    setBusy(false);
  }, []);

  // Ctrl+N: chat baru (PLAN 05 §6).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "n") {
        e.preventDefault();
        newChat();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [newChat]);

  return (
    <div className="app-shell">
      <Sidebar collapsed={sidebarCollapsed} onNewChat={newChat} />
      <div className="main-col">
        <HeaderBar
          theme={settings.theme}
          workspace={workspace}
          sidebarCollapsed={sidebarCollapsed}
          onToggleSidebar={() => setSidebarCollapsed((c) => !c)}
          onToggleTheme={() =>
            settings.setTheme(settings.theme === "dark" ? "light" : "dark")
          }
        />
        <ChatArea messages={messages} busy={busy} onQuickAction={send} />
        <Composer disabled={busy} onSend={send} />
      </div>
    </div>
  );
}
