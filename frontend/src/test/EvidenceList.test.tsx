import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { EvidenceList, redactHeaderJSON } from "../components/EvidenceList";
import * as wails from "../lib/wails";
import type { EvidenceRef } from "../lib/wails";

const trafficRef: EvidenceRef = {
  ref: "traffic:tf_1", kind: "traffic", id: "tf_1", found: true,
  summary: "POST example.com · 200", origin: "Captured traffic", timestamp: 100,
  conversationId: "c_1",
};

describe("EvidenceList", () => {
  beforeEach(() => vi.restoreAllMocks());

  it("shows metadata only and requires explicit action before fetching traffic detail", async () => {
    const get = vi.spyOn(wails, "trafficGet").mockResolvedValue({
      id: "tf_1", source: "proxy", method: "POST", url: "https://example.com/login",
      host: "example.com", startedAt: 100, hasReqBody: true, hasRespBody: true,
      reqHeaders: JSON.stringify({ Authorization: "Bearer SUPER_SECRET", Accept: "application/json" }),
      reqBody: "password=SUPER_SECRET_BODY".repeat(300),
      respHeaders: JSON.stringify({ "Set-Cookie": "session=SUPER_SECRET" }),
      respBody: "ok",
    });
    const { container } = render(<EvidenceList projectId="ws_1" refs={[trafficRef]} />);
    expect(container.querySelector(".evidence-list.pp-evidence-list")).toBeTruthy();
    expect(container.querySelector(".evidence-item--traffic")?.getAttribute("data-evidence-kind")).toBe("traffic");
    expect(screen.getByText("Traffic")).toBeTruthy();
    expect(screen.getByText("Available")).toBeTruthy();
    expect(screen.getByText(/Captured traffic/)).toBeTruthy();
    expect(screen.getByText(/POST example\.com/)).toBeTruthy();
    expect(get).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Reveal traffic detail" }));
    await waitFor(() => expect(get).toHaveBeenCalledWith("ws_1", "tf_1"));
    expect(await screen.findByText("Captured traffic detail")).toBeTruthy();
    // Redacted by default; body bounded at 4000 chars.
    fireEvent.click(screen.getByText("Request headers (redacted)"));
    expect(screen.getAllByText(/\[redacted\]/).length).toBeGreaterThan(0);
    expect(screen.queryByText(/SUPER_SECRET_TOKEN/)).toBeNull();
    fireEvent.click(screen.getByText("Request body"));
    expect(screen.getByText(/Body truncated at 4,000 characters/)).toBeTruthy();

    // Explicit second reveal shows sensitive header values.
    fireEvent.click(screen.getByRole("button", { name: "Reveal sensitive header values" }));
    expect(screen.getAllByText(/SUPER_SECRET/).length).toBeGreaterThan(0);
  });

  it("redacts sensitive headers case-insensitively", () => {
    const out = redactHeaderJSON(JSON.stringify({ authorization: "a", Cookie: "b", Accept: "c" }));
    expect(out).toContain("[redacted]");
    expect(out).not.toContain('"a"');
    expect(out).toContain('"c"');
  });

  it("requires explicit action before loading attachment content", async () => {
    const preview = vi.spyOn(wails, "evidenceAttachmentPreview").mockResolvedValue({
      attachmentId: "att_1", filename: "notes.txt", sizeBytes: 20,
      lines: ["line one", "line two"], truncated: false,
    });
    const ref: EvidenceRef = {
      ref: "att:att_1", kind: "attachment", id: "att_1", found: true,
      summary: "notes.txt · 20 bytes", origin: "Attachment", timestamp: 100,
    };
    render(<EvidenceList projectId="ws_1" refs={[ref]} />);
    expect(preview).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Preview attachment content" }));
    await waitFor(() => expect(preview).toHaveBeenCalledWith("ws_1", "att_1"));
    expect(await screen.findByText(/line one/)).toBeTruthy();
  });

  it("navigates task evidence to its originating task", () => {
    const onOpenTask = vi.fn();
    const ref: EvidenceRef = {
      ref: "task:t_1", kind: "task", id: "t_1", found: true, taskId: "t_1",
      summary: "port_scan · completed", origin: "Task execution", timestamp: 100,
    };
    render(<EvidenceList projectId="ws_1" refs={[ref]} onOpenTask={onOpenTask} />);
    fireEvent.click(screen.getByRole("button", { name: /Open originating task/ }));
    expect(onOpenTask).toHaveBeenCalledWith("t_1");
  });
});
