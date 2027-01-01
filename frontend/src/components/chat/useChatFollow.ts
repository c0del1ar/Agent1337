import { useCallback, useLayoutEffect, useRef, useState, type KeyboardEvent, type UIEvent, type WheelEvent } from "react";

const BOTTOM_TOLERANCE = 2;
// Keep positions when the desktop re-mounts the conversation tile on resize.
const readingPositions = new Map<string, number>();

function scrollPosition(element: HTMLElement) {
  return { top: element.scrollTop, height: element.scrollHeight, viewport: element.clientHeight };
}

function ownsWheel(target: EventTarget, transcript: HTMLElement): boolean {
  for (let node = target instanceof Element ? target : null; node && node !== transcript; node = node.parentElement) {
    const { overflowY } = getComputedStyle(node);
    if (/auto|scroll/.test(overflowY) && node.scrollHeight > node.clientHeight) return false;
  }
  return true;
}

export function useChatFollow(conversationId: string | null, visible: boolean) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const following = useRef(true);
  const lastScroll = useRef({ top: 0, height: 0, viewport: 0 });
  const frame = useRef(0);
  const [isPinned, setIsPinned] = useState(true);
  const [hasNewActivity, setHasNewActivity] = useState(false);

  const cancelFollow = useCallback(() => {
    if (frame.current) cancelAnimationFrame(frame.current);
    frame.current = 0;
  }, []);

  const pause = useCallback(() => {
    following.current = false;
    setIsPinned(false);
    cancelFollow();
  }, [cancelFollow]);

  const jumpToLatest = useCallback(() => {
    const el = scrollRef.current;
    if (!el) return;
    following.current = true;
    el.scrollTop = Math.max(0, el.scrollHeight - el.clientHeight);
    lastScroll.current = scrollPosition(el);
    setIsPinned(true);
    setHasNewActivity(false);
  }, []);

  const scheduleFollow = useCallback(() => {
    const el = scrollRef.current;
    if (!el || !following.current || frame.current) return;
    frame.current = requestAnimationFrame(() => {
      frame.current = 0;
      if (el === scrollRef.current && following.current) jumpToLatest();
    });
  }, [jumpToLatest]);

  const onActivity = useCallback(() => {
    if (following.current) scheduleFollow();
    else setHasNewActivity(true);
  }, [scheduleFollow]);

  const onScroll = useCallback((event: UIEvent<HTMLDivElement>) => {
    const el = event.currentTarget;
    if (event.target !== el) return;
    const previous = lastScroll.current;
    const current = scrollPosition(el);
    lastScroll.current = current;
    const atBottom = current.height - current.top - current.viewport <= BOTTOM_TOLERANCE;
    // The browser can adjust its scroll anchor before ResizeObserver runs.
    if (current.height !== previous.height || current.viewport !== previous.viewport) {
      if (!atBottom) scheduleFollow();
      return;
    }
    const movingUp = current.top < previous.top;
    const movingDown = current.top > previous.top;
    if ((movingUp || movingDown) && !atBottom && following.current) {
      pause();
    } else if (!following.current && movingDown && atBottom) {
      jumpToLatest();
    }
  }, [jumpToLatest, pause, scheduleFollow]);

  const onWheel = useCallback((event: WheelEvent<HTMLDivElement>) => {
    if (event.deltaY < 0 && ownsWheel(event.target, event.currentTarget)) pause();
  }, [pause]);

  const onKeyDown = useCallback((event: KeyboardEvent<HTMLDivElement>) => {
    if (event.target !== event.currentTarget) return;
    if (["ArrowUp", "PageUp", "Home"].includes(event.key)) pause();
    if (event.key === "End" && !event.shiftKey) {
      event.preventDefault();
      jumpToLatest();
    }
  }, [jumpToLatest, pause]);

  useLayoutEffect(() => {
    const el = scrollRef.current;
    if (!visible || !el) return;
    const saved = conversationId ? readingPositions.get(conversationId) : undefined;
    if (saved === undefined) {
      jumpToLatest();
    } else {
      pause();
      el.scrollTop = saved;
      lastScroll.current = scrollPosition(el);
      setHasNewActivity(false);
    }

    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(scheduleFollow);
    observer?.observe(el);
    const content = el.firstElementChild;
    if (content) observer?.observe(content);

    return () => {
      if (conversationId) {
        if (following.current) readingPositions.delete(conversationId);
        else readingPositions.set(conversationId, lastScroll.current.top);
      }
      observer?.disconnect();
      cancelFollow();
    };
  }, [conversationId, visible, cancelFollow, jumpToLatest, pause, scheduleFollow]);

  return { scrollRef, isPinned, hasNewActivity, onActivity, onScroll, onWheel, onKeyDown, jumpToLatest, pause };
}
