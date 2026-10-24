import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { FindingsPanel } from "../components/FindingsPanel";
import {
  findingSetState,
  findingsDelete,
  findingsExport,
  findingsList,
  findingsRender,
  findingsSave,
  type Finding,
} from "../lib/wails";

/**
 * Panel findings (issue #22): render daftar + severity counts, editor
 * manual → findingsSave, dan export per template memanggil binding
 * dengan id+template yang benar.
 */

vi.mock("../lib/wails", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../lib/wails")>();
  return {
    ...actual,
    findingsList: vi.fn(),
    findingsSave: vi.fn(async (_p: string, f: Finding) => f),
    findingsDelete: vi.fn(async () => undefined),
    findingsExport: vi.fn(async (_p: string, _id: string, t: string) => `/p/Reports/findings/x-${t}.md`),
    findingSetState: vi.fn(async (_p: string, _id: string, st: string) => ({
      ...fixture(),
      state: st,
    })),
    findingsRender: vi.fn(async (_p: string, _id: string, t: string) => `# md-${t}`),
  };
});

const project = { id: "ws_1", name: "clientA", path: "/p/clientA" };

function fixture(): Finding {
  return {
    id: "f_1",
    projectId: "ws_1",
    title: "SQLi /login",
    severity: "critical",
    asset: "https://x/login",
    bodyMd: "1. send payload",
    vrtId: "server_side_injection.sql_injection",
    cvssVector: "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H",
    evidence: "[]",
    createdAt: 1,
    updatedAt: 2,
  };
}

beforeEach(() => {
  vi.mocked(findingsList).mockResolvedValue([fixture()]);
  vi.mocked(findingsSave).mockClear();
  vi.mocked(findingsExport).mockClear();
  vi.mocked(findingsDelete).mockClear();
});

describe("FindingsPanel", () => {
  it("lists findings with severity counts", async () => {
    render(<FindingsPanel open project={project} onClose={() => undefined} />);
    await waitFor(() => expect(screen.getByText("SQLi /login")).toBeTruthy());
    expect(screen.getByText(/critical: 1/)).toBeTruthy();
  });

  it("saves and copies markdown via the template picker", async () => {
    const writeText = vi.fn(async () => undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    render(<FindingsPanel open project={project} onClose={() => undefined} />);
    await waitFor(() => expect(screen.getByText("SQLi /login")).toBeTruthy());

    // Template default dari finding.platform (hackerone) — Save sekali.
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(findingsExport).toHaveBeenCalledWith("ws_1", "f_1", "hackerone"),
    );
    expect(screen.getByText(/exported: \/p\/Reports\/findings/)).toBeTruthy();

    // Ganti template ke bugcrowd → Copy memanggil render + clipboard.
    fireEvent.change(screen.getByLabelText("Template for SQLi /login"), {
      target: { value: "bugcrowd" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Copy" }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("# md-bugcrowd"));
    expect(vi.mocked(findingsRender)).toHaveBeenCalledWith("ws_1", "f_1", "bugcrowd");
  });

  it("filters findings by state", async () => {
    const open = fixture();
    open.state = "submitted";
    const done = fixture();
    done.id = "f_2";
    done.title = "Resolved XSS";
    done.state = "resolved";
    vi.mocked(findingsList).mockResolvedValue([open, done]);
    render(<FindingsPanel open project={project} onClose={() => undefined} />);
    await waitFor(() => expect(screen.getByText("SQLi /login")).toBeTruthy());
    expect(screen.getByText("Resolved XSS")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Filter by state"), {
      target: { value: "resolved" },
    });
    expect(screen.queryByText("SQLi /login")).toBeNull();
    expect(screen.getByText("Resolved XSS")).toBeTruthy();
  });

  it("opens with a prefilled draft from promote", async () => {
    const draft = { ...fixture(), id: "", title: "Promoted row" };
    const { rerender } = render(
      <FindingsPanel
        open
        project={project}
        initialDraft={draft}
        onConsumeDraft={() => undefined}
        onClose={() => undefined}
      />,
    );
    await waitFor(() => expect(screen.getByDisplayValue("Promoted row")).toBeTruthy());
    // Draft terisi di editor (bukan daftar).
    expect(screen.getByText(/new finding/)).toBeTruthy();
    rerender(
      <FindingsPanel open project={project} initialDraft={null} onClose={() => undefined} />,
    );
  });

  it("creates a finding manually", async () => {
    render(<FindingsPanel open project={project} onClose={() => undefined} />);
    await waitFor(() => expect(screen.getByText("SQLi /login")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /New finding/ }));
    fireEvent.change(screen.getByLabelText("Finding title"), {
      target: { value: "Open redirect /go" },
    });
    fireEvent.change(screen.getByLabelText("Finding asset"), {
      target: { value: "https://x/go?url=" },
    });
    fireEvent.change(screen.getByLabelText("Finding body markdown"), {
      target: { value: "steps here" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Save finding/ }));
    await waitFor(() => expect(findingsSave).toHaveBeenCalled());
    const saved = vi.mocked(findingsSave).mock.calls[0][1];
    expect(saved.title).toBe("Open redirect /go");
    expect(saved.severity).toBe("medium"); // default
  });

  it("renders nothing when closed", () => {
    const { container } = render(
      <FindingsPanel open={false} project={project} onClose={() => undefined} />,
    );
    expect(container.firstChild).toBeNull();
  });
});

describe("FindingsPanel lifecycle (#23)", () => {
  it("shows state chip and bounty, and applies a valid transition", async () => {
    const f = fixture();
    f.state = "submitted";
    f.platformReportUrl = "https://hackerone.com/reports/1";
    vi.mocked(findingsList).mockResolvedValue([f]);
    vi.mocked(findingSetState).mockClear();
    render(<FindingsPanel open project={project} onClose={() => undefined} />);
    await waitFor(() => expect(screen.getByText("SQLi /login")).toBeTruthy());
    expect(document.querySelector(".finding-state-pill.state-submitted")).toBeTruthy();

    fireEvent.click(screen.getByText("SQLi /login"));
    fireEvent.change(screen.getByLabelText("Move to state"), {
      target: { value: "triaged" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    await waitFor(() =>
      expect(vi.mocked(findingSetState).mock.calls[0]?.slice(0, 3)).toEqual([
        "ws_1",
        "f_1",
        "triaged",
      ]),
    );
  });

  it("offers no transitions from a terminal state", async () => {
    const f = fixture();
    f.state = "resolved";
    vi.mocked(findingsList).mockResolvedValue([f]);
    render(<FindingsPanel open project={project} onClose={() => undefined} />);
    await waitFor(() => expect(document.querySelector(".finding-state-pill.state-resolved")).toBeTruthy());
    fireEvent.click(screen.getByText("SQLi /login"));
    expect(screen.queryByLabelText("Move to state")).toBeNull();
  });
});
