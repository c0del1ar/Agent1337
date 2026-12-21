import { describe, it, expect, beforeEach } from "vitest";
import { useChatStore } from "../stores/chatStore";

const conv = (id: string) => ({ id, title: id, createdAt: 1, updatedAt: 1, messages: [] });

describe("chat composer drafts per conversation", () => {
  beforeEach(() => useChatStore.getState().reset());

  it("keeps drafts and attachments isolated per conversation", () => {
    const s = useChatStore.getState();
    s.setActive(conv("c1"));
    s.setComposerText("draft one");
    s.addAttachment({ id: "a1", filename: "t.txt", path: "/tmp/t.txt", sizeBytes: 1, lineCount: 1 });

    s.setActive(conv("c2"));
    expect(useChatStore.getState().composerText).toBe("");
    expect(useChatStore.getState().attachments).toHaveLength(0);

    s.setActive(conv("c1"));
    expect(useChatStore.getState().composerText).toBe("draft one");
    expect(useChatStore.getState().attachments.map((a) => a.id)).toEqual(["a1"]);
  });
});
