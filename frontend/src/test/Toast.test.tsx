import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import React from "react";
import { render, fireEvent, act } from "@testing-library/react";
import { ToastHost } from "../components/ToastHost";
import { useToastStore, toast, errorText } from "../stores/toastStore";

// Umpan balik aksi: export yang berhasil dan yang gagal tidak boleh tampak
// identik. Di build terpaket console tidak terlihat, jadi pesan harus
// muncul di UI.

describe("toastStore", () => {
  beforeEach(() => {
    useToastStore.getState().clear();
  });

  afterEach(() => {
    useToastStore.getState().clear();
    vi.useRealTimers();
  });

  it("adds and dismisses a toast", () => {
    const id = toast.success("Report exported", "/tmp/r.html");
    const state = useToastStore.getState();
    expect(state.toasts).toHaveLength(1);
    expect(state.toasts[0]).toMatchObject({
      id,
      kind: "success",
      message: "Report exported",
      detail: "/tmp/r.html",
    });

    state.dismiss(id);
    expect(useToastStore.getState().toasts).toHaveLength(0);
  });

  it("keeps at most three toasts so the queue cannot cover the UI", () => {
    toast.info("one");
    toast.info("two");
    toast.info("three");
    toast.info("four");
    const messages = useToastStore.getState().toasts.map((t) => t.message);
    expect(messages).toEqual(["two", "three", "four"]);
  });

  it("auto-dismisses after its lifetime", () => {
    vi.useFakeTimers();
    toast.success("done");
    expect(useToastStore.getState().toasts).toHaveLength(1);

    act(() => {
      vi.advanceTimersByTime(5000);
    });
    expect(useToastStore.getState().toasts).toHaveLength(0);
  });

  it("keeps errors on screen longer than successes", () => {
    vi.useFakeTimers();
    toast.error("failed");
    act(() => {
      vi.advanceTimersByTime(5000);
    });
    // Success hilang di 5 dtk, error masih ada.
    expect(useToastStore.getState().toasts).toHaveLength(1);

    act(() => {
      vi.advanceTimersByTime(4000);
    });
    expect(useToastStore.getState().toasts).toHaveLength(0);
  });
});

describe("errorText", () => {
  it("strips the Wails Error: prefix", () => {
    expect(errorText(new Error("Error: proyek tidak ditemukan"))).toBe(
      "proyek tidak ditemukan",
    );
  });

  it("accepts a bare string and falls back when empty", () => {
    expect(errorText("gagal")).toBe("gagal");
    expect(errorText("")).toBe("Unknown error");
  });
});

describe("ToastHost", () => {
  // Store milik host yang sudah ter-mount: setiap mutasi harus dibungkus act,
  // termasuk pembersihan di awal/akhir test.
  beforeEach(() => {
    vi.useFakeTimers();
    act(() => {
      useToastStore.getState().clear();
    });
  });

  afterEach(() => {
    act(() => {
      useToastStore.getState().clear();
    });
    vi.useRealTimers();
  });

  it("renders nothing without toasts", () => {
    const { container } = render(<ToastHost />);
    expect(container.firstChild).toBeNull();
  });

  it("renders the message, the detail path, and a dismiss button", () => {
    const { container } = render(<ToastHost />);
    act(() => {
      toast.success("Conversation report exported", "/tmp/agent1337-report.html");
    });

    expect(container.querySelector(".toast--success")).not.toBeNull();
    expect(container.querySelector(".toast-message")?.textContent).toBe(
      "Conversation report exported",
    );
    expect(container.querySelector(".toast-detail")?.textContent).toBe(
      "/tmp/agent1337-report.html",
    );

    fireEvent.click(container.querySelector(".toast-close")!);
    expect(useToastStore.getState().toasts).toHaveLength(0);
  });

  it("marks errors as alerts so they are announced", () => {
    const { container } = render(<ToastHost />);
    act(() => {
      toast.error("Could not export", "permission denied");
    });
    expect(container.querySelector(".toast--error")?.getAttribute("role")).toBe("alert");
  });
});
