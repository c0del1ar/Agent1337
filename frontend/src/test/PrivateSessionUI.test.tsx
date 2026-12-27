import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { act, render, screen, fireEvent, waitFor } from "@testing-library/react";
import { Sidebar } from "../components/Sidebar";
import { refreshConversationList, useChatStore } from "../stores/chatStore";
import * as wails from "../lib/wails";
import type { Conversation } from "../lib/wails";

type Deferred<T> = {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason?: unknown) => void;
};

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

describe("Private session UI", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useChatStore.getState().reset();
    useChatStore.setState({ conversations: [] });
  });

  it("creates and opens an ephemeral conversation from the sidebar", async () => {
    const conv = {
      id: "c_priv",
      title: "",
      createdAt: 1,
      updatedAt: 1,
      workspaceId: "",
      ephemeral: true,
    };
    vi.spyOn(wails, "workspaceList").mockResolvedValue([]);
    vi.spyOn(wails, "playbookList").mockResolvedValue([]);
    const create = vi.spyOn(wails, "conversationCreatePrivate").mockResolvedValue(conv);
    vi.spyOn(wails, "conversationList").mockResolvedValue([conv]);
    vi.spyOn(wails, "conversationGet").mockResolvedValue({ ...conv, messages: [] });

    render(
      React.createElement(Sidebar, {
        open: true,
        pinned: true,
        width: 300,
        onNewChat: vi.fn(),
        onOpenTask: vi.fn(),
      }),
    );

    fireEvent.click(screen.getByRole("button", { name: "New private session" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith(""));
    await waitFor(() => expect(useChatStore.getState().activeConvId).toBe("c_priv"));
    expect(await screen.findByText("private")).toBeTruthy();
    expect(document.querySelector(".conv-private-pill")).toBeTruthy();
  });

  it("does not resurrect a conversation deleted while a list refresh is pending", async () => {
    const conv = {
      id: "c_del",
      title: "To delete",
      createdAt: 1,
      updatedAt: 1,
      workspaceId: "",
    };
    useChatStore.setState({ conversations: [conv] });
    vi.spyOn(wails, "workspaceList").mockResolvedValue([]);
    vi.spyOn(wails, "playbookList").mockResolvedValue([]);
    vi.spyOn(wails, "conversationDelete").mockResolvedValue(undefined);
    vi.spyOn(window, "confirm").mockReturnValue(true);

    const pending = deferred<Conversation[]>();
    const refresh = refreshConversationList(() => pending.promise);
    render(
      React.createElement(Sidebar, {
        open: true,
        pinned: true,
        width: 300,
        onNewChat: vi.fn(),
        onOpenTask: vi.fn(),
      }),
    );

    fireEvent.click(screen.getByRole("button", { name: /Delete conversation/ }));
    await waitFor(() => expect(wails.conversationDelete).toHaveBeenCalledWith("c_del"));
    await waitFor(() => expect(useChatStore.getState().conversations).toEqual([]));

    await act(async () => {
      pending.resolve([conv]);
      await Promise.resolve();
    });
    await refresh;

    expect(useChatStore.getState().conversations).toEqual([]);
  });

  it("asks for confirmation before deleting a private session", async () => {
    const conv = {
      id: "c_priv2",
      title: "private chat",
      createdAt: 1,
      updatedAt: 1,
      workspaceId: "",
      ephemeral: true,
    };
    useChatStore.setState({ conversations: [conv] });
    vi.spyOn(wails, "workspaceList").mockResolvedValue([]);
    vi.spyOn(wails, "playbookList").mockResolvedValue([]);
    const del = vi.spyOn(wails, "conversationDelete").mockResolvedValue(undefined);
    const confirmSpy = vi.spyOn(window, "confirm").mockReturnValue(false);

    render(
      React.createElement(Sidebar, {
        open: true,
        pinned: true,
        width: 300,
        onNewChat: vi.fn(),
        onOpenTask: vi.fn(),
      }),
    );
    fireEvent.click(screen.getByRole("button", { name: /Delete conversation/ }));
    expect(confirmSpy).toHaveBeenCalled();
    expect(del).not.toHaveBeenCalled();

    confirmSpy.mockReturnValue(true);
    fireEvent.click(screen.getByRole("button", { name: /Delete conversation/ }));
    await waitFor(() => expect(del).toHaveBeenCalledWith("c_priv2"));
  });
});
