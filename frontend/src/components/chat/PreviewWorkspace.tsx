import { createContext, lazy, Suspense, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useChatStore } from "../../stores/chatStore";

export type PreviewTarget = {
  conversationId: string;
  reference: string;
  attachmentName?: string;
  line?: number;
  origin: HTMLElement;
};

export const OpenChatPreview = createContext<((target: PreviewTarget) => void) | null>(null);

const LocalPreview = lazy(() =>
  import("../MarkdownBody").then(({ LocalPreview }) => ({ default: LocalPreview })),
);

const INSPECTOR_MIN_WIDTH = 960;

export function PreviewWorkspace({ children }: { children: ReactNode }) {
  const conversationId = useChatStore((state) => state.activeConvId);
  const workspaceRef = useRef<HTMLDivElement>(null);
  const [wide, setWide] = useState(false);
  const [target, setTarget] = useState<PreviewTarget | null>(null);
  const active = target?.conversationId === conversationId ? target : null;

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
    setTarget((previous) => previous?.conversationId === conversationId ? previous : null);
  }, [conversationId]);

  return (
    <OpenChatPreview.Provider value={setTarget}>
      <div ref={workspaceRef} className="chat-preview-workspace">
        <div className="chat-preview-main">{children}</div>
        {active && (
          <Suspense>
            <LocalPreview key={JSON.stringify([active.conversationId, active.reference, active.line, active.attachmentName])}
              {...active} docked={wide} onClose={() => setTarget(null)} />
          </Suspense>
        )}
      </div>
    </OpenChatPreview.Provider>
  );
}
