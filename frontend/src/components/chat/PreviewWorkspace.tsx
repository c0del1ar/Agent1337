import { createContext, lazy, Suspense, useCallback, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { getChatNavigationToken, useChatStore } from "../../stores/chatStore";

export type PreviewTarget = {
  conversationId: string;
  reference: string;
  attachmentName?: string;
  draftOwnerConversationId?: string;
  line?: number;
  origin: HTMLElement;
};

export const OpenChatPreview = createContext<((target: PreviewTarget) => void) | null>(null);

const LocalPreview = lazy(() =>
  import("../MarkdownBody").then(({ LocalPreview }) => ({ default: LocalPreview })),
);

const INSPECTOR_MIN_WIDTH = 960;

export function PreviewWorkspace({ children }: { children: ReactNode }) {
  const conversationId = useChatStore((state) => state.activeConvId ?? "");
  const attachments = useChatStore((state) => state.attachments);
  const navigationToken = useChatStore(getChatNavigationToken);
  const workspaceRef = useRef<HTMLDivElement>(null);
  const [wide, setWide] = useState(false);
  const [opened, setOpened] = useState<{ target: PreviewTarget; navigationToken: number } | null>(null);
  const target = opened?.target;
  const open = useCallback((target: PreviewTarget) => {
    setOpened({ target, navigationToken: getChatNavigationToken() });
  }, []);
  const active = target?.conversationId === conversationId && opened?.navigationToken === navigationToken && (
    target.draftOwnerConversationId === undefined || attachments.some((file) => file.id === target.reference)
  ) ? target : null;

  useLayoutEffect(() => {
    const workspace = workspaceRef.current;
    if (!workspace) return;
    setWide(workspace.clientWidth >= INSPECTOR_MIN_WIDTH);
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(([entry]) => {
      if (entry) setWide(entry.contentRect.width >= INSPECTOR_MIN_WIDTH);
    });
    observer.observe(workspace);
    return () => observer.disconnect();
  }, []);

  useLayoutEffect(() => {
    if (opened && !active) setOpened(null);
  }, [opened, active]);

  return (
    <OpenChatPreview.Provider value={open}>
      <div ref={workspaceRef} className="chat-preview-workspace">
        <div className="chat-preview-main">{children}</div>
        {active && (
          <Suspense>
            <LocalPreview key={JSON.stringify([active.conversationId, active.reference, active.line, active.attachmentName, active.draftOwnerConversationId])}
              {...active} docked={wide} onClose={() => setOpened(null)} />
          </Suspense>
        )}
      </div>
    </OpenChatPreview.Provider>
  );
}
