import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { Sidebar } from "../components/Sidebar";
import { useChatStore } from "../stores/chatStore";
import * as wails from "../lib/wails";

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
    fireEvent.click(screen.getByRole("button", { name: "Delete conversation" }));
    expect(confirmSpy).toHaveBeenCalled();
    expect(del).not.toHaveBeenCalled();

    confirmSpy.mockReturnValue(true);
    fireEvent.click(screen.getByRole("button", { name: "Delete conversation" }));
    await waitFor(() => expect(del).toHaveBeenCalledWith("c_priv2"));
  });
});
