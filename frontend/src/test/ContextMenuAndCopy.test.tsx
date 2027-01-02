import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { ContextMenu } from "../components/ContextMenu";

describe("ContextMenu & Message Copy Feature", () => {
  let writeTextMock: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    writeTextMock = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, {
      clipboard: {
        writeText: writeTextMock,
        readText: vi.fn().mockResolvedValue("pasted text"),
      },
    });
    vi.restoreAllMocks();
  });

  it("preserves the selected draft when clipboard permission is denied", async () => {
    writeTextMock.mockRejectedValueOnce(new Error("Denied"));
    render(<><textarea defaultValue="meeting notes" /><ContextMenu /></>);
    const input = screen.getByRole("textbox") as HTMLTextAreaElement;
    input.focus();
    input.setSelectionRange(0, 7);
    fireEvent.contextMenu(input);
    await act(async () => { fireEvent.click(screen.getByRole("menuitem", { name: /Cut/i })); });
    expect(writeTextMock).toHaveBeenCalledWith("meeting");
    expect(input.value).toBe("meeting notes");
  });

  it("suppresses default browser context menu and shows Copy Message for user message", async () => {
    const { container } = render(
      <div>
        <div
          className="zcode-msg zcode-msg--user"
          data-message-content="nmap -sS -p 80,443 target.lan"
          data-message-role="user"
        >
          <div className="zcode-user-text">nmap -sS -p 80,443 target.lan</div>
        </div>
        <ContextMenu />
      </div>
    );

    const userMsg = container.querySelector(".zcode-user-text")!;
    const preventDefault = vi.fn();

    fireEvent.contextMenu(userMsg, {
      clientX: 200,
      clientY: 300,
      preventDefault,
    });

    const copyBtn = screen.getByRole("menuitem", { name: /Copy Message/i });
    expect(copyBtn).toBeInTheDocument();

    fireEvent.click(copyBtn);
    expect(writeTextMock).toHaveBeenCalledWith("nmap -sS -p 80,443 target.lan");

    // Menu closes after click
    expect(screen.queryByRole("menuitem", { name: /Copy Message/i })).toBeNull();
  });

  it("shows Copy Response for assistant message and copies markdown content", async () => {
    const { container } = render(
      <div>
        <div
          className="zcode-msg zcode-msg--assistant"
          data-message-content="Found 2 open ports: 80 (HTTP) and 443 (HTTPS)."
          data-message-role="assistant"
        >
          <div className="zcode-msg-body">Found 2 open ports: 80 (HTTP) and 443 (HTTPS).</div>
        </div>
        <ContextMenu />
      </div>
    );

    const assistantMsg = container.querySelector(".zcode-msg-body")!;
    fireEvent.contextMenu(assistantMsg, {
      clientX: 250,
      clientY: 350,
    });

    const copyResponseBtn = screen.getByRole("menuitem", { name: /Copy Response/i });
    expect(copyResponseBtn).toBeInTheDocument();

    fireEvent.click(copyResponseBtn);
    expect(writeTextMock).toHaveBeenCalledWith("Found 2 open ports: 80 (HTTP) and 443 (HTTPS).");
  });

  it("shows Copy Code Block when right clicking inside a code block", async () => {
    const { container } = render(
      <div>
        <div className="chat-code-block" data-language="bash">
          <pre className="chat-code-pre">
            <code>curl -I https://example.com</code>
          </pre>
        </div>
        <ContextMenu />
      </div>
    );

    const codeEl = container.querySelector("code")!;
    fireEvent.contextMenu(codeEl, {
      clientX: 150,
      clientY: 200,
    });

    const copyCodeBtn = screen.getByRole("menuitem", { name: /Copy Code Block/i });
    expect(copyCodeBtn).toBeInTheDocument();

    fireEvent.click(copyCodeBtn);
    expect(writeTextMock).toHaveBeenCalledWith("curl -I https://example.com");
  });

  it("shows Copy Selection when text is highlighted", async () => {
    vi.spyOn(window, "getSelection").mockReturnValue({
      toString: () => "selected reconnaissance token",
    } as any);

    const { container } = render(
      <div>
        <p className="normal-paragraph">Some text</p>
        <ContextMenu />
      </div>
    );

    const p = container.querySelector(".normal-paragraph")!;
    fireEvent.contextMenu(p, {
      clientX: 100,
      clientY: 100,
    });

    const copySelectionBtn = screen.getByRole("menuitem", { name: /Copy/i });
    expect(copySelectionBtn).toBeInTheDocument();

    fireEvent.click(copySelectionBtn);
    expect(writeTextMock).toHaveBeenCalledWith("selected reconnaissance token");
  });
});
