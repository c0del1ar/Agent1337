import {
  useCallback,
  useEffect,
  useState,
  type Dispatch,
  type SetStateAction,
} from "react";

export interface UseAppSidebarResult {
  sidebarOpen: boolean;
  sidebarPinned: boolean;
  sidebarWidth: number;
  sidebarClosing: boolean;
  isNarrow: boolean;
  isMediumViewport: boolean;
  setSidebarOpen: Dispatch<SetStateAction<boolean>>;
  toggleSidebar: () => void;
  handleResizeSidebarWidth: (w: number) => void;
  toggleSidebarPin: () => void;
}

export function useAppSidebar(): UseAppSidebarResult {
  // Sidebar state (overlay / pinned, resizable width)
  const [sidebarOpen, setSidebarOpen] = useState(() => {
    try {
      const stored = localStorage.getItem("agent1337_sidebar_open");
      if (stored !== null) return stored === "true";
      return true;
    } catch {
      return true;
    }
  });
  const [sidebarPinned, setSidebarPinned] = useState(() => {
    try {
      const stored = localStorage.getItem("agent1337_sidebar_pinned");
      if (stored !== null) return stored === "true";
      return true;
    } catch {
      return true;
    }
  });
  const [sidebarWidth, setSidebarWidth] = useState<number>(() => {
    try {
      const stored = localStorage.getItem("agent1337_sidebar_width");
      if (stored) {
        const val = Number(stored);
        if (!isNaN(val) && val >= 200 && val <= 600) return val;
      }
    } catch {}
    return 280;
  });

  // Viewport breakpoint detection for responsive compositor canvas (< 860px)
  const [isNarrow, setIsNarrow] = useState<boolean>(() => {
    try {
      return typeof window !== "undefined" && window.matchMedia
        ? window.matchMedia("(max-width: 860px)").matches
        : false;
    } catch {
      return false;
    }
  });

  // Viewport breakpoint detection for standard laptop width (< 1360px)
  const [isMediumViewport, setIsMediumViewport] = useState<boolean>(() => {
    try {
      return typeof window !== "undefined" && window.matchMedia
        ? window.matchMedia("(max-width: 1360px)").matches
        : false;
    } catch {
      return false;
    }
  });

  useEffect(() => {
    if (typeof window === "undefined" || !window.matchMedia) return;
    const mql = window.matchMedia("(max-width: 860px)");
    setIsNarrow(mql.matches);
    const onChange = (e: MediaQueryListEvent) => setIsNarrow(e.matches);
    mql.addEventListener("change", onChange);
    return () => mql.removeEventListener("change", onChange);
  }, []);

  useEffect(() => {
    if (typeof window === "undefined" || !window.matchMedia) return;
    const mql = window.matchMedia("(max-width: 1360px)");
    setIsMediumViewport(mql.matches);
    const onChange = (e: MediaQueryListEvent) => setIsMediumViewport(e.matches);
    mql.addEventListener("change", onChange);
    return () => mql.removeEventListener("change", onChange);
  }, []);

  const [sidebarClosing, setSidebarClosing] = useState(false);

  const toggleSidebar = useCallback(() => {
    if (sidebarOpen) {
      setSidebarClosing(true);
      setTimeout(() => {
        setSidebarOpen(false);
        setSidebarClosing(false);
        try {
          localStorage.setItem("agent1337_sidebar_open", "false");
        } catch {}
      }, 180);
    } else {
      setSidebarClosing(false);
      setSidebarOpen(true);
      try {
        localStorage.setItem("agent1337_sidebar_open", "true");
      } catch {}
    }
  }, [sidebarOpen]);

  const handleResizeSidebarWidth = useCallback((w: number) => {
    const clamped = Math.max(220, Math.min(560, w));
    setSidebarWidth(clamped);
    try {
      localStorage.setItem("agent1337_sidebar_width", String(clamped));
    } catch {}
  }, []);

  const toggleSidebarPin = useCallback(() => {
    setSidebarPinned((prev) => {
      const next = !prev;
      try {
        localStorage.setItem("agent1337_sidebar_pinned", String(next));
      } catch {}
      return next;
    });
  }, []);

  return {
    sidebarOpen,
    sidebarPinned,
    sidebarWidth,
    sidebarClosing,
    isNarrow,
    isMediumViewport,
    setSidebarOpen,
    toggleSidebar,
    handleResizeSidebarWidth,
    toggleSidebarPin,
  };
}
